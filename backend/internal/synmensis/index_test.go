package synmensis

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"mystdio-deck/internal/db"
)

func testEngine(t *testing.T, repo RepoStore) *Engine {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	engine, err := NewEngine(repo, store)
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestIncrementalForgejoIndex(t *testing.T) {
	var mu sync.Mutex
	revision := "tree1"
	entries := []TreeEntry{
		{Path: "wiki/weekly.md", SHA: "week1", Type: "blob"},
		{Path: "daily/report.md", SHA: "daily", Type: "blob"},
		{Path: "wiki/old.md", SHA: "old", Type: "blob"},
		{Path: "wiki/archive.md", SHA: "archive", Type: "blob"},
		{Path: "_system/guide.md", SHA: "system", Type: "blob"},
		{Path: "_system/spool/chat.md", SHA: "spool", Type: "blob"},
		{Path: "wiki/_index.md", SHA: "index", Type: "blob"},
		{Path: ".obsidian/notes.md", SHA: "hidden", Type: "blob"},
		{Path: "wiki/alias.md", SHA: "alias", Type: "blob", GitMode: "120000"},
	}
	blobs := map[string]string{
		"week1":   "---\ntags: [自动化, AI]\nstatus: active\nupdated: 2026-12-01\n---\n~~~\n# 假标题\n~~~\n# 中文周报\n中文周报用于 automation 和 PPT。",
		"week2":   "---\ntags: [自动化]\n---\n# 中文周报\n已更新 automation。",
		"daily":   "# 原语\n今日用周报检查 automation。",
		"old":     "---\nstatus: outdated\n---\n# 旧周报\nautomation",
		"archive": "---\nstatus: archived\n---\n# 归档周报\nautomation",
		"system":  "# 系统说明\nautomation",
	}
	hits := map[string]int{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "token deck-primary" {
			t.Error("preferred Forgejo token missing")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/git/trees/main"):
			if r.URL.Query().Get("recursive") != "1" {
				t.Error("recursive parameter omitted")
			}
			json.NewEncoder(w).Encode(map[string]any{"sha": revision, "tree": entries})
		case strings.Contains(r.URL.Path, "/git/blobs/"):
			sha := filepath.Base(r.URL.Path)
			hits[sha]++
			body, ok := blobs[sha]
			if !ok {
				http.NotFound(w, r)
				return
			}
			encoded := base64.StdEncoding.EncodeToString([]byte(body))
			if sha == "week1" {
				encoded = "\t" + encoded[:4] + " \r\n\u00a0" + encoded[4:]
			}
			json.NewEncoder(w).Encode(map[string]string{"content": encoded})
		default:
			t.Errorf("unexpected index request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	t.Setenv("FORGEJO_BASE_URL", api.URL)
	t.Setenv("FORGEJO_REPO", "owner/repo")
	t.Setenv("FORGEJO_BRANCH", "main")
	t.Setenv("FORGEJO_DECK_TOKEN", "deck-primary")
	t.Setenv("FORGEJO_TOKEN", "legacy-secondary")
	t.Setenv("GPT_ALLOW_DAILY", "")
	repo, err := ConfiguredStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine := testEngine(t, repo)
	ctx := context.Background()
	syncAndCheck := func(force bool, updated, deleted int, skipped bool) {
		t.Helper()
		stat, err := engine.Sync(ctx, force)
		if err != nil || stat.Updated != updated || stat.Deleted != deleted || stat.Skipped != skipped {
			t.Fatalf("sync = %+v %v", stat, err)
		}
	}
	syncAndCheck(false, 5, 0, false)
	syncAndCheck(false, 0, 0, true)
	mu.Lock()
	initial := len(hits)
	if initial != 5 || hits["week1"] != 1 {
		t.Errorf("initial blob hits = %v", hits)
	}
	mu.Unlock()
	policy := DefaultPolicy()
	for _, tc := range []struct {
		query, tag, dir string
		count           int
		cached          bool
	}{
		{"automation", "", "", 2, false}, {"中文周报", "", "", 1, true},
		{"周报", "", "wiki", 1, true}, {"周", "", "wiki", 1, true}, {"AI", "", "wiki", 1, true},
		{"PPT", "", "wiki", 1, true}, {"周报 automation", "", "wiki", 1, true}, {"", "自动化", "", 1, true},
		{"中文周报\" OR *", "", "", 0, false}, {"%", "", "", 0, false},
	} {
		found, err := engine.Search(ctx, SearchOpts{Query: tc.query, Tag: tc.tag, Dir: tc.dir, FilterFn: policy.CanGPTRead})
		if err != nil || len(found) != tc.count {
			t.Fatalf("%q/%s got %v: %v", tc.query, tc.tag, found, err)
		}
		if tc.cached && (found[0].Title != "中文周报" || found[0].UpdatedAt != "2026-12-01" || len(found[0].Tags) != 2) {
			t.Fatalf("metadata = %+v", found[0])
		}
	}
	web, err := engine.Search(ctx, SearchOpts{Query: "automation", IncludeArchived: true, FilterFn: policy.CanWebRead})
	if err != nil || len(web) != 5 {
		t.Fatalf("web search = %v %v", web, err)
	}
	mu.Lock()
	revision, entries[0].SHA = "tree2", "week2"
	mu.Unlock()
	syncAndCheck(false, 1, 0, false)
	mu.Lock()
	if hits["week2"] != 1 || hits["daily"] != 1 || len(hits) != initial+1 {
		t.Errorf("incremental blob hits = %v", hits)
	}
	revision, entries = "tree3", entries[1:]
	mu.Unlock()
	syncAndCheck(false, 0, 1, false)
	found, err := engine.Search(ctx, SearchOpts{Query: "已更新", FilterFn: policy.CanWebRead})
	if err != nil || len(found) != 0 {
		t.Fatalf("removed row still searchable: %v %v", found, err)
	}
	syncAndCheck(true, 4, 0, false)
}

func TestGitTreePaging(t *testing.T) {
	var pages []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		sha := "snapshot"
		if page == "" {
			if !strings.HasSuffix(r.URL.Path, "/main") {
				t.Error("initial page did not use branch")
			}
			page = "1"
		} else if !strings.HasSuffix(r.URL.Path, "/"+sha) {
			t.Error("subsequent page was not pinned to the first snapshot")
		}
		pages = append(pages, page)
		fmt.Fprintf(w, `{"sha":"%s","truncated":true,"total_count":2,"tree":[{"path":"wiki/%s.md","type":"blob"}]}`, sha, page)
	}))
	defer api.Close()
	t.Setenv("FORGEJO_BASE_URL", api.URL)
	t.Setenv("FORGEJO_REPO", "owner/repo")
	t.Setenv("FORGEJO_BRANCH", "main")
	repo, err := ConfiguredForgejo()
	if err != nil {
		t.Fatal(err)
	}
	_, tree, err := repo.ListTree(context.Background())
	if err != nil || len(tree) != 2 || strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages = %v tree = %v err = %v", pages, tree, err)
	}
}

func TestIndexWritesThrough(t *testing.T) {
	ctx := context.Background()
	engine := testEngine(t, NewLocalStore(t.TempDir()))
	query := func(text string, count int) {
		t.Helper()
		results, err := engine.Search(ctx, SearchOpts{Query: text, FilterFn: DefaultPolicy().CanWebRead})
		if err != nil || len(results) != count {
			t.Fatalf("search %q = %v %v", text, results, err)
		}
	}
	doc, err := engine.WriteFile(ctx, "wiki/test.md", "# 新建测试\n\n待办内容", "", "save")
	if err != nil {
		t.Fatal(err)
	}
	query("待办", 1)
	doc, err = engine.WriteFile(ctx, doc.Path, "# 修订测试", doc.SHA, "save")
	if err != nil {
		t.Fatal(err)
	}
	query("待办", 0)
	query("修订测试", 1)
	if err := engine.DeleteFile(ctx, doc.Path, doc.SHA, "remove"); err != nil {
		t.Fatal(err)
	}
	query("修订测试", 0)
}
