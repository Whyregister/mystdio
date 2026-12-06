package todo

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mystdio-deck/internal/targethttp"
)

func TestMarkdownLosslessMoves(t *testing.T) {
	start := "# 待办\n\n用任务列表记下待办。\n<!-- 说明\n## 近期\n-->\n\n## 近期\n\n- [ ] <!-- 近期事项 -->\n\n" +
		"## 本周重点\n\n原来的段落  \n\n```md\n## 已完成\n- [ ] 示例\n```\n\n## 以后\n\n- [ ] 将来\n  - [ ] 子任务\n    细节\n\n## 已完成\n\n- [x] 更早\n"
	content, err := applyOperations("\xef\xbb\xbf"+strings.ReplaceAll(start, "\n", "\r\n")+"\r", []Operation{
		{Op: "add", Text: "  第一行\r\n第二行  "},
		{Op: "toggle", Section: "以后", RawLine: "- [ ] 将来", Completed: true},
	})
	want := strings.Replace(start, "- [ ] <!-- 近期事项 -->", "- [ ] 第一行 第二行", 1)
	want = strings.Replace(want, "- [ ] 将来\n  - [ ] 子任务\n    细节\n", "", 1)
	want = strings.Replace(want, "- [x] 更早", "- [x] 将来\n  - [ ] 子任务\n    细节\n- [x] 更早", 1)
	if err != nil || content != want {
		t.Fatalf("edit error %v\n got %q\nwant %q", err, content, want)
	}
	reopened, err := applyOperations(content, []Operation{{Op: "toggle", Section: "已完成", RawLine: "- [x] 将来"}})
	want = strings.Replace(want, "- [x] 将来\n  - [ ] 子任务\n    细节\n", "", 1)
	want = strings.Replace(want, "- [ ] 第一行 第二行\n", "- [ ] 第一行 第二行\n- [ ] 将来\n  - [ ] 子任务\n    细节\n", 1)
	if err != nil || reopened != want {
		t.Fatalf("reopen error %v\n got %q\nwant %q", err, reopened, want)
	}
}

func TestMarkdownDuplicateDeleteAndMissingSections(t *testing.T) {
	initial := "# 待办\r\r## 以后\r\r- [ ] 同名\r  第一个\r- [ ] 同名\r  第二个\r"
	content, err := applyOperations(initial, []Operation{
		{Op: "delete", Section: "以后", RawLine: "- [ ] 同名", LineIndex: 6},
		{Op: "toggle", RawLine: "- [ ] 同名", Completed: true},
	})
	want := "# 待办\n\n## 以后\n\n\n## 已完成\n- [x] 同名\n  第一个\n"
	if err != nil || content != want {
		t.Fatalf("edit error %v\n got %q\nwant %q", err, content, want)
	}
	content, err = applyOperations("# 待办\n\n## 近期\n\n- [ ] <!-- 近期事项 -->\n\n## 已完成\n- [X] 做完\n  孩子\n",
		[]Operation{{Op: "toggle", RawLine: "- [X] 做完"}})
	want = "# 待办\n\n## 近期\n\n- [ ] 做完\n  孩子\n\n## 已完成\n"
	if err != nil || content != want {
		t.Fatalf("reopen error %v\n got %q\nwant %q", err, content, want)
	}
	_, err = applyOperations(content, []Operation{{Op: "delete", Section: "已完成", RawLine: "- [ ] 做完"}})
	if !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("wrong section: %v", err)
	}
}

