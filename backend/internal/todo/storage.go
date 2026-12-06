package todo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Document struct {
	Content   string `json:"content"`
	SHA       string `json:"sha"`
	Mode      string `json:"mode"`
	Repo      string `json:"repo,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Path      string `json:"path"`
	UpdatedAt int64  `json:"updatedAt"`
}

var (
	ErrNotModified      = errors.New("TODO.md is unchanged")
	ErrConflict         = errors.New("TODO.md has a newer revision")
	ErrDocumentNotFound = errors.New("TODO.md does not exist")
	ErrInvalidContent   = errors.New("invalid TODO.md content")
	ErrInvalidOperation = errors.New("invalid TODO.md operation")
	ErrTargetNotFound   = errors.New("TODO.md task line was not found")
)

const initialMarkdown = `# 待办

用任务列表记下待办，完成后勾选并移到「已完成」。

## 近期

- [ ] <!-- 近期事项 -->

## 以后

- [ ] <!-- 以后事项 -->

## 已完成
`

type storage interface {
	Read(ctx context.Context, ifNoneMatch string) (*Document, error)
	Write(ctx context.Context, content, expectedSHA, message string) (*Document, error)
}

type localStorage struct {
	path string
}

// Serialize the SHA check and rename even when this process has multiple services
// using the same data directory.
var localFileMu sync.Mutex

func (s localStorage) Read(ctx context.Context, ifNoneMatch string) (*Document, error) {
	localFileMu.Lock()
	defer localFileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, err := s.read()
	if errors.Is(err, os.ErrNotExist) {
		doc, err = s.replace(initialMarkdown)
	}
	if err != nil {
		return nil, err
	}
	if matchesValidator(ifNoneMatch, doc.SHA) {
		return doc, ErrNotModified
	}
	return doc, nil
}

func (s localStorage) Write(ctx context.Context, content, expectedSHA, _ string) (*Document, error) {
	localFileMu.Lock()
	defer localFileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := s.read()
	switch {
	case errors.Is(err, os.ErrNotExist):
		if expectedSHA != "" {
			return nil, ErrConflict
		}
	case err != nil:
		return nil, err
	case current.SHA != expectedSHA:
		return nil, ErrConflict
	}
	return s.replace(NormalizeMarkdown(content))
}

func (s localStorage) read() (*Document, error) {
	file, err := os.Open(s.path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("local TODO.md is not UTF-8")
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return localDocument(NormalizeMarkdown(string(data)), info.ModTime()), nil
}

func (s localStorage) replace(content string) (*Document, error) {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(dir, ".todo-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := io.WriteString(file, content); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(file.Name(), s.path); err != nil {
		return nil, err
	}
	return localDocument(content, info.ModTime()), nil
}

func localDocument(content string, updatedAt time.Time) *Document {
	return &Document{
		Content: content, SHA: fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
		Mode: "local", Path: "todo.md", UpdatedAt: updatedAt.UnixMilli(),
	}
}

func matchesValidator(header, sha string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if part == "*" || part == sha || part == `"`+sha+`"` {
			return true
		}
	}
	return false
}
