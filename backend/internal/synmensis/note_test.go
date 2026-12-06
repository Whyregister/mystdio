package synmensis

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"
)

type recordedRepo struct {
	RepoStore
	message string
}

func (r *recordedRepo) WriteFile(ctx context.Context, name, content, sha, message string) (*FileDocument, error) {
	r.message = message
	return r.RepoStore.WriteFile(ctx, name, content, sha, message)
}

func TestQuickNoteAndGPTInboxTemplates(t *testing.T) {
	ctx := context.Background()
	store := &recordedRepo{RepoStore: NewLocalStore(t.TempDir())}
	engine := testEngine(t, store)
	p := DefaultPolicy()
	req := NoteRequest{Title: " 周报 : 灵感? ", Tags: []string{"周报", "含冒号: 值"}, Content: "第一行\r\n第二行\r"}
	first, err := engine.CreateQuickNote(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != "afflatus/周报-灵感.md" || store.message != "note(deck): 周报 : 灵感?" ||
		strings.Contains(first.Content, "\r") || !strings.Contains(first.Content, "\n# 周报 : 灵感?\n\n第一行\n第二行\n") ||
		len(ParseMetadata(first.Path, first.Content).Tags) != 2 {
		t.Fatalf("quick note = %+v", first)
	}
	second, err := engine.CreateQuickNote(ctx, p, req)
	if err != nil || !regexp.MustCompile(`^afflatus/周报-灵感-\d{6}\.md$`).MatchString(second.Path) {
		t.Fatalf("duplicate note: %v %v", second, err)
	}
	if _, err := engine.CreateGPTInboxNote(ctx, p, NoteRequest{Target: "wiki", Content: "denied"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("GPT policy = %v", err)
	}
	now := time.Date(2026, 12, 1, 14, 5, 6, 0, time.UTC)
	inbox, err := engine.createNote(ctx, NoteRequest{Title: "GPT idea", Content: "body"}, "inbox", true, p.CanGPTWrite, now)
	if err != nil {
		t.Fatal(err)
	}
	if path.Base(inbox.Path) != "2026-12-01_140506_gpt_GPT-idea.md" ||
		!strings.Contains(inbox.Content, "date: 2026-12-01\nsource: [chatgpt]\ntags: []\nupdated: 2026-12-01") ||
		!strings.Contains(inbox.Content, "# GPT idea\n\n记录时间：2026-12-01 14:05:06\n\nbody\n") || store.message != "inbox(gpt): GPT idea" {
		t.Fatalf("inbox template = %+v", inbox)
	}
	p.GPTWriteDirs = append(p.GPTWriteDirs, "afflatus")
	note, err := engine.CreateGPTInboxNote(ctx, p, NoteRequest{Target: "afflatus", Content: "新想法"})
	if err != nil || note.Path != "afflatus/新想法.md" || strings.Contains(note.Content, "source:") {
		t.Fatalf("GPT afflatus = %v %v", note, err)
	}
}
