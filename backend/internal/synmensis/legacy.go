package synmensis

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"mystdio-deck/internal/db"
)

// ImportLegacyLocal preserves the original Dashboard files when upgrading a
// local deployment. Existing knowledge-base files win on a path collision.
func ImportLegacyLocal(ctx context.Context, store RepoStore, database *db.Store, dataDir string) error {
	if store.Mode() != "local" || strings.TrimSpace(os.Getenv("SYNMENSIS_LOCAL_DIR")) != "" {
		return nil
	}
	const marker = "synmensis_imported_legacy_local"
	if _, err := database.Setting(ctx, marker); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	copyFile := func(source, name string) error {
		info, err := os.Lstat(source)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > MaxContentBytes {
			return nil
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		_, err = store.WriteFile(ctx, name, string(data), "", "")
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrContent) {
			return nil
		}
		return err
	}
	if err := copyFile(filepath.Join(dataDir, "todo.md"), "TODO.md"); err != nil {
		return err
	}
	root := filepath.Join(dataDir, "afflatus")
	err := filepath.WalkDir(root, func(file string, info fs.DirEntry, err error) error {
		if file == root && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if file == root {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		name := "afflatus/" + filepath.ToSlash(rel)
		if _, err := NormalizePath(name); err != nil {
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if info.Type().IsRegular() && markdown(name) && !IsIndexFile(name) {
			return copyFile(file, name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return database.SaveSetting(ctx, marker, "1")
}
