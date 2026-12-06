package synmensis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type LocalStore struct {
	root     string
	snapshot map[string][]string
}

// A single process may construct more than one store for a local directory.
var localMu sync.Mutex

func NewLocalStore(root string) *LocalStore      { return &LocalStore{root: root} }
func (s *LocalStore) Mode() string               { return "local" }
func (s *LocalStore) RepoInfo() (string, string) { return "", "" }

func sum(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (s *LocalStore) resolve(name string) (string, error) {
	if _, err := NormalizePath(name); err != nil {
		return "", err
	}
	if info, err := os.Lstat(s.root); err == nil && !info.IsDir() {
		return "", ErrForbidden
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	file := s.root
	for _, segment := range strings.Split(name, "/") {
		file = filepath.Join(file, segment)
		info, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {

			return "", ErrForbidden
		}
	}
	return file, nil
}

func (s *LocalStore) ListTree(ctx context.Context) (string, []TreeEntry, error) {
	localMu.Lock()
	defer localMu.Unlock()
	return s.snapshotTree(ctx)
}

func (s *LocalStore) snapshotTree(ctx context.Context) (string, []TreeEntry, error) {
	sha, entries, err := s.list(ctx)
	if err == nil {
		s.snapshot = make(map[string][]string)
		for _, entry := range entries {
			if entry.Regular() && entry.Size <= MaxContentBytes {
				s.snapshot[entry.SHA] = append(s.snapshot[entry.SHA], entry.Path)
			}
		}
	}
	return sha, entries, err
}
func (s *LocalStore) list(ctx context.Context) (string, []TreeEntry, error) {
	entries := []TreeEntry{}
	hash := sha256.New()
	err := filepath.WalkDir(s.root, func(file string, entry fs.DirEntry, err error) error {
		if file == s.root && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if file == s.root {
			if !entry.IsDir() {
				return ErrPath
			}
			return nil
		}
		relative, err := filepath.Rel(s.root, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if _, err := NormalizePath(name); err != nil {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		item := TreeEntry{Path: name, Type: "tree"}
		if !entry.IsDir() {
			if !entry.Type().IsRegular() {
				return nil
			}
			input, err := os.Open(file)
			if err != nil {
				return err
			}
			h := sha256.New()
			size, err := io.Copy(h, input)
			input.Close()
			if err != nil {
				return err
			}
			item.Type, item.SHA, item.Size = "blob", hex.EncodeToString(h.Sum(nil)), int(size)
		}
		entries = append(entries, item)
		io.WriteString(hash, name+"\x00"+item.Type+"\x00"+item.SHA+"\x00")
		return nil
	})
	return hex.EncodeToString(hash.Sum(nil)), entries, err
}

func (s *LocalStore) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	localMu.Lock()
	defer localMu.Unlock()
	// ListTree supplies a snapshot of the path-to-SHA mapping. Keep blobs
	// content-addressed even if an external editor replaces a file meanwhile.
	if _, seen := s.snapshot[sha]; !seen {
		if _, _, err := s.snapshotTree(ctx); err != nil {
			return nil, err
		}
	}
	entries := s.snapshot
	for _, name := range entries[sha] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		doc, err := s.read(name)
		if err == nil && doc.SHA == sha {
			return []byte(doc.Content), nil
		}
		if errors.Is(err, ErrContent) {
			return nil, err
		}
	}
	return nil, ErrNotFound
}

func (s *LocalStore) read(name string) (*FileDocument, error) {
	file, err := s.resolve(name)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotFound
	}
	if info.Size() > MaxContentBytes {
		return nil, ErrContent
	}
	input, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, MaxContentBytes+1))
	if err != nil {
		return nil, err
	}
	if err := validateText(string(data)); err != nil {
		return nil, err
	}
	return &FileDocument{Path: name, Content: string(data), SHA: sum(data), Mode: s.Mode(), UpdatedAt: info.ModTime().UnixMilli()}, nil
}

func (s *LocalStore) ReadFile(ctx context.Context, name, ifNoneMatch string) (*FileDocument, error) {
	localMu.Lock()
	defer localMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, err := s.read(name)
	if err == nil && matchesETag(ifNoneMatch, doc.SHA) {
		return doc, ErrNotModified
	}
	return doc, err
}

func (s *LocalStore) WriteFile(ctx context.Context, name, content, expectedSHA, _ string) (*FileDocument, error) {
	if err := validateWrite(name, content); err != nil {
		return nil, err
	}
	localMu.Lock()
	defer localMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := s.read(name)
	switch {
	case err == nil && (expectedSHA == "" || expectedSHA != current.SHA):
		return current, ErrConflict
	case errors.Is(err, ErrNotFound) && expectedSHA != "":
		return nil, ErrConflict
	case err != nil && !errors.Is(err, ErrNotFound):
		return nil, err
	}
	file, err := s.resolve(name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".deck-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(content)
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return nil, err
	}
	return s.read(name)
}

func (s *LocalStore) DeleteFile(ctx context.Context, name, expectedSHA, _ string) error {
	if err := validateWrite(name, ""); err != nil {
		return err
	}
	localMu.Lock()
	defer localMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := s.read(name)
	if errors.Is(err, ErrNotFound) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if expectedSHA == "" || expectedSHA != current.SHA {
		return ErrConflict
	}
	file, err := s.resolve(name)
	if err != nil {
		return err
	}
	return os.Remove(file)
}
