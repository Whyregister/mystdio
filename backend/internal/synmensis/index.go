package synmensis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	treeSetting  = "synmensis_last_tree_sha"
	syncSetting  = "synmensis_last_sync_at"
	checkSetting = "synmensis_last_checked_at"
	dirtySetting = "synmensis_index_dirty"
)

type IndexStatus struct {
	Count       int    `json:"count"`
	LastTreeSHA string `json:"lastTreeSha"`
	LastSynced  int64  `json:"lastSyncAt"`
	LastChecked int64  `json:"lastCheckedAt"`
	Dirty       bool   `json:"-"`
}

type SyncResult struct {
	IndexStatus
	Updated int  `json:"updated"`
	Deleted int  `json:"deleted"`
	Skipped bool `json:"skipped"`
}

type indexedDoc struct {
	Metadata
	name, sha, body string
}

func indexable(name string) bool {
	if _, err := NormalizePath(name); err != nil {
		return false
	}
	return markdown(name) && !IsIndexFile(name) && !strings.HasPrefix(strings.ToLower(name), "_system/spool/")
}

func (e *Engine) IndexStatus(ctx context.Context) (IndexStatus, error) {
	var status IndexStatus
	err := e.db.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM synmensis_docs),
		COALESCE((SELECT value FROM settings WHERE key=?),''),
		COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key=?),0),
		COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key=?),0),
		COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key=?),0)`,
		treeSetting, syncSetting, checkSetting, dirtySetting).
		Scan(&status.Count, &status.LastTreeSHA, &status.LastSynced, &status.LastChecked, &status.Dirty)
	return status, err
}

func (e *Engine) indexRevisions(ctx context.Context) (map[string]string, error) {
	rows, err := e.db.DB.QueryContext(ctx, "SELECT path, sha FROM synmensis_docs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revisions := map[string]string{}
	for rows.Next() {
		var name, sha string
		if err := rows.Scan(&name, &sha); err != nil {
			return nil, err
		}
		revisions[name] = sha
	}
	return revisions, rows.Err()
}

func (e *Engine) indexedMetadata(ctx context.Context) (map[string]indexedDoc, error) {
	rows, err := e.db.DB.QueryContext(ctx, "SELECT path,sha,title,tags,status,updated_at FROM synmensis_docs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	metadata := map[string]indexedDoc{}
	for rows.Next() {
		var doc indexedDoc
		var tags string
		if err := rows.Scan(&doc.name, &doc.sha, &doc.Title, &tags, &doc.Status, &doc.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(tags), &doc.Tags); err != nil {
			return nil, err
		}
		metadata[doc.name] = doc
	}
	return metadata, rows.Err()
}

func (e *Engine) Sync(ctx context.Context, force bool) (SyncResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var result SyncResult
	sha, entries, err := e.RepoStore.ListTree(ctx)
	if err != nil {
		return result, err
	}
	status, err := e.IndexStatus(ctx)
	if err != nil {
		return result, err
	}
	now := time.Now().Unix()
	if !force && !status.Dirty && sha != "" && sha == status.LastTreeSHA && status.Count > 0 {
		err := e.db.SaveSetting(ctx, checkSetting, strconv.FormatInt(now, 10))
		status.LastChecked = now
		return SyncResult{IndexStatus: status, Skipped: true}, err
	}
	revisions, err := e.indexRevisions(ctx)
	if err != nil {
		return result, err
	}
	var pending []TreeEntry
	for _, entry := range entries {
		if !entry.Regular() || entry.Size > MaxContentBytes || entry.SHA == "" || !indexable(entry.Path) {
			continue
		}
		if old, exists := revisions[entry.Path]; force || !exists || old != entry.SHA {
			pending = append(pending, entry)
		}
		delete(revisions, entry.Path)
	}
	fetched, err := e.fetchChanged(ctx, pending)
	if err != nil {
		return result, err
	}
	tx, err := e.db.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	for name := range revisions {
		if err := removeIndexed(ctx, tx, name); err != nil {
			return result, err
		}
		result.Deleted++
	}
	for i, doc := range fetched {
		if doc == nil {
			// A blob can change from text to binary, so remove its previous row.
			if err := removeIndexed(ctx, tx, pending[i].Path); err != nil {
				return result, err
			}
			continue
		}
		if err := upsertIndexed(ctx, tx, doc, now); err != nil {
			return result, err
		}
		result.Updated++
	}
	for key, value := range map[string]string{
		treeSetting: sha, syncSetting: strconv.FormatInt(now, 10), checkSetting: strconv.FormatInt(now, 10), dirtySetting: "0",
	} {
		if err := saveTxSetting(ctx, tx, key, value); err != nil {
			return result, err
		}
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	result.IndexStatus, err = e.IndexStatus(ctx)
	return result, err
}

func (e *Engine) fetchChanged(ctx context.Context, entries []TreeEntry) ([]*indexedDoc, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	docs := make([]*indexedDoc, len(entries))
	jobs := make(chan int, len(entries))
	for i := range entries {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	var once sync.Once
	var firstErr error
	for i := 0; i < min(4, len(entries)); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				entry := entries[i]
				data, err := e.RepoStore.GetBlob(ctx, entry.SHA)
				if errors.Is(err, ErrContent) {
					continue
				}
				if err != nil {
					once.Do(func() { firstErr = err; cancel() })
					return
				}
				if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
					continue
				}
				content := string(data)
				docs[i] = &indexedDoc{Metadata: ParseMetadata(entry.Path, content), name: entry.Path, sha: entry.SHA, body: content}
			}
		}()
	}
	workers.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return docs, ctx.Err()
}

func removeIndexed(ctx context.Context, tx *sql.Tx, name string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM synmensis_fts WHERE path=?", name); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM synmensis_docs WHERE path=?", name)
	return err
}

func upsertIndexed(ctx context.Context, tx *sql.Tx, doc *indexedDoc, now int64) error {
	tags, err := json.Marshal(doc.Tags)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO synmensis_docs(path,dir,title,tags,status,sha,size,body,updated_at,indexed_at)
		VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET dir=excluded.dir,title=excluded.title,
		tags=excluded.tags,status=excluded.status,sha=excluded.sha,size=excluded.size,body=excluded.body,
		updated_at=excluded.updated_at,indexed_at=excluded.indexed_at`,
		doc.name, topDir(doc.name), doc.Title, string(tags), doc.Status, doc.sha, len(doc.body), doc.body, doc.UpdatedAt, now)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM synmensis_fts WHERE path=?", doc.name); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO synmensis_fts(path,title,tags,body) VALUES(?,?,?,?)", doc.name, doc.Title, strings.Join(doc.Tags, " "), doc.body)
	return err
}

