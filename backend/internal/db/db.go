package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type AppItem struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	GroupName    string `json:"groupName"`
	IconType     string `json:"iconType"`  // url | local | library | letter | emoji
	IconValue    string `json:"iconValue"` // image path/url, letter text, or emoji
	IconColor    string `json:"iconColor"` // hex/gradient seed for letter/emoji
	Description  string `json:"description"`
	Pinned       bool   `json:"pinned"`
	Monitor      bool   `json:"monitor"`
	SortOrder    int    `json:"sortOrder"`
	OpenCount    int    `json:"openCount"`
	LastOpenedAt int64  `json:"lastOpenedAt"` // unix ms
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

type AppPatch struct {
	Title       *string `json:"title"`
	URL         *string `json:"url"`
	GroupName   *string `json:"groupName"`
	IconType    *string `json:"iconType"`
	IconValue   *string `json:"iconValue"`
	IconColor   *string `json:"iconColor"`
	Description *string `json:"description"`
	Pinned      *bool   `json:"pinned"`
	Monitor     *bool   `json:"monitor"`
	SortOrder   *int    `json:"sortOrder"`
}

func (a *AppItem) EditableFields() AppPatch {
	return AppPatch{
		Title: &a.Title, URL: &a.URL, GroupName: &a.GroupName, IconType: &a.IconType,
		IconValue: &a.IconValue, IconColor: &a.IconColor, Description: &a.Description,
		Pinned: &a.Pinned, Monitor: &a.Monitor, SortOrder: &a.SortOrder,
	}
}

type Store struct {
	DB *sql.DB
}

