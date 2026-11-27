package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"mystdio-deck/internal/db"
	"mystdio-deck/internal/icons"
	"mystdio-deck/internal/monitor"
	"mystdio-deck/internal/translate"
)

func testRouter(t *testing.T, password string) (http.Handler, string) {
	t.Helper()
	t.Setenv("ADMIN_PASSWORD", password)
	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := store.DB.Exec("DELETE FROM apps"); err != nil {
		t.Fatal(err)
	}
	iconDir := filepath.Join(dir, "icons")
	manager, err := icons.NewManager(iconDir)
	if err != nil {
		t.Fatal(err)
	}
	staticDir := filepath.Join(dir, "spa")
	if err := os.Mkdir(staticDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("the SPA"), 0o644); err != nil {
		t.Fatal(err)
	}
	return NewServer(store, &monitor.Collector{}, manager, translate.NewService(), staticDir, iconDir).Router(), iconDir
}

func requestJSON(r http.Handler, method, path, body, password string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Password", password)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func responseAs[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d, body %s", w.Code, status, w.Body)
	}
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode %s: %v", w.Body, err)
	}
	return result
}

func TestAppHTTPContractAndAuth(t *testing.T) {
	r, _ := testRouter(t, "secret")
	health := responseAs[map[string]any](t, requestJSON(r, "GET", "/api/health", "", ""), 200)
	if health["status"] != "ok" || health["authEnabled"] != true {
		t.Fatalf("health response = %v", health)
	}
	const payload = `{"title":"  Home  ","url":" http://localhost:5050 ","description":" details ","pinned":true}`
	for _, password := range []string{"", "secrex"} {
		responseAs[map[string]string](t, requestJSON(r, "POST", "/api/apps", payload, password), 401)
	}
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", payload, "secret"), 201)
	if app.ID == 0 || app.Title != "Home" || app.URL != "http://localhost:5050" || app.Description != "details" {
		t.Fatalf("created app = %+v", app)
	}
	path := "/api/apps/" + strconv.FormatInt(app.ID, 10)
	responseAs[map[string]string](t, requestJSON(r, "PUT", path, `{"pinned":false}`, ""), 401)
	updated := responseAs[db.AppItem](t, requestJSON(r, "PUT", path, `{"pinned":false}`, "secret"), 200)
	if updated.Pinned || updated.Title != app.Title || updated.URL != app.URL || updated.Description != app.Description {
		t.Fatalf("partial update = %+v", updated)
	}
	opened := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/open", "", ""), 200)
	if opened.OpenCount != 1 || opened.LastOpenedAt == 0 {
		t.Fatalf("open response = %+v", opened)
	}
	pinned := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/pin", `{"pinned":true}`, "secret"), 200)
	if !pinned.Pinned {
		t.Fatal("pin failed")
	}
	cleared := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/clear-recent", "", ""), 200)
	if cleared.LastOpenedAt != 0 || cleared.OpenCount != 1 {
		t.Fatalf("clear response = %+v", cleared)
	}
	list := responseAs[struct{ Items []db.AppItem }](t, requestJSON(r, "GET", "/api/apps", "", ""), 200)
	if len(list.Items) != 1 || list.Items[0].ID != app.ID {
		t.Fatalf("list = %+v", list)
	}
	deleted := responseAs[map[string]int64](t, requestJSON(r, "DELETE", path, "", "secret"), 200)
	if deleted["deleted"] != app.ID {
		t.Errorf("deleted = %+v", deleted)
	}
	for _, test := range []struct{ method, suffix, body string }{
		{"PUT", "", `{"title":"missing"}`}, {"DELETE", "", ""}, {"POST", "/open", ""},
		{"POST", "/pin", `{"pinned":true}`}, {"POST", "/clear-recent", ""},
	} {
		t.Run(test.method+test.suffix, func(t *testing.T) {
			responseAs[map[string]string](t, requestJSON(r, test.method, path+test.suffix, test.body, "secret"), 404)
		})
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	r, _ := testRouter(t, "")
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", `{"title":"App","url":"http://localhost"}`, ""), 201)
	for _, test := range []struct{ method, path, body string }{
		{"POST", "/api/apps", `{"title":"App","url":"file:///local"}`},
		{"PUT", fmt.Sprintf("/api/apps/%d", app.ID), `{"url":"ftp://example.test"}`},
		{"POST", "/api/apps", `{"title":" ` + strings.Repeat("界", 300) + ` ","url":"https://example.test"}`},
		{"POST", "/api/translate", `{"text":"  "}`},
		{"POST", "/api/translate", `{"text":"` + strings.Repeat("界", 6000) + `"}`},
		{"POST", "/api/translate", `{"text":"test","from":"invalid"}`},
	} {
		responseAs[map[string]string](t, requestJSON(r, test.method, test.path, test.body, ""), 400)
	}
}

func upload(t *testing.T, r http.Handler, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	file, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/icons/upload", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)
	return resp
}

func TestUploadContentValidationAndSafeServing(t *testing.T) {
	r, iconDir := testRouter(t, "")
	responseAs[map[string]string](t, upload(t, r, "fake.png", []byte("not an image")), 400)
	unsafeSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject/></svg>`)
	responseAs[map[string]string](t, upload(t, r, "fake.png", unsafeSVG), 400)
	if err := os.WriteFile(filepath.Join(iconDir, "legacy.svg"), unsafeSVG, 0o644); err != nil {
		t.Fatal(err)
	}
	if w := requestJSON(r, "GET", "/uploads/icons/legacy.svg", "", ""); w.Code != 404 {
		t.Fatalf("legacy unsafe SVG status = %d", w.Code)
	}
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	responseAs[map[string]string](t, upload(t, r, "big.png", append(raster.Bytes(), make([]byte, 2<<20)...)), 400)
	for _, file := range []struct {
		body         []byte
		suffix, mime string
	}{
		{raster.Bytes(), ".png", "image/png"},
		{[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0h5"/></svg>`), ".svg", "image/svg+xml"},
	} {
		result := responseAs[map[string]string](t, upload(t, r, "wrong.ext", file.body), 200)
		url := result["iconValue"]
		if result["iconType"] != "local" || !strings.HasPrefix(url, "/uploads/icons/") || !strings.HasSuffix(url, file.suffix) {
			t.Fatalf("upload = %v", result)
		}
		for _, method := range []string{"GET", "HEAD"} {
			w := requestJSON(r, method, url, "", "")
			if w.Code != 200 || w.Header().Get("Content-Type") != file.mime {
				t.Fatalf("%s %s = %d, MIME %s", method, url, w.Code, w.Header().Get("Content-Type"))
			}
			for header, want := range map[string]string{
				"X-Content-Type-Options": "nosniff", "Cache-Control": "public, max-age=86400",
				"Content-Security-Policy": "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox",
			} {
				if got := w.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
			if method == "GET" && !bytes.Equal(w.Body.Bytes(), file.body) || method == "HEAD" && w.Body.Len() != 0 {
				t.Errorf("unexpected body for %s %s", method, url)
			}
		}
	}
}