func (e *Engine) upsertAfterWrite(doc *FileDocument) error {
	if !indexable(doc.Path) {
		return nil
	}
	return e.updateLocal(doc.Path, &indexedDoc{Metadata: ParseMetadata(doc.Path, doc.Content), name: doc.Path, sha: doc.SHA, body: doc.Content})
}

func (e *Engine) updateLocal(name string, doc *indexedDoc) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := e.db.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if doc == nil {
		err = removeIndexed(ctx, tx, name)
	} else {
		err = upsertIndexed(ctx, tx, doc, time.Now().Unix())
	}
	if err != nil {
		return err
	}
	if err := saveTxSetting(ctx, tx, dirtySetting, "1"); err != nil {
		return err
	}
	return tx.Commit()
}

type SearchOpts struct {
	Query, Dir, Tag string
	IncludeArchived bool
	Limit           int
	FilterFn        func(string) bool
}

type SearchResult struct {
	Metadata
	Path    string `json:"path"`
	SHA     string `json:"sha"`
	Snippet string `json:"snippet"`
}

func likeTerm(value string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(value)
}

func (e *Engine) Search(ctx context.Context, options SearchOpts) ([]SearchResult, error) {
	if options.FilterFn == nil || len(options.Query) > 2048 {
		return nil, ErrInvalid
	}
	if options.Dir != "" {
		if _, err := NormalizePath(options.Dir); err != nil {
			return nil, err
		}
	}
	limit := options.Limit
	if limit <= 0 {
		limit = 20
	}
	terms := strings.Fields(options.Query)
	useFTS := len(terms) > 0
	for _, term := range terms {
		if utf8.RuneCountInString(term) < 3 {
			useFTS = false
			break
		}
	}

	from := "synmensis_docs d"
	order := "d.updated_at DESC, d.path"
	var where []string
	var args []any
	if useFTS {
		from += " JOIN synmensis_fts ON synmensis_fts.path=d.path"
		var phrases []string
		for _, term := range terms {
			phrases = append(phrases, "\""+strings.ReplaceAll(term, "\"", "\"\"")+"\"")
		}
		where = append(where, "synmensis_fts MATCH ?")
		args = append(args, strings.Join(phrases, " AND "))
		order = "bm25(synmensis_fts), d.path"
	} else {
		for _, term := range terms {
			where = append(where, "(d.title LIKE ? ESCAPE '\\' OR d.body LIKE ? ESCAPE '\\' OR EXISTS (SELECT 1 FROM json_each(d.tags) WHERE value LIKE ? ESCAPE '\\'))")
			wildcard := "%" + likeTerm(term) + "%"
			args = append(args, wildcard, wildcard, wildcard)
		}
	}
	if options.Dir != "" {
		where = append(where, "substr(d.path,1,length(?))=?")
		args = append(args, options.Dir+"/", options.Dir+"/")
	}
	if options.Tag != "" {
		where = append(where, "EXISTS (SELECT 1 FROM json_each(d.tags) WHERE value=? COLLATE NOCASE)")
		args = append(args, options.Tag)
	}
	if !options.IncludeArchived {
		where = append(where, "d.status NOT IN ('outdated','archived')")
	}
	query := "SELECT d.path,d.sha,d.title,d.tags,d.status,d.updated_at,d.body FROM " + from
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := e.db.DB.QueryContext(ctx, query+" ORDER BY "+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []SearchResult{}
	for len(results) < limit && rows.Next() {
		var result SearchResult
		var tags, body string
		if err := rows.Scan(&result.Path, &result.SHA, &result.Title, &tags, &result.Status, &result.UpdatedAt, &body); err != nil {
			return nil, err
		}
		if !options.FilterFn(result.Path) {
			continue
		}
		if err := json.Unmarshal([]byte(tags), &result.Tags); err != nil {
			return nil, err
		}
		result.Snippet = snippet(body, terms)
		results = append(results, result)
	}
	return results, rows.Err()
}

func snippet(body string, terms []string) string {
	body = strings.Join(strings.Fields(body), " ")
	lower := strings.ToLower(body)
	position := -1
	for _, term := range terms {
		if at := strings.Index(lower, strings.ToLower(term)); at >= 0 && (position < 0 || at < position) {
			position = at
		}
	}
	start := 0
	if position > 0 {
		start = max(0, utf8.RuneCountInString(lower[:position])-65)
	}
	runes := []rune(body)
	start = min(start, len(runes))
	end := min(len(runes), start+200)
	fragment := string(runes[start:end])
	if start > 0 {
		fragment = "…" + fragment
	}
	if end < len(runes) {
		fragment += "…"
	}
	return fragment
}