func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	sqlDB.SetMaxOpenConns(1)

	store := &Store{DB: sqlDB}
	if err := store.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := store.seedIfEmpty(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS apps (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	url TEXT NOT NULL,
	group_name TEXT NOT NULL DEFAULT '常用',
	icon_type TEXT NOT NULL DEFAULT 'letter',
	icon_value TEXT NOT NULL DEFAULT '',
	icon_color TEXT NOT NULL DEFAULT '#6366f1',
	description TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	monitor INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	open_count INTEGER NOT NULL DEFAULT 0,
	last_opened_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS device_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	key_prefix TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS device_pairings (
	token_hash TEXT PRIMARY KEY,
	device_id TEXT NOT NULL REFERENCES device_keys(id),
	expires_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS synmensis_docs (
	path TEXT PRIMARY KEY,
	dir TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	sha TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	body TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT '',
	indexed_at INTEGER NOT NULL DEFAULT 0
);
CREATE VIRTUAL TABLE IF NOT EXISTS synmensis_fts USING fts5(
	path UNINDEXED, title, tags, body, tokenize='trigram'
);
`
	_, err := s.DB.Exec(schema + oauthSchema)
	return err
}

func (s *Store) seedIfEmpty() error {
	var count int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM apps`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	now := time.Now().UnixMilli()
	defaults := []AppItem{
		{Title: "GitHub", URL: "https://github.com", GroupName: "开发工具", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/github-light.png", IconColor: "#334155", Description: "代码托管与开源社区", Pinned: true, Monitor: true, SortOrder: 1, OpenCount: 5, LastOpenedAt: now - 1000},
		{Title: "哔哩哔哩", URL: "https://www.bilibili.com", GroupName: "常用网站", IconType: "letter", IconValue: "B", IconColor: "#ec4899", Description: "视频与学习社区", Pinned: true, Monitor: false, SortOrder: 2, OpenCount: 4, LastOpenedAt: now - 2000},
		{Title: "ChatGPT", URL: "https://chatgpt.com", GroupName: "AI 工具", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/chatgpt.png", IconColor: "#10b981", Description: "AI 对话助手", Pinned: true, Monitor: false, SortOrder: 3, OpenCount: 3, LastOpenedAt: now - 3000},
		{Title: "Docker Hub", URL: "https://hub.docker.com", GroupName: "服务器", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/docker.png", IconColor: "#0ea5e9", Description: "容器镜像仓库", Pinned: false, Monitor: true, SortOrder: 4, OpenCount: 2, LastOpenedAt: now - 4000},
		{Title: "Cloudflare", URL: "https://dash.cloudflare.com", GroupName: "服务器", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/cloudflare.png", IconColor: "#f97316", Description: "DNS 与边缘网络", Pinned: false, Monitor: true, SortOrder: 5, OpenCount: 1, LastOpenedAt: now - 5000},
		{Title: "有道翻译", URL: "https://fanyi.youdao.com", GroupName: "常用网站", IconType: "letter", IconValue: "译", IconColor: "#ef4444", Description: "网易有道在线翻译", Pinned: false, Monitor: false, SortOrder: 6, OpenCount: 1, LastOpenedAt: now - 6000},
		{Title: "YouTube", URL: "https://www.youtube.com", GroupName: "常用网站", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/youtube.png", IconColor: "#dc2626", Description: "视频平台", Pinned: false, Monitor: false, SortOrder: 7, OpenCount: 0, LastOpenedAt: 0},
		{Title: "Portainer", URL: "http://localhost:9000", GroupName: "服务器", IconType: "library", IconValue: "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/portainer.png", IconColor: "#38bdf8", Description: "容器可视化管理", Pinned: false, Monitor: false, SortOrder: 8, OpenCount: 0, LastOpenedAt: 0},
	}

	for _, item := range defaults {
		if _, err := s.CreateApp(item); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListApps() ([]AppItem, error) {
	rows, err := s.DB.Query(`
		SELECT id, title, url, group_name, icon_type, icon_value, icon_color, description,
		       pinned, monitor, sort_order, open_count, last_opened_at, created_at, updated_at
		FROM apps
		ORDER BY sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	apps := make([]AppItem, 0)
	for rows.Next() {
		var a AppItem
		var pinned, monitor int
		if err := rows.Scan(
			&a.ID, &a.Title, &a.URL, &a.GroupName, &a.IconType, &a.IconValue, &a.IconColor, &a.Description,
			&pinned, &monitor, &a.SortOrder, &a.OpenCount, &a.LastOpenedAt, &a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, err
		}
		a.Pinned = pinned == 1
		a.Monitor = monitor == 1
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

func (s *Store) GetApp(id int64) (*AppItem, error) {
	return getApp(s.DB, id)
}

type appQueryer interface {
	QueryRow(string, ...any) *sql.Row
}

func getApp(queryer appQueryer, id int64) (*AppItem, error) {
	var a AppItem
	var pinned, monitor int
	err := queryer.QueryRow(`
		SELECT id, title, url, group_name, icon_type, icon_value, icon_color, description,
		       pinned, monitor, sort_order, open_count, last_opened_at, created_at, updated_at
		FROM apps WHERE id = ?
	`, id).Scan(
		&a.ID, &a.Title, &a.URL, &a.GroupName, &a.IconType, &a.IconValue, &a.IconColor, &a.Description,
		&pinned, &monitor, &a.SortOrder, &a.OpenCount, &a.LastOpenedAt, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	a.Pinned = pinned == 1
	a.Monitor = monitor == 1
	return &a, nil
}

func (s *Store) CreateApp(item AppItem) (*AppItem, error) {
	now := time.Now().UnixMilli()
	if item.GroupName == "" {
		item.GroupName = "常用网站"
	}
	if item.IconType == "" {
		item.IconType = "letter"
	}
	if item.IconColor == "" {
		item.IconColor = "#6366f1"
	}
	if item.CreatedAt == 0 {
		item.CreatedAt = now
	}
	item.UpdatedAt = now

	res, err := s.DB.Exec(`
		INSERT INTO apps (title, url, group_name, icon_type, icon_value, icon_color, description,
		                  pinned, monitor, sort_order, open_count, last_opened_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		item.Title, item.URL, item.GroupName, item.IconType, item.IconValue, item.IconColor, item.Description,
		boolToInt(item.Pinned), boolToInt(item.Monitor), item.SortOrder, item.OpenCount, item.LastOpenedAt, item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	item.ID = id
	return &item, nil
}

func (s *Store) UpdateApp(id int64, item AppItem) (*AppItem, error) {
	return s.PatchApp(id, item.EditableFields())
}

func (s *Store) PatchApp(id int64, patch AppPatch) (*AppItem, error) {
	if patch.GroupName != nil && *patch.GroupName == "" {
		defaultGroup := "常用网站"
		patch.GroupName = &defaultGroup
	}
	return s.updateAndGet(id, `
		UPDATE apps
		SET title = COALESCE(?, title), url = COALESCE(?, url), group_name = COALESCE(?, group_name),
		    icon_type = COALESCE(?, icon_type), icon_value = COALESCE(?, icon_value),
		    icon_color = COALESCE(?, icon_color), description = COALESCE(?, description),
		    pinned = COALESCE(?, pinned), monitor = COALESCE(?, monitor),
		    sort_order = COALESCE(?, sort_order), updated_at = ?
		WHERE id = ?
	`,
		patch.Title, patch.URL, patch.GroupName, patch.IconType, patch.IconValue, patch.IconColor,
		patch.Description, patch.Pinned, patch.Monitor, patch.SortOrder, time.Now().UnixMilli(), id,
	)
}

func (s *Store) DeleteApp(id int64) error {
	return checkMutation(s.DB.Exec(`DELETE FROM apps WHERE id = ?`, id))
}

func (s *Store) RecordOpen(id int64) (*AppItem, error) {
	now := time.Now().UnixMilli()
	return s.updateAndGet(id, `
		UPDATE apps
		SET open_count = open_count + 1, last_opened_at = ?, updated_at = ?
		WHERE id = ?
	`, now, now, id)
}

func (s *Store) TogglePin(id int64, pinned bool) (*AppItem, error) {
	now := time.Now().UnixMilli()
	return s.updateAndGet(id, `UPDATE apps SET pinned = ?, updated_at = ? WHERE id = ?`, boolToInt(pinned), now, id)
}

func (s *Store) ClearRecent(id int64) (*AppItem, error) {
	now := time.Now().UnixMilli()
	return s.updateAndGet(id, `UPDATE apps SET last_opened_at = 0, updated_at = ? WHERE id = ?`, now, id)
}

func (s *Store) updateAndGet(id int64, query string, args ...any) (*AppItem, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := checkMutation(tx.Exec(query, args...)); err != nil {
		return nil, err
	}
	app, err := getApp(tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return app, nil
}

func checkMutation(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
