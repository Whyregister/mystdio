package api

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mystdio-deck/internal/synmensis"
	"mystdio-deck/internal/todo"
)

func TestWebDocTreeConflictAndHardWriteBoundaries(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, _ := testServer(t, true)
	r := server.Router()
	device := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, device)
	path := func(name string) string { return "/api/synmensis/doc?path=" + url.QueryEscape(name) }
	update := func(content, sha string) string { return fmt.Sprintf(`{"content":%q,"expectedSha":%q}`, content, sha) }
	first := responseAs[synmensis.Document](t, requestJSON(r, "POST", path("wiki/文 件#.md"), `{"content":"---\ntags: [索引]\n---\n# 新建内容"}`, device), 201)
	if first.Readonly || first.Path != "wiki/文 件#.md" {
		t.Fatalf("new document=%+v", first)
	}
	tree := responseAs[struct{ Items []synmensis.TreeItem }](t, requestJSON(r, "GET", "/api/synmensis/tree?dir=wiki", "", device), 200)
	if len(tree.Items) != 1 || tree.Items[0].Metadata == nil || tree.Items[0].Title != "新建内容" {
		t.Fatalf("tree=%+v", tree)
	}
	responseAs[map[string]any](t, requestJSON(r, "POST", path(first.Path), `{"content":"duplicate"}`, device), 409)
	next := responseAs[synmensis.Document](t, requestJSON(r, "PUT", path(first.Path), update("# 远端修订", first.SHA), device), 200)
	body := responseAs[struct{ Latest synmensis.Document }](t, requestJSON(r, "PUT", path(first.Path), update("# 本机草稿", first.SHA), device), 409)
	if body.Latest.SHA != next.SHA || body.Latest.Content != "# 远端修订" {
		t.Fatal("conflict omitted latest version")
	}
	responseAs[map[string]any](t, requestJSON(r, "DELETE", path(first.Path), fmt.Sprintf(`{"expectedSha":%q}`, first.SHA), device), 409)
	responseAs[map[string]any](t, requestJSON(r, "DELETE", path(first.Path), fmt.Sprintf(`{"expectedSha":%q}`, next.SHA), device), 200)
	search := responseAs[struct{ Items []any }](t, requestJSON(r, "GET", "/api/synmensis/search?q="+url.QueryEscape("远端"), "", device), 200)
	if len(search.Items) != 0 {
		t.Fatal("deleted document remained indexed")
	}

	indexName := filepath.Join(filepath.Dir(server.iconDir), "synmensis", "wiki", "_INDEX.MD")
	if err := os.WriteFile(indexName, []byte("# 原始索引"), 0600); err != nil {
		t.Fatal(err)
	}
	index := responseAs[synmensis.Document](t, requestJSON(r, "GET", path("wiki/_INDEX.MD"), "", device), 200)
	if !index.Readonly {
		t.Fatal("_index.md reported writable")
	}
	for _, tc := range []struct{ method, body string }{
		{"POST", `{"content":"forbidden"}`}, {"PUT", update("forbidden", index.SHA)}, {"DELETE", fmt.Sprintf(`{"expectedSha":%q}`, index.SHA)},
	} {
		responseAs[map[string]any](t, requestJSON(r, tc.method, path(index.Path), tc.body, device), 403)
	}
	responseAs[map[string]any](t, requestJSON(r, "POST", path("_system/templates/edit.md"), `{"content":"protected"}`, device), 403)
	responseAs[map[string]any](t, exchange(r, "PUT", "/api/settings/policy", `{"webAllowSystemWrite":true}`, nil, "", device, settings), 200)
	responseAs[synmensis.Document](t, requestJSON(r, "POST", path("_system/templates/edit.md"), `{"content":"allowed"}`, device), 201)
	responseAs[map[string]any](t, requestJSON(r, "POST", path("_system/templates/_index.md"), `{"content":"forbidden"}`, device), 403)
	responseAs[map[string]any](t, requestJSON(r, "POST", path("wiki/../_system/templates/edit.md"), `{"content":"forbidden"}`, device), 400)
	responseAs[map[string]any](t, requestJSON(r, "GET", path(".git/config"), "", device), 400)
}

func TestDashboardAndSynmensisUseSameRepositoryAndIndex(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, _ := testServer(t, true)
	r := server.Router()
	device := loginCookie(t, r, testDeviceKey)
	tasks := responseAs[todo.Document](t, requestJSON(r, "GET", "/api/todo", "", device), 200)
	web := responseAs[synmensis.Document](t, requestJSON(r, "GET", "/api/synmensis/doc?path=TODO.md", "", device), 200)
	if tasks.SHA != web.SHA || tasks.Content != web.Content {
		t.Fatal("Dashboard TODO and vault document have different revisions")
	}
	responseAs[todo.Document](t, requestJSON(r, "PUT", "/api/todo", fmt.Sprintf(`{"content":"# 联动待办\n","expectedSha":%q}`, tasks.SHA), device), 200)
	found := responseAs[struct{ Items []struct{ Path string } }](t, requestJSON(r, "GET", "/api/synmensis/search?q="+url.QueryEscape("联动待办"), "", device), 200)
	if len(found.Items) != 1 || found.Items[0].Path != "TODO.md" {
		t.Fatalf("Dashboard write did not update search: %+v", found)
	}

	note := responseAs[synmensis.Document](t, requestJSON(r, "POST", "/api/synmensis/quick-note", `{"title":"共用闪念","content":"一份文档"}`, device), 201)
	cd := responseAs[todo.Document](t, requestJSON(r, "GET", "/api/afflatus/file?path="+url.QueryEscape("共用闪念.md"), "", device), 200)
	if note.SHA != cd.SHA || note.Content != cd.Content {
		t.Fatal("Dashboard afflatus reads a different document")
	}

	const name = "inbox/2026-12-01_确认单.md"
	initial := "---\nstatus: pending\n---\n\n## 一条提案\n- [ ] 采纳\n- [ ] 拒绝\n- 建议内容：测试\n"
	doc, err := server.knowledge.WriteFile(context.Background(), name, initial, "", "seed")
	if err != nil {
		t.Fatal(err)
	}
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/synmensis/reviews", "", device), 200)
	responseAs[synmensis.Review](t, requestJSON(r, "GET", "/api/synmensis/reviews/detail?path="+url.QueryEscape(name), "", device), 200)
	change := fmt.Sprintf(`{"path":%q,"expectedSha":%q,"decisions":[{"index":1,"decision":"accept"}]}`, name, doc.SHA)
	review := responseAs[synmensis.Review](t, requestJSON(r, "POST", "/api/synmensis/reviews/decide", change, device), 200)
	if review.AcceptedCount != 1 || review.Status != "pending" {
		t.Fatalf("review=%+v", review)
	}
	responseAs[map[string]any](t, requestJSON(r, "POST", "/api/synmensis/reviews/decide", change, device), 409)
	stored, err := server.knowledge.ReadFile(context.Background(), name, "")
	if err != nil || stored.Content != strings.Replace(initial, "[ ] 采纳", "[x] 采纳", 1) {
		t.Fatalf("wrong review persistence: %v %v", stored, err)
	}
}
