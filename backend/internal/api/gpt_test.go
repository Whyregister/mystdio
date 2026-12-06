package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGPTActionsAPI(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("GPT_API_KEY", "  private-test-gpt-key  ")
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, _ := testServer(t, true)
	router := server.Router()
	device := loginCookie(t, router, testDeviceKey)
	settings := unlockCookie(t, router, device)
	gptHeaders := map[string]string{"Authorization": "Bearer private-test-gpt-key"}

	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/gpt/index", ""}, {"GET", "/api/gpt/search?q=sample", ""}, {"GET", "/api/gpt/doc?path=wiki/sample.md", ""},
		{"POST", "/api/gpt/inbox", `{"content":"a note"}`},
	} {
		responseAs[map[string]any](t, requestJSON(router, tc.method, tc.path, tc.body, nil), 401)
		responseAs[map[string]any](t, exchange(router, tc.method, tc.path, tc.body, nil, "", device, settings), 401)
	}
	for _, item := range []struct{ name, content string }{
		{"wiki/sample.md", "# Long Vault Note\n" + strings.Repeat("中文📚", 6500)},
		{"daily/today.md", "# Daily Note\nLong Vault Note"},
		{"_system/private.md", "# Internal Note\nLong Vault Note"},
		{"wiki/archive.md", "---\nstatus: archived\n---\n# Long Vault Note"},
		{"README.md", "# Root Note"},
	} {
		u := "/api/synmensis/doc?path=" + url.QueryEscape(item.name)
		if strings.HasPrefix(item.name, "_system/") {
			if _, err := server.knowledge.WriteFile(context.Background(), item.name, item.content, "", "seed"); err != nil {
				t.Fatal(err)
			}
		} else {
			responseAs[map[string]any](t, requestJSON(router, "POST", u, fmt.Sprintf(`{"content":%q}`, item.content), device), 201)
		}
	}
	call := func(method, path, body string, status int) map[string]any {
		t.Helper()
		return responseAs[map[string]any](t, exchange(router, method, path, body, gptHeaders, ""), status)
	}
	list := call("GET", "/api/gpt/index", "", 200)
	if items := fmt.Sprint(list["items"]); !strings.Contains(items, "wiki") || !strings.Contains(items, "daily") ||
		strings.Contains(items, "_system") || !strings.Contains(items, "README.md") {
		t.Fatalf("GPT index = %v", list)
	}
	list = call("GET", "/api/gpt/index?dir=wiki", "", 200)
	if items := fmt.Sprint(list["items"]); !strings.Contains(items, "wiki/sample.md") {
		t.Fatalf("wiki index = %v", list)
	}

	search := call("GET", "/api/gpt/search?q=Long+Vault+Note", "", 200)
	if items := search["items"].([]any); len(items) != 2 || strings.Contains(fmt.Sprint(items), "_system") {
		t.Fatalf("GPT search = %v", items)
	}
	search = call("GET", "/api/gpt/search?q=Long+Vault+Note&includeArchived=true", "", 200)
	if items := search["items"].([]any); len(items) != 3 {
		t.Fatalf("GPT archived search = %v", items)
	}
	first := call("GET", "/api/gpt/doc?path=wiki/sample.md&maxChars=50000", "", 200)
	if first["truncated"] != true || first["nextOffset"] != float64(12000) || len([]rune(first["content"].(string))) != 12000 {
		t.Fatal("GPT document truncation failed")
	}
	next := call("GET", "/api/gpt/doc?path=wiki/sample.md&offset=12000", "", 200)
	if next["truncated"] != false || next["nextOffset"] != nil || next["sha"] != first["sha"] ||
		len([]rune(first["content"].(string)+next["content"].(string))) != int(first["totalChars"].(float64)) {
		t.Fatal("GPT continuation lost content or revision")
	}
	call("GET", "/api/gpt/doc?path=_system/private.md", "", 403)
	call("GET", "/api/gpt/doc?path=.obsidian/app.json", "", 400)
	call("GET", "/api/gpt/index?dir=_system", "", 403)
	inbox := call("POST", "/api/gpt/inbox", `{"title":"行动","content":"记下来"}`, 200)
	if !strings.HasPrefix(inbox["path"].(string), "inbox/") {
		t.Fatalf("GPT note path: %v", inbox)
	}
	call("POST", "/api/gpt/inbox", `{"target":"wiki","content":"denied"}`, 403)
	call("POST", "/api/gpt/inbox", `{"target":"_system","content":"denied"}`, 403)
	call("POST", "/api/gpt/inbox", `{"target":"inbox/../wiki","content":"denied"}`, 403)
	updatePolicy := func(body string, status int) {
		t.Helper()
		responseAs[map[string]any](t, exchange(router, "PUT", "/api/settings/policy", body, nil, "", device, settings), status)
	}
	updatePolicy(`{"gptWriteDirs":["_SYSTEM"]}`, 400)
	updatePolicy(`{"gptWriteDirs":["inbox","afflatus"],"gptAllowDailyRead":false}`, 200)
	note := call("POST", "/api/gpt/inbox", `{"target":"afflatus","title":"随手记","content":"记录"}`, 200)
	if note["path"] != "afflatus/随手记.md" {
		t.Fatalf("GPT afflatus = %v", note)
	}
	call("GET", "/api/gpt/doc?path=daily/today.md", "", 403)
	updatePolicy(`{"gptEnabled":false}`, 200)
	call("GET", "/api/gpt/index", "", 403)
	call("GET", "/api/gpt/search", "", 403)
	call("GET", "/api/gpt/doc?path=wiki/sample.md", "", 403)
	call("POST", "/api/gpt/inbox", `{"content":"denied"}`, 403)
	t.Setenv("GPT_API_KEY", " ")
	call("GET", "/api/gpt/index", "", 503)
}

