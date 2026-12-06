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
	"mystdio-deck/internal/synmensis"
	"mystdio-deck/internal/todo"
	"mystdio-deck/internal/translate"
)

const testDeviceKey = "old-contract-test-device-key"

func testRouter(t *testing.T, password string) (http.Handler, string) {
	t.Helper()
	t.Setenv("ADMIN_PASSWORD", password)
	t.Setenv("AUTH_REQUIRED", "")
	t.Setenv("BOOTSTRAP_DEVICE_KEY", "")
	t.Setenv("TRUSTED_PROXIES", "none")
	if password != "" {
		t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	}
	server, _ := testServer(t, false)
	return server.Router(), server.iconDir
}

func testServer(t *testing.T, unified bool) (*Server, *db.Store) {
	t.Helper()

	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	t.Setenv("FORGEJO_BASE_URL", "")
	t.Setenv("AFFLATUS_DIR", "")
	t.Setenv("SYNMENSIS_LOCAL_DIR", "")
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
	var todoService *todo.Service
	var afflatus *todo.AfflatusService
	if !unified {
		todoService = todo.NewService(dir)
		afflatus = todo.NewAfflatusService(dir)
	}
	server := NewServer(store, &monitor.Collector{}, manager, translate.NewService(), staticDir, iconDir, todoService, afflatus, synmensis.NewLocalStore(filepath.Join(dir, "synmensis")))
	if err := server.InitError(); err != nil {
		t.Fatal(err)
	}
	return server, store
}

func TestTodoHTTPContract(t *testing.T) {
	r, _ := testRouter(t, "secret")
	cookie := loginCookie(t, r, testDeviceKey)
	get := requestJSON(r, "GET", "/api/todo", "", cookie)
	original := responseAs[todo.Document](t, get, 200)
	etag := get.Header().Get("ETag")
	if etag != fmt.Sprintf("%q", original.SHA) || get.Header().Get("Cache-Control") != "no-store" ||
		original.Mode != "local" || !strings.HasPrefix(original.Content, "# 待办\n") {
		t.Fatalf("GET = %+v, headers %+v", original, get.Header())
	}
	for _, validator := range []string{etag, "*", `"stale", W/` + etag} {
		req := httptest.NewRequest(http.MethodGet, "/api/todo", nil)
		req.Header.Set("If-None-Match", validator)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != etag ||
			w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("conditional GET %q = %d %s, headers %+v", validator, w.Code, w.Body, w.Header())
		}
	}

	batch := fmt.Sprintf(`{"expectedSha":%q,"ops":[{"op":"add","text":"近期待办"},{"op":"add","section":"以后","text":"以后的事"}]}`, original.SHA)
	responseAs[map[string]string](t, requestJSON(r, "POST", "/api/todo/ops", batch, nil), 401)
	edited := responseAs[todo.Document](t, requestJSON(r, "POST", "/api/todo/ops", batch, cookie), 200)
	if edited.SHA == original.SHA || !strings.Contains(edited.Content, "- [ ] 近期待办\n") ||
		!strings.Contains(edited.Content, "- [ ] 以后的事\n") || strings.Contains(edited.Content, "事项 -->") {
		t.Fatalf("batch result = %+v", edited)
	}
	const newContent = "# 待办\n\n## 近期\n- [ ] 别的任务\n"
	raw := fmt.Sprintf(`{"content":%q,"expectedSha":%q,"message":"test edit"}`, "\ufeff"+strings.ReplaceAll(newContent, "\n", "\r\n"), edited.SHA)
	responseAs[map[string]string](t, requestJSON(r, "PUT", "/api/todo", raw, nil), 401)
	saved := responseAs[todo.Document](t, requestJSON(r, "PUT", "/api/todo", raw, cookie), 200)
	if saved.Content != newContent || saved.SHA == edited.SHA {
		t.Fatalf("raw result = %+v", saved)
	}
	type conflict struct {
		Error  string
		Latest todo.Document
	}
	stale := fmt.Sprintf(`{"expectedSha":%q,"ops":[{"op":"delete","section":"近期","rawLine":"- [ ] 近期待办"}]}`, edited.SHA)
	opConflict := responseAs[conflict](t, requestJSON(r, "POST", "/api/todo/ops", stale, cookie), 409)
	rawConflict := responseAs[conflict](t, requestJSON(r, "PUT", "/api/todo", raw, cookie), 409)
	if opConflict.Latest != saved || rawConflict.Latest != saved ||
		opConflict.Error != "TODO.md 已被其他端更新，请刷新后再试" ||
		rawConflict.Error != "TODO.md 已被其他端更新，请刷新后再保存" {
		t.Fatalf("conflicts = %+v, %+v", opConflict, rawConflict)
	}
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/todo/ops", `{"ops":[]}`},
		{"POST", "/api/todo/ops", `{"ops":[{"op":"unknown"}]}`},
		{"POST", "/api/todo/ops", `{"ops":[{"op":"add","text":"   "}]}`},
		{"POST", "/api/todo/ops", `{"ops":[{"op":"add","text":"` + strings.Repeat("a", 501) + `"}]}`},
		{"POST", "/api/todo/ops", `{"ops":[` + strings.Repeat(`{"op":"add","text":"a"},`, 50) + `{"op":"add","text":"a"}]}`},
		{"POST", "/api/todo/ops", batch + strings.Repeat(" ", 128<<10)},
		{"PUT", "/api/todo", `{"content":"` + strings.Repeat("a", (512<<10)+1) + `"}`},
		{"PUT", "/api/todo", `{"content":"a"}` + strings.Repeat(" ", 520<<10)},
		{"PUT", "/api/todo", `{"content":"` + "\xff" + `","expectedSha":"` + saved.SHA + `"}`},
		{"PUT", "/api/todo", `{"content":null}`},
		{"PUT", "/api/todo", `{}`},
	} {
		responseAs[map[string]string](t, requestJSON(r, tc.method, tc.path, tc.body, cookie), 400)
	}
	final := responseAs[todo.Document](t, requestJSON(r, "GET", "/api/todo", "", cookie), 200)
	if final != saved {
		t.Fatalf("stored document after conflicts and invalid requests = %+v", final)
	}
}

