package todo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

var afflatusFileMu sync.Mutex

func (s *AfflatusService) listLocal(ctx context.Context, items *[]string) error {
	return filepath.WalkDir(s.dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if name == s.dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == s.dir {
			if !entry.IsDir() {
				return errors.New("AFFLATUS_DIR is not a directory")
			}
			return nil
		}
		if !validAfflatusSegment(entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && isAfflatusNote(entry.Name()) {
			rel, err := filepath.Rel(s.dir, name)
			if err != nil {
				return err
			}
			*items = append(*items, filepath.ToSlash(rel))
		}
		return nil
	})
}

func (s *AfflatusService) localPath(name string) (string, error) {
	dir := s.dir
	parts := strings.Split(name, "/")
	for _, part := range parts {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrDocumentNotFound
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", ErrDocumentNotFound
		}
		dir = filepath.Join(dir, part)
	}
	return dir, nil
}

func (s *AfflatusService) readLocal(name string) (*Document, error) {
	filename, err := s.localPath(name)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrDocumentNotFound
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("local afflatus file is not UTF-8")
	}
	doc := localDocument(string(data), info.ModTime())
	doc.Path = name
	return doc, nil
}

func (s *AfflatusService) writeLocal(ctx context.Context, name, content, expectedSHA string) (*Document, error) {
	afflatusFileMu.Lock()
	defer afflatusFileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if expectedSHA == "" {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			return nil, err
		}
	} else {
		current, err := s.readLocal(name)
		if err := checkAfflatusRevision(current, err, expectedSHA); err != nil {
			return nil, err
		}
	}
	filename, err := s.localPath(name)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(filename), ".afflatus-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if expectedSHA != "" {
		info, err := os.Lstat(filename)
		if err != nil {
			return nil, err
		}
		if err := file.Chmod(info.Mode().Perm()); err != nil {
			return nil, err
		}
	}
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
	if expectedSHA == "" {
		if err := os.Link(file.Name(), filename); errors.Is(err, fs.ErrExist) {
			return nil, ErrConflict
		} else if err != nil {
			return nil, err
		}
	} else if err := os.Rename(file.Name(), filename); err != nil {
		return nil, err
	}
	doc := localDocument(content, info.ModTime())
	doc.Path = name
	return doc, nil
}

func (s *AfflatusService) deleteLocal(ctx context.Context, name, expectedSHA string) error {
	afflatusFileMu.Lock()
	defer afflatusFileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	doc, err := s.readLocal(name)
	if err := checkAfflatusRevision(doc, err, expectedSHA); err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.dir, filepath.FromSlash(name)))
}