func TestGPTSchemaUsesPublicBaseAndContainsNoSecrets(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("GPT_API_KEY", "private-test-gpt-key")
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, _ := testServer(t, true)
	r := server.Router()
	check := func(remote, want string) {
		t.Helper()
		w := exchange(r, http.MethodGet, "http://deck.example/api/gpt/openapi.json", "", map[string]string{"X-Forwarded-Proto": "https"}, remote)
		doc := responseAs[struct {
			OpenAPI    string
			Servers    []struct{ URL string }
			Paths      map[string]map[string]any
			Components map[string]any
		}](t, w, 200)
		if doc.OpenAPI != "3.1.0" || len(doc.Servers) != 1 || doc.Servers[0].URL != want || len(doc.Paths) != 4 || !strings.Contains(fmt.Sprint(doc.Components), "bearerAuth") {
			t.Fatalf("invalid OpenAPI contract: %s", w.Body)
		}
		for _, path := range []string{"/api/gpt/index", "/api/gpt/search", "/api/gpt/doc", "/api/gpt/inbox"} {
			if len(doc.Paths[path]) != 1 {
				t.Fatalf("missing %s operation", path)
			}
		}
		for _, secret := range []string{"private-test-gpt-key", "test-admin-secret", testDeviceKey, "session_secret", "mystdio_device_session"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("public schema disclosed credential details")
			}
		}
	}
	check("127.0.0.1:1234", "https://deck.example")
	check("198.51.100.1:1234", "http://deck.example")
	device := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, device)
	w := exchange(r, "PUT", "/api/settings/policy", `{"publicBaseUrl":"https://stored.example/"}`, nil, "", device, settings)
	responseAs[map[string]any](t, w, 200)
	check("127.0.0.1:1234", "https://stored.example")
	t.Setenv("PUBLIC_BASE_URL", "https://entrobane.com/")
	check("127.0.0.1:1234", "https://entrobane.com")
}

func TestGPTIndexReturnsReadableOverview(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("GPT_API_KEY", "private-test-gpt-key")
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, _ := testServer(t, true)
	router := server.Router()
	device := loginCookie(t, router, testDeviceKey)
	settings := unlockCookie(t, router, device)
	headers := map[string]string{"Authorization": "Bearer private-test-gpt-key"}
	root := filepath.Join(filepath.Dir(server.iconDir), "synmensis")
	long := []rune(strings.Repeat("目录📚", 3000))

	index := func(query string) map[string]any {
		t.Helper()
		return responseAs[map[string]any](t, exchange(router, "GET", "/api/gpt/index"+query, "", headers, ""), 200)
	}
	assertOverview := func(got map[string]any, name, content string, truncated bool) {
		t.Helper()
		if got["indexPath"] != name || got["indexContent"] != content || got["indexTruncated"] != truncated {
			t.Errorf("overview for %q: path=%v, content chars=%d, truncated=%v", name,
				got["indexPath"], len([]rune(fmt.Sprint(got["indexContent"]))), got["indexTruncated"])
		}
	}
	assertListingOnly := func(got map[string]any, dir string, count int) {
		t.Helper()
		items, ok := got["items"].([]any)
		if len(got) != 2 || got["dir"] != dir || !ok || len(items) != count {
			t.Errorf("listing without an overview for %q: %v", dir, got)
		}
	}
	assertListingOnly(index(""), "", 0)

	// Seed repository bytes directly. Deck's write API forbids _index.md edits.
	for name, content := range map[string]string{
		"README.md":         "# Root overview",
		"wiki/_index.md":    "# Wiki overview",
		"wiki/note.md":      "# Wiki note",
		"daily/note.md":     "# Daily note",
		"project/_index.md": string(long),
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertOverview(index(""), "README.md", "# Root overview", false)
	wiki := index("?dir=wiki")
	assertOverview(wiki, "wiki/_index.md", "# Wiki overview", false)
	if items := fmt.Sprint(wiki["items"]); !strings.Contains(items, "wiki/note.md") {
		t.Error("overview replaced the live directory listing")
	}
	assertListingOnly(index("?dir=daily"), "daily", 1)
	assertOverview(index("?dir=project"), "project/_index.md", string(long[:8000]), true)

	responseAs[map[string]any](t, exchange(router, "PUT", "/api/settings/policy",
		`{"gptMaxDocChars":2000,"gptAllowRootDocs":false}`, nil, "", device, settings), 200)
	assertOverview(index("?dir=project"), "project/_index.md", string(long[:2000]), true)
	assertListingOnly(index(""), "", 3)
}
