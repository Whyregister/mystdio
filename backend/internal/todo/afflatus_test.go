package todo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestAfflatusForgejoContract(t *testing.T) {
	const prefix = "/forge/api/v1/repos/owner/tasks/contents/afflatus"
	const note = "草稿/想法.md"
	const source = "\ufeff# 想法\r\n"
	const changed = "# 编辑后\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(source))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/forge/api/v1/repos/owner/tasks/git/trees/work/next" {
			if r.URL.Query().Get("recursive") != "1" || r.Header.Get("Authorization") != "token forge-token" ||
				!strings.HasSuffix(r.URL.EscapedPath(), "/trees/work%2Fnext") {
				t.Errorf("incorrect tree request: %s", r.URL)
			}
			json.NewEncoder(w).Encode(map[string]any{"sha": "tree1", "tree": []map[string]string{
				{"path": "afflatus/_index.md", "type": "blob", "mode": "100644"},
				{"path": "afflatus/草稿", "type": "tree", "mode": "040000"},
				{"path": "afflatus/草稿/_index.md", "type": "blob", "mode": "100644"},
				{"path": "afflatus/" + note, "type": "blob", "mode": "100644"},
				{"path": "afflatus/跳转.md", "type": "blob", "mode": "120000"},
			}})
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix) || r.Header.Get("Authorization") != "token forge-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix)
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("ref") != "work/next" {
				t.Errorf("incorrect branch: %s", r.URL)
			}
			var result any
			switch path {
			case "/" + note:
				result = map[string]string{"type": "file", "sha": "original", "content": encoded}
			case "/跳转.md":
				result = map[string]string{"type": "symlink", "sha": "original", "content": encoded}
			default:
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		var payload struct {
			Content, SHA, Branch, Message string
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Branch != "work/next" || !strings.HasPrefix(payload.Message, "note(deck):") {
			t.Errorf("incorrect payload: %+v %v", payload, err)
			w.WriteHeader(400)
			return
		}
		switch r.Method {
		case http.MethodPost:
			if path != "/新增.md" || payload.SHA != "" || payload.Content != base64.StdEncoding.EncodeToString([]byte(changed)) {
				t.Errorf("incorrect create: %s %+v", path, payload)
			}
			w.WriteHeader(201)
		case http.MethodPut:
			if path != "/"+note || payload.SHA != "original" || payload.Content != base64.StdEncoding.EncodeToString([]byte(changed)) {
				t.Errorf("incorrect update: %s %+v", path, payload)
			}
		case http.MethodDelete:
			if path != "/"+note || payload.SHA != "original" || payload.Content != "" {
				t.Errorf("incorrect delete: %s %+v", path, payload)
			}
			w.WriteHeader(200)
			return
		default:
			w.WriteHeader(405)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"content": map[string]string{"sha": "saved"}})
	}))
	defer server.Close()
	t.Setenv("AFFLATUS_DIR", "")
	configureForgejo(t, server.URL+"/forge/")
	svc := NewAfflatusService(t.TempDir())
	ctx := context.Background()
	list, err := svc.List(ctx)
	if err != nil || !slices.Equal(list.Items, []string{note}) || list.Mode != "forgejo" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	doc, err := svc.Read(ctx, note)
	if err != nil || doc.Content != source || doc.Path != note || doc.SHA != "original" {
		t.Fatalf("read = %+v, %v", doc, err)
	}
	if _, err := svc.Read(ctx, "跳转.md"); !errors.Is(err, ErrDocumentNotFound) {
		t.Fatalf("read symlink = %v", err)
	}
	created, err := svc.Write(ctx, "新增.md", changed, "")
	if err != nil || created.Path != "新增.md" || created.SHA != "saved" {
		t.Fatalf("create = %+v, %v", created, err)
	}
	updated, err := svc.Write(ctx, note, changed, doc.SHA)
	if err != nil || updated.Content != changed || updated.SHA != "saved" {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	if err := svc.Delete(ctx, note, "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale delete = %v", err)
	}
	if err := svc.Delete(ctx, note, doc.SHA); err != nil {
		t.Fatalf("delete = %v", err)
	}
}
