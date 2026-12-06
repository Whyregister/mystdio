package synmensis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPathBoundaries(t *testing.T) {
	for _, name := range []string{
		"", "/", "/wiki/a.md", "wiki/", "wiki//a.md", "wiki/./a.md", "wiki/../a.md",
		"wiki\\a.md", "C:wiki/a.md", "wiki/a?.md", "wiki/b\x00.md", "wiki/文件/.gitignore",
		".git/config", ".obsidian/app.json", ".obsidian-mobile/x.md", "wiki/NUL.md",
		"wiki/CONIN$.md", "wiki/COM¹.md", "wiki/name. ", "wiki/name.",
	} {
		if _, err := NormalizePath(name); !errors.Is(err, ErrPath) {
			t.Errorf("accepted invalid path %q", name)
		}
	}
	for _, name := range []string{"README.md", "wiki/含 空格#百分号%.md", "_system/templates/review.md", "wiki/_INDEX.MD"} {
		if normalized, err := NormalizePath(name); err != nil || name != normalized {
			t.Errorf("rejected %q: %v", name, err)
		}
	}
}

func TestWebAndGPTPolicyMatrix(t *testing.T) {
	t.Setenv("GPT_ALLOW_DAILY", "")
	p := DefaultPolicy()
	for _, tc := range []struct {
		path                                 string
		webRead, webWrite, gptRead, gptWrite bool
	}{
		{"TODO.md", true, true, true, false},
		{"README.md", true, true, true, false},
		{"AGENTS.md", true, true, true, false},
		{"inbox/新笔记.md", true, true, true, true},
		{"inbox/attachment.txt", true, true, true, false},
		{"wiki/文件.md", true, true, true, false},
		{"daily/2026/12/日记.md", true, true, true, false},
		{"afflatus/灵感.md", true, true, true, false},
		{"_system/templates/review.md", true, false, false, false},
		{"_SYSTEM/templates/review.md", true, false, false, false},
		{"inbox/lower/_INDEX.MD", true, false, true, false},
		{"inbox/.private.md", false, false, false, false},
		{"inbox/a.png", true, false, true, false},
	} {
		got := [4]bool{p.CanWebRead(tc.path), p.CanWebWrite(tc.path), p.CanGPTRead(tc.path), p.CanGPTWrite(tc.path)}
		want := [4]bool{tc.webRead, tc.webWrite, tc.gptRead, tc.gptWrite}
		if got != want {
			t.Errorf("%s: got %v want %v", tc.path, got, want)
		}
	}
	p.WebAllowSystemWrite, p.GPTAllowSystemRead = true, true
	p.GPTAllowDailyRead, p.GPTAllowRootDocs = false, false
	p.GPTWriteDirs = append(p.GPTWriteDirs, "afflatus", "_SYSTEM")
	if !p.CanWebWrite("_system/templates/review.md") || !p.CanGPTRead("_system/templates/review.md") ||
		!p.CanGPTWrite("afflatus/灵感.md") || p.CanGPTRead("daily/a.md") || p.CanGPTRead("TODO.md") ||
		p.CanGPTWrite("_SYSTEM/templates/review.md") || p.CanWebWrite("_system/_index.md") || p.Validate() == nil {
		t.Fatal("dynamic policy escaped hard boundaries")
	}
	t.Setenv("GPT_ALLOW_DAILY", "false")
	if DefaultPolicy().GPTAllowDailyRead {
		t.Fatal("explicit daily environment setting was ignored")
	}
}

func TestLocalStoreOptimisticWriteAndIndexProtection(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	local := NewLocalStore(dir)
	doc, err := local.WriteFile(ctx, "wiki/note.md", "初稿", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.WriteFile(ctx, "wiki/note.md", "覆盖", "", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("create existing: %v", err)
	}
	if _, err := local.WriteFile(ctx, "wiki/note.md", "覆盖", "stale", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	if _, err := local.ReadFile(ctx, doc.Path, `W/"`+doc.SHA+`"`); !errors.Is(err, ErrNotModified) {
		t.Fatalf("validator: %v", err)
	}
	if _, _, err := local.ListTree(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := local.GetBlob(ctx, doc.SHA); string(got) != "初稿" || err != nil {
		t.Fatalf("blob=%q %v", got, err)
	}
	index := filepath.Join(dir, "wiki", "_INDEX.MD")
	if err := os.WriteFile(index, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := local.WriteFile(ctx, "wiki/_INDEX.MD", "改变", "whatever", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("index write: %v", err)
	}
	if err := local.DeleteFile(ctx, "wiki/_INDEX.MD", "whatever", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("index delete: %v", err)
	}
	body, err := os.ReadFile(index)
	if err != nil || string(body) != "preserve" {
		t.Fatal("protected index was changed")
	}
	if err := local.DeleteFile(ctx, doc.Path, "stale", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	if err := local.DeleteFile(ctx, doc.Path, doc.SHA, ""); err != nil {
		t.Fatal(err)
	}
}