func TestLocalStorageAndRawConflicts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FORGEJO_BASE_URL", "")
	svc := NewService(dir)
	ctx := context.Background()
	first, err := svc.Get(ctx, "")
	want := "# 待办\n\n用任务列表记下待办，完成后勾选并移到「已完成」。\n\n## 近期\n\n- [ ] <!-- 近期事项 -->\n\n## 以后\n\n- [ ] <!-- 以后事项 -->\n\n## 已完成\n"
	if err != nil || first.Content != want || first.SHA != fmt.Sprintf("%x", sha256.Sum256([]byte(want))) ||
		first.Mode != "local" || first.Path != "todo.md" || first.UpdatedAt <= 0 {
		t.Fatalf("seed = %+v, %v", first, err)
	}
	if _, err := svc.Get(ctx, `"`+first.SHA+`"`); !errors.Is(err, ErrNotModified) {
		t.Fatalf("conditional GET = %v", err)
	}
	saved, err := svc.SaveRaw(ctx, "\xef\xbb\xbf# 待办\r\n\r\n", first.SHA, "")
	if err != nil || saved.Content != "# 待办\n" || saved.SHA == first.SHA {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	if bytes, err := os.ReadFile(filepath.Join(dir, "todo.md")); err != nil || string(bytes) != saved.Content {
		t.Fatalf("stored bytes = %q, %v", bytes, err)
	}
	for _, sha := range []string{"", first.SHA} {
		latest, err := svc.SaveRaw(ctx, "do not write", sha, "")
		if !errors.Is(err, ErrConflict) || latest.SHA != saved.SHA {
			t.Fatalf("conflict = %+v, %v", latest, err)
		}
	}
	for _, content := range []string{strings.Repeat("a", (512<<10)+1), "\xff"} {
		if _, err := svc.SaveRaw(ctx, content, saved.SHA, ""); !errors.Is(err, ErrInvalidContent) {
			t.Fatalf("invalid content error = %v", err)
		}
	}
}

func TestLocalConcurrentRawWrites(t *testing.T) {
	t.Setenv("FORGEJO_BASE_URL", "")
	dir := t.TempDir()
	first, second := NewService(dir), NewService(dir)
	ctx := context.Background()
	original, err := first.Get(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		doc *Document
		err error
	}
	writes := make(chan result, 2)
	for i, service := range []*Service{first, second} {
		go func() {
			doc, err := service.SaveRaw(ctx, fmt.Sprintf("edit %d", i), original.SHA, "")
			writes <- result{doc, err}
		}()
	}
	a, b := <-writes, <-writes
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || !errors.Is(b.err, ErrConflict) || a.doc == nil || b.doc == nil || a.doc.SHA != b.doc.SHA {
		t.Fatalf("simultaneous saves = %+v and %+v", a, b)
	}
}

func TestCommitMessages(t *testing.T) {
	for _, tc := range []struct {
		ops  []Operation
		want string
	}{
		{[]Operation{{Op: "add", Text: " new\n item "}}, "todo(deck): add new item"},
		{[]Operation{{Op: "add", Text: strings.Repeat("待", 80)}}, "todo(deck): add " + strings.Repeat("待", 71) + "…"},
		{[]Operation{{Op: "toggle", RawLine: "- [x] finished"}}, "todo(deck): reopen finished"},
		{[]Operation{{Op: "delete", RawLine: "  - [ ] child"}}, "todo(deck): remove child"},
		{[]Operation{{Op: "add"}, {Op: "delete"}}, "todo(deck): update 2 tasks"},
	} {
		if got := commitMessage(tc.ops); got != tc.want {
			t.Errorf("commit message = %q, want %q", got, tc.want)
		}
	}
}

func configureForgejo(t *testing.T, url string) {
	t.Helper()
	t.Setenv("FORGEJO_BASE_URL", url)
	t.Setenv("FORGEJO_TOKEN", "forge-token")
	t.Setenv("FORGEJO_DECK_TOKEN", "")
	t.Setenv("FORGEJO_REPO", "owner/tasks")
	t.Setenv("FORGEJO_BRANCH", "work/next")
	t.Setenv("FORGEJO_TODO_PATH", "notes/My TODO.md")
	t.Setenv("FORGEJO_AUTHOR_NAME", "")
	t.Setenv("FORGEJO_AUTHOR_EMAIL", "")
	// Forgejo is a configured service, independent of the setting for user-supplied URLs.
	t.Setenv("ALLOW_PRIVATE_TARGETS", "false")
}

