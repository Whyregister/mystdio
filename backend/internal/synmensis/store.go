package synmensis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var (
	ErrNotModified = errors.New("文件未变化")
	ErrNotFound    = errors.New("文件不存在")
	ErrConflict    = errors.New("文件版本已变化")
	ErrContent     = errors.New("内容须为 UTF-8 文本，大小上限为 2 MiB")
)

const MaxContentBytes = 2 << 20

type TreeEntry struct {
	Path    string `json:"path"`
	SHA     string `json:"sha"`
	Type    string `json:"type"`
	GitMode string `json:"mode,omitempty"`
	Size    int    `json:"size"`
}

func (e TreeEntry) Regular() bool {
	return e.Type == "blob" && (e.GitMode == "" || e.GitMode == "100644" || e.GitMode == "100755")
}

type FileDocument struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	SHA       string `json:"sha"`
	Mode      string `json:"mode"`
	Repo      string `json:"repo,omitempty"`
	Branch    string `json:"branch,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type RepoStore interface {
	Mode() string
	RepoInfo() (repo, branch string)
	ListTree(context.Context) (string, []TreeEntry, error)
	GetBlob(context.Context, string) ([]byte, error)
	ReadFile(ctx context.Context, repoPath, ifNoneMatch string) (*FileDocument, error)
	WriteFile(ctx context.Context, repoPath, content, expectedSHA, message string) (*FileDocument, error)
	DeleteFile(ctx context.Context, repoPath, expectedSHA, message string) error
}

func ConfiguredStore(dataDir string) (RepoStore, error) {
	remote, err := ConfiguredForgejo()
	if err != nil {
		return nil, err
	}
	if remote != nil {
		return remote, nil
	}
	return NewLocalStore(env("SYNMENSIS_LOCAL_DIR", filepath.Join(dataDir, "synmensis"))), nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func matchesETag(header, sha string) bool {
	for _, item := range strings.Split(header, ",") {
		item = strings.TrimSpace(item)
		if item == "*" || strings.Trim(strings.TrimPrefix(item, "W/"), "\"") == sha {
			return true
		}
	}
	return false
}

func validateWrite(name, content string) error {
	if _, err := NormalizePath(name); err != nil {
		return err
	}
	if IsIndexFile(name) {
		return ErrForbidden
	}
	return validateText(content)
}

func validateText(content string) error {
	if len(content) > MaxContentBytes || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return ErrContent
	}
	return nil
}