func TestRateLimitsProtectEachEndpoint(t *testing.T) {
	r, _ := testRouter(t, "secret")
	for _, route := range []struct{ method, path string }{
		{"POST", "/api/translate"}, {"POST", "/api/icons/fetch"}, {"POST", "/api/icons/cache"},
		{"POST", "/api/icons/upload"}, {"POST", "/api/apps/999999/open"}, {"GET", "/api/monitor/services"},
	} {
		t.Run(route.path, func(t *testing.T) {
			for i := range 150 {
				w := requestJSON(r, route.method, route.path, "{}", "secret")
				if w.Code == http.StatusTooManyRequests {
					if i == 0 || w.Header().Get("Retry-After") == "" {
						t.Fatalf("unexpected limit response at request %d: %+v", i+1, w.Result())
					}
					spoofed := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
					spoofed.Header.Set("X-Forwarded-For", "198.51.100.2")
					spoofed.Header.Set("X-Admin-Password", "secret")
					blocked := httptest.NewRecorder()
					r.ServeHTTP(blocked, spoofed)
					if blocked.Code != http.StatusTooManyRequests {
						t.Error("a forwarding header changed the rate limit identity")
					}
					req := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
					req.Header.Set("X-Admin-Password", "secret")
					req.RemoteAddr = "198.51.100.2:10000"
					other := httptest.NewRecorder()
					r.ServeHTTP(other, req)
					if other.Code == http.StatusTooManyRequests {
						t.Error("another IP was rate limited")
					}
					return
				}
			}
			t.Fatal("endpoint did not apply a rate limit")
		})
	}
}

func TestServiceStatusCachesAndInvalidates(t *testing.T) {
	r, _ := testRouter(t, "")
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	getStatuses := func() []monitor.ServiceStatus {
		return responseAs[struct{ Items []monitor.ServiceStatus }](t, requestJSON(r, "GET", "/api/monitor/services", "", ""), 200).Items
	}
	if items := getStatuses(); items == nil || len(items) != 0 {
		t.Fatalf("expected empty items array, got %+v", items)
	}
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", fmt.Sprintf(`{"title":"Before","url":%q,"monitor":true}`, target.URL), ""), 201)
	var requests sync.WaitGroup
	for range 10 {
		requests.Add(1)
		go func() {
			defer requests.Done()
			w := requestJSON(r, "GET", "/api/monitor/services", "", "")
			var result struct{ Items []monitor.ServiceStatus }
			if err := json.NewDecoder(w.Body).Decode(&result); w.Code != 200 || err != nil || len(result.Items) != 1 || !result.Items[0].Online {
				t.Errorf("service response = %d %+v, decode error %v", w.Code, result, err)
			}
		}()
	}
	requests.Wait()
	items := getStatuses()
	if hits.Load() != 1 || len(items) != 1 || items[0].AppID != app.ID || items[0].Title != "Before" {
		t.Fatalf("initial probe: hits=%d, items=%+v", hits.Load(), items)
	}
	path := fmt.Sprintf("/api/apps/%d", app.ID)
	responseAs[db.AppItem](t, requestJSON(r, "PUT", path, `{"title":"After"}`, ""), 200)
	if items := getStatuses(); len(items) != 1 || items[0].Title != "After" || hits.Load() != 2 {
		t.Fatalf("updated probe: hits=%d, items=%+v", hits.Load(), items)
	}
	responseAs[map[string]int64](t, requestJSON(r, "DELETE", path, "", ""), 200)
	if items := getStatuses(); len(items) != 0 || hits.Load() != 2 {
		t.Fatalf("deleted probe: hits=%d, items=%+v", hits.Load(), items)
	}
}