func TestForgejoStorageContract(t *testing.T) {
	updatedContent := "更新\n"
	date := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var methods []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		methods = append(methods, r.Method)
		if r.URL.EscapedPath() != "/forge/api/v1/repos/owner/tasks/contents/notes/My%20TODO.md" ||
			r.Header.Get("Authorization") != "token forge-token" {
			t.Errorf("Forgejo request = %s %s auth %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("ref") != "work/next" {
				t.Errorf("ref = %q", r.URL.RawQuery)
			}
			switch got := r.Header.Get("If-None-Match"); got {
			case "\"blob-old\"":
				w.WriteHeader(http.StatusNotModified)
				return
			case "", "blob-old":
			default:
				t.Errorf("If-None-Match = %q", got)
			}
			encoded := base64.StdEncoding.EncodeToString([]byte("\xef\xbb\xbf旧\r\n"))
			json.NewEncoder(w).Encode(map[string]any{
				"content": encoded[:4] + " \t\r\n" + encoded[4:], "sha": "blob-old", "last_committer_date": date,
			})
			return
		}
		var body struct {
			Content, SHA, Branch, Message string
			Author, Committer             struct{ Name, Email string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("write body = %+v, %v", body, err)
		}
		if body.Content != base64.StdEncoding.EncodeToString([]byte(updatedContent)) || body.SHA != "blob-old" ||
			body.Branch != "work/next" || body.Message != "todo(deck): edit TODO.md" ||
			body.Author.Name != "MyStdio Deck" || body.Author.Email != "deck@mystdio.local" || body.Author != body.Committer {
			t.Errorf("write payload = %+v", body)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"content": map[string]string{"sha": "blob-new"},
			"commit":  map[string]any{"committer": map[string]any{"date": date}},
		})
	}))
	defer server.Close()
	configureForgejo(t, server.URL+"/forge/")
	svc := NewService(t.TempDir())
	ctx := context.Background()
	doc, err := svc.Get(ctx, "")
	if err != nil || doc.Content != "旧\n" || doc.SHA != "blob-old" || doc.Mode != "forgejo" ||
		doc.Repo != "owner/tasks" || doc.Branch != "work/next" || doc.Path != "notes/My TODO.md" || doc.UpdatedAt != date.UnixMilli() {
		t.Fatalf("document = %+v, %v", doc, err)
	}
	for _, etag := range []string{"\"blob-old\"", "blob-old"} {
		if _, err := svc.Get(ctx, etag); !errors.Is(err, ErrNotModified) {
			t.Fatalf("GET %q = %v", etag, err)
		}
	}
	saved, err := svc.SaveRaw(ctx, "更新\r\n", doc.SHA, "")
	if err != nil || saved.SHA != "blob-new" || saved.Content != updatedContent || saved.UpdatedAt != date.UnixMilli() {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(methods, ","); got != "GET,GET,GET,PUT" {
		t.Fatalf("methods = %s", got)
	}
}

