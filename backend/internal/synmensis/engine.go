package synmensis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mystdio-deck/internal/db"
)

const policyKey = "synmensis_policy_json"

type Engine struct {
	RepoStore
	db *db.Store
	mu sync.Mutex // Orders repository mutations and their index updates with Sync.
}

func NewEngine(store RepoStore, database *db.Store) (*Engine, error) {
	engine := &Engine{RepoStore: store, db: database}
	if err := engine.prepareIndex(context.Background()); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(DefaultPolicy())
	if err != nil {
		return nil, err
	}
	if _, err := database.InitSetting(context.Background(), policyKey, string(raw)); err != nil {
		return nil, err
	}
	return engine, nil
}

func (e *Engine) prepareIndex(ctx context.Context) error {
	const setting = "synmensis_index_source"
	repo, branch := e.RepoInfo()
	source := e.Mode() + "|" + repo + "|" + branch
	switch store := e.RepoStore.(type) {
	case *ForgejoStore:
		source += "|" + store.endpoint.String()
	case *LocalStore:
		root, err := filepath.Abs(store.root)
		if err != nil {
			return err
		}
		source += "|" + root
	}
	source = sum([]byte(source))
	tx, err := e.db.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var saved string
	err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", setting).Scan(&saved)
	switch {
	case err == nil && saved == source:
		return nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	}
	// Never expose cached content from a previously configured repository.
	for _, table := range []string{"synmensis_fts", "synmensis_docs"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN (?,?,?,?)", treeSetting, syncSetting, checkSetting, dirtySetting); err != nil {
		return err
	}
	if err := saveTxSetting(ctx, tx, setting, source); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) Policy(ctx context.Context) (Policy, error) {
	policy := DefaultPolicy()
	raw, err := e.db.Setting(ctx, policyKey)
	if err != nil {
		return Policy{}, err
	}
	if err := json.Unmarshal([]byte(raw), &policy); err != nil {
		return Policy{}, err
	}
	return policy, policy.Validate()
}

func (e *Engine) SavePolicy(ctx context.Context, policy Policy) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	return e.db.SaveSetting(ctx, policyKey, string(raw))
}

type Document struct {
	*FileDocument
	Meta     Metadata `json:"meta"`
	Readonly bool     `json:"readonly"`
}

func WebDocument(doc *FileDocument, policy Policy) *Document {
	if doc == nil {
		return nil
	}
	return &Document{FileDocument: doc, Meta: ParseMetadata(doc.Path, doc.Content), Readonly: !policy.CanWebWrite(doc.Path)}
}

type TreeItem struct {
	TreeEntry
	*Metadata
}

func (e *Engine) Tree(ctx context.Context, dir string, allowed func(string) bool) ([]TreeItem, error) {
	if dir != "" {
		if _, err := NormalizePath(dir); err != nil {
			return nil, err
		}
	}
	_, entries, err := e.RepoStore.ListTree(ctx)
	if err != nil {
		return nil, err
	}
	cached, err := e.indexedMetadata(ctx)
	if err != nil {
		return nil, err
	}
	items := []TreeItem{}
	for _, entry := range entries {
		if _, err := NormalizePath(entry.Path); err != nil || (entry.Type != "tree" && !entry.Regular()) {
			continue
		}
		if dir != "" && !strings.HasPrefix(entry.Path, dir+"/") {
			continue
		}
		if !allowed(entry.Path) {
			continue
		}
		item := TreeItem{TreeEntry: entry}
		if meta, ok := cached[entry.Path]; ok && meta.sha == entry.SHA {
			item.Metadata = &meta.Metadata
		}
		items = append(items, item)
	}
	return items, nil
}

func (e *Engine) WriteFile(ctx context.Context, name, content, expectedSHA, message string) (*FileDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.write(ctx, name, content, expectedSHA, message)
}

func (e *Engine) write(ctx context.Context, name, content, expectedSHA, message string) (*FileDocument, error) {
	doc, err := e.RepoStore.WriteFile(ctx, name, content, expectedSHA, message)
	if errors.Is(err, ErrConflict) || expectedSHA != "" && errors.Is(err, ErrNotFound) {
		latest, _ := e.RepoStore.ReadFile(ctx, name, "")
		return latest, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if err := e.upsertAfterWrite(doc); err != nil {
		log.Print("Synmensis index write-through failed; background sync will retry")
	}
	return doc, nil
}

func (e *Engine) DeleteFile(ctx context.Context, name, expectedSHA, message string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	err := e.RepoStore.DeleteFile(ctx, name, expectedSHA, message)
	if errors.Is(err, ErrNotFound) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if err := e.updateLocal(name, nil); err != nil {
		log.Print("Synmensis index delete failed; background sync will retry")
	}
	return nil
}

func (e *Engine) RunSync(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if _, err := e.Sync(ctx, false); err != nil && ctx.Err() == nil {
			log.Print("Synmensis index sync failed; check the repository connection")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func saveTxSetting(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
