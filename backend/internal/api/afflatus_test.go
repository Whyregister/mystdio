package api

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAfflatusHTTPContract(t *testing.T) {
	r, icons := testRouter(t, "secret")
	cookie := loginCookie(t, r, testDeviceKey)
	dir := filepath.Join(filepath.Dir(icons), "afflatus")
	if err := os.MkdirAll(filepath.Join(dir, "下层"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"_index.md":    "# 灵感索引",
		"下层/_index.md": "# 子目录索引",
		"下层/草稿.md":     "# 草稿\r\n\r\n原文\r\n",
		"图片.png":       "attachment",
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	type listing struct {
		Items []string
	}
	type document struct {
		Path, SHA, Content string
	}
	const base = "/api/afflatus/file?path="
	list := func() []string {
		return responseAs[listing](t, requestJSON(r, "GET", "/api/afflatus", "", cookie), 200).Items
	}
	if items := list(); !reflect.DeepEqual(items, []string{"下层/草稿.md"}) {
		t.Fatalf("listed %q", items)
	}
	existing := base + url.QueryEscape("下层/草稿.md")
	doc := responseAs[document](t, requestJSON(r, "GET", existing, "", cookie), 200)
	if doc.Path != "下层/草稿.md" || doc.Content != "# 草稿\r\n\r\n原文\r\n" || doc.SHA == "" {
		t.Fatalf("read %+v", doc)
	}
	createdURL := base + url.QueryEscape("新灵感.md")
	const newContent = `{"content":"# 新灵感\n"}`
	responseAs[map[string]string](t, requestJSON(r, "POST", createdURL, newContent, nil), 401)
	created := responseAs[document](t, requestJSON(r, "POST", createdURL, newContent, cookie), 201)
	if created.Content != "# 新灵感\n" || created.Path != "新灵感.md" {
		t.Fatalf("created %+v", created)
	}
	responseAs[map[string]string](t, requestJSON(r, "POST", createdURL, newContent, cookie), 409)
	update := fmt.Sprintf(`{"content":"# 新灵感\n\n正文","expectedSha":%q}`, created.SHA)
	saved := responseAs[document](t, requestJSON(r, "PUT", createdURL, update, cookie), 200)
	if saved.SHA == created.SHA || saved.Content != "# 新灵感\n\n正文" {
		t.Fatalf("saved %+v", saved)
	}
	responseAs[map[string]string](t, requestJSON(r, "PUT", createdURL, update, cookie), 409)
	staleDelete := fmt.Sprintf(`{"expectedSha":%q}`, created.SHA)
	responseAs[map[string]string](t, requestJSON(r, "DELETE", createdURL, staleDelete, cookie), 409)
	remove := fmt.Sprintf(`{"expectedSha":%q}`, saved.SHA)
	responseAs[map[string]bool](t, requestJSON(r, "DELETE", createdURL, remove, cookie), 200)
	responseAs[map[string]string](t, requestJSON(r, "GET", createdURL, "", cookie), 404)
	if items := list(); !reflect.DeepEqual(items, []string{"下层/草稿.md"}) {
		t.Fatalf("listed after deletion %q", items)
	}
	for _, invalid := range []string{"../TODO.md", "下层/../_index.md", "_index.md", "下层/_INDEX.MD", "下层\\草稿.md"} {
		target := base + url.QueryEscape(invalid)
		responseAs[map[string]string](t, requestJSON(r, "GET", target, "", cookie), 400)
		responseAs[map[string]string](t, requestJSON(r, "POST", target, newContent, cookie), 400)
	}
	if index, err := os.ReadFile(filepath.Join(dir, "_index.md")); err != nil || string(index) != "# 灵感索引" {
		t.Fatalf("index = %q, %v", index, err)
	}
}