func TestForgejoCreateMissing(t *testing.T) {
	const markdown = "# 待办\n"
	var created bool
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/v1/repos/owner/tasks/contents/TODO.md" {
			t.Errorf("default path = %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("ref") != "main" {
				t.Errorf("default ref = %q", r.URL.RawQuery)
			}
			if !created {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{
				"sha": "new", "content": base64.StdEncoding.EncodeToString([]byte(markdown)),
			})
		case http.MethodPost:
			if created {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["sha"] != nil ||
				body["branch"] != "main" || body["message"] != "initialize tasks" ||
				body["content"] != base64.StdEncoding.EncodeToString([]byte(markdown)) {
				t.Errorf("create payload = %+v, %v", body, err)
			}
			created = true
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{"content": map[string]string{"sha": "new"}})
		default:
			t.Errorf("unexpected request %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	configureForgejo(t, server.URL)
	t.Setenv("FORGEJO_BRANCH", "")
	t.Setenv("FORGEJO_TODO_PATH", "")
	svc := NewService(t.TempDir())
	ctx := context.Background()
	if _, err := svc.Get(ctx, ""); !errors.Is(err, ErrDocumentNotFound) {
		t.Fatalf("missing Forgejo file error = %v", err)
	}
	doc, err := svc.SaveRaw(ctx, markdown, "", "initialize tasks")
	if err != nil || doc.SHA != "new" || doc.Content != markdown {
		t.Fatalf("created = %+v, %v", doc, err)
	}
	latest, err := svc.SaveRaw(ctx, "do not replace", "", "")
	if !errors.Is(err, ErrConflict) || latest == nil || *latest != *doc {
		t.Fatalf("duplicate create = %+v, %v", latest, err)
	}
}

func TestForgejoRejectsInvalidRepoAndMetadataTarget(t *testing.T) {
	configureForgejo(t, "http://169.254.169.254")
	for _, repo := range []string{"owner", "owner/", "/tasks", "owner/tasks/extra", "owner/.."} {
		t.Setenv("FORGEJO_REPO", repo)
		_, err := NewService(t.TempDir()).Get(context.Background(), "")
		if err == nil || err.Error() != "FORGEJO_REPO must be owner/repo" {
			t.Fatalf("repo %q error = %v", repo, err)
		}
	}
	t.Setenv("FORGEJO_REPO", "owner/tasks")
	_, err := NewService(t.TempDir()).Get(context.Background(), "")
	if !errors.Is(err, targethttp.ErrBlockedTarget) {
		t.Fatalf("metadata target error = %v", err)
	}
}

func TestForgejoConflictReplay(t *testing.T) {
	const original = "## 近期\n\n- [ ] task\n\n## 以后\n"
	for _, tc := range []struct {
		name       string
		status     int
		remote     string
		secondFail bool
		stale      bool
		wantReads  int
		wantWrites int
	}{
		{"replay HTTP 409", 409, original + "- [ ] remote\n", false, false, 2, 2},
		{"replay HTTP 422", 422, original + "- [ ] remote\n", false, false, 2, 2},
		{"deleted remotely", 409, "## 近期\n\n## 以后\n- [ ] remote\n", false, false, 2, 1},
		{"second conflict", 422, original + "- [ ] remote\n", true, false, 3, 2},
		{"stale at read", 409, original + "- [ ] remote\n", false, true, 2, 1},
		{"stale and write conflict", 409, original + "- [ ] remote\n", true, true, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, writes := 0, 0
			const afterSecondConflict = "## 近期\n- [ ] newer\n"
			content, sha := original, "old"
			expectedSHA := sha
			if tc.stale {
				content, sha = tc.remote, "remote"
			}
			conflicted := false
			var mu sync.Mutex
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.Method {
				case http.MethodGet:
					reads++
					json.NewEncoder(w).Encode(map[string]string{"content": base64.StdEncoding.EncodeToString([]byte(content)), "sha": sha})
				case http.MethodPut:
					writes++
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["sha"] != sha ||
						body["message"] != "todo(deck): complete task" {
						t.Errorf("write = %+v, %v, current revision %s", body, err, sha)
					}
					if !conflicted && !tc.stale {
						conflicted = true
						content, sha = tc.remote, "remote"
						w.WriteHeader(tc.status)
						return
					}
					if tc.secondFail {
						content, sha = afterSecondConflict, "newer"
						w.WriteHeader(tc.status)
						return
					}
					data, err := base64.StdEncoding.DecodeString(fmt.Sprint(body["content"]))
					if err != nil || !strings.Contains(string(data), "- [ ] remote\n") ||
						!strings.Contains(string(data), "## 已完成\n- [x] task\n") || strings.Contains(string(data), "- [ ] task\n") {
						t.Errorf("replay wrote %q, %v", data, err)
					}
					json.NewEncoder(w).Encode(map[string]any{"content": map[string]string{"sha": "saved"}})
				default:
					t.Errorf("unexpected request %s", r.Method)
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			configureForgejo(t, server.URL)
			svc := NewService(t.TempDir())
			doc, err := svc.ApplyOps(context.Background(), expectedSHA, []Operation{
				{Op: "toggle", Completed: true, Section: "近期", RawLine: "- [ ] task"},
			})
			wantConflict := tc.secondFail || !strings.Contains(tc.remote, "- [ ] task")
			switch {
			case wantConflict:
				if !errors.Is(err, ErrConflict) || doc == nil || doc.SHA != sha || doc.Content != content {
					t.Fatalf("conflict = %+v, %v, want latest %s %q", doc, err, sha, content)
				}
			case err != nil || doc.SHA != "saved":
				t.Fatalf("replay = %+v, %v", doc, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if reads != tc.wantReads || writes != tc.wantWrites {
				t.Fatalf("reads, writes = %d, %d, want %d, %d", reads, writes, tc.wantReads, tc.wantWrites)
			}
		})
	}
}