func requestJSON(r http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func loginCookie(t *testing.T, r http.Handler, key string) *http.Cookie {
	t.Helper()
	w := requestJSON(r, "POST", "/api/auth/device-login", fmt.Sprintf(`{"deviceKey":%q}`, key), nil)
	responseAs[map[string]any](t, w, 200)
	return responseCookie(t, w, deviceCookie)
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
	cookie := loginCookie(t, r, testDeviceKey)
	health := responseAs[map[string]any](t, requestJSON(r, "GET", "/api/health", "", nil), 200)
	if health["status"] != "ok" || health["authEnabled"] != true {
		t.Fatalf("health response = %v", health)
	}
	const payload = `{"title":"  Home  ","url":" http://localhost:5050 ","description":" details ","pinned":true}`
	responseAs[map[string]string](t, requestJSON(r, "POST", "/api/apps", payload, nil), 401)
	old := httptest.NewRequest(http.MethodPost, "/api/apps", strings.NewReader(payload))
	old.Header.Set("X-Admin-Password", "secret")
	blocked := httptest.NewRecorder()
	r.ServeHTTP(blocked, old)
	responseAs[map[string]string](t, blocked, 401)
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", payload, cookie), 201)
	if app.ID == 0 || app.Title != "Home" || app.URL != "http://localhost:5050" || app.Description != "details" {
		t.Fatalf("created app = %+v", app)
	}
	path := "/api/apps/" + strconv.FormatInt(app.ID, 10)
	responseAs[map[string]string](t, requestJSON(r, "PUT", path, `{"pinned":false}`, nil), 401)
	updated := responseAs[db.AppItem](t, requestJSON(r, "PUT", path, `{"pinned":false}`, cookie), 200)
	if updated.Pinned || updated.Title != app.Title || updated.URL != app.URL || updated.Description != app.Description {
		t.Fatalf("partial update = %+v", updated)
	}
	opened := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/open", "", cookie), 200)
	if opened.OpenCount != 1 || opened.LastOpenedAt == 0 {
		t.Fatalf("open response = %+v", opened)
	}
	pinned := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/pin", `{"pinned":true}`, cookie), 200)
	if !pinned.Pinned {
		t.Fatal("pin failed")
	}
	cleared := responseAs[db.AppItem](t, requestJSON(r, "POST", path+"/clear-recent", "", cookie), 200)
	if cleared.LastOpenedAt != 0 || cleared.OpenCount != 1 {
		t.Fatalf("clear response = %+v", cleared)
	}
	list := responseAs[struct{ Items []db.AppItem }](t, requestJSON(r, "GET", "/api/apps", "", cookie), 200)
	if len(list.Items) != 1 || list.Items[0].ID != app.ID {
		t.Fatalf("list = %+v", list)
	}
	deleted := responseAs[map[string]int64](t, requestJSON(r, "DELETE", path, "", cookie), 200)
	if deleted["deleted"] != app.ID {
		t.Errorf("deleted = %+v", deleted)
	}
	for _, test := range []struct{ method, suffix, body string }{
		{"PUT", "", `{"title":"missing"}`}, {"DELETE", "", ""}, {"POST", "/open", ""},
		{"POST", "/pin", `{"pinned":true}`}, {"POST", "/clear-recent", ""},
	} {
		t.Run(test.method+test.suffix, func(t *testing.T) {
			responseAs[map[string]string](t, requestJSON(r, test.method, path+test.suffix, test.body, cookie), 404)
		})
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	r, _ := testRouter(t, "")
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", `{"title":"App","url":"http://localhost"}`, nil), 201)
	for _, test := range []struct{ method, path, body string }{
		{"POST", "/api/apps", `{"title":"App","url":"file:///local"}`},
		{"PUT", fmt.Sprintf("/api/apps/%d", app.ID), `{"url":"ftp://example.test"}`},
		{"POST", "/api/apps", `{"title":" ` + strings.Repeat("界", 300) + ` ","url":"https://example.test"}`},
		{"POST", "/api/translate", `{"text":"  "}`},
		{"POST", "/api/translate", `{"text":"` + strings.Repeat("界", 6000) + `"}`},
		{"POST", "/api/translate", `{"text":"test","from":"invalid"}`},
	} {
		responseAs[map[string]string](t, requestJSON(r, test.method, test.path, test.body, nil), 400)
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
	if w := requestJSON(r, "GET", "/uploads/icons/legacy.svg", "", nil); w.Code != 404 {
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
			w := requestJSON(r, method, url, "", nil)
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
	cookie := loginCookie(t, r, testDeviceKey)
	for _, route := range []struct{ method, path string }{
		{"POST", "/api/translate"}, {"POST", "/api/icons/fetch"}, {"POST", "/api/icons/cache"},
		{"POST", "/api/icons/upload"}, {"POST", "/api/apps/999999/open"}, {"GET", "/api/monitor/services"},
		{"POST", "/api/todo/ops"}, {"PUT", "/api/todo"},
	} {
		t.Run(route.path, func(t *testing.T) {
			for i := range 150 {
				w := requestJSON(r, route.method, route.path, "{}", cookie)
				if w.Code == http.StatusTooManyRequests {
					if i == 0 || w.Header().Get("Retry-After") == "" {
						t.Fatalf("unexpected limit response at request %d: %+v", i+1, w.Result())
					}
					spoofed := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
					spoofed.Header.Set("X-Forwarded-For", "198.51.100.2")
					spoofed.AddCookie(cookie)
					blocked := httptest.NewRecorder()
					r.ServeHTTP(blocked, spoofed)
					if blocked.Code != http.StatusTooManyRequests {
						t.Error("a forwarding header changed the rate limit identity")
					}
					req := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
					req.AddCookie(cookie)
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
		return responseAs[struct{ Items []monitor.ServiceStatus }](t, requestJSON(r, "GET", "/api/monitor/services", "", nil), 200).Items
	}
	if items := getStatuses(); items == nil || len(items) != 0 {
		t.Fatalf("expected empty items array, got %+v", items)
	}
	app := responseAs[db.AppItem](t, requestJSON(r, "POST", "/api/apps", fmt.Sprintf(`{"title":"Before","url":%q,"monitor":true}`, target.URL), nil), 201)
	var requests sync.WaitGroup
	for range 10 {
		requests.Add(1)
		go func() {
			defer requests.Done()
			w := requestJSON(r, "GET", "/api/monitor/services", "", nil)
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
	responseAs[db.AppItem](t, requestJSON(r, "PUT", path, `{"title":"After"}`, nil), 200)
	if items := getStatuses(); len(items) != 1 || items[0].Title != "After" || hits.Load() != 2 {
		t.Fatalf("updated probe: hits=%d, items=%+v", hits.Load(), items)
	}
	responseAs[map[string]int64](t, requestJSON(r, "DELETE", path, "", nil), 200)
	if items := getStatuses(); len(items) != 0 || hits.Load() != 2 {
		t.Fatalf("deleted probe: hits=%d, items=%+v", hits.Load(), items)
	}
}
