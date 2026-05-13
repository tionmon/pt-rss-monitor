package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"pt-rss-monitor/internal/config"
)

type Store struct {
	DB *sql.DB
}

func Open(cfg config.Config) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(cfg.DatabasePath), 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON;`); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{DB: db}, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) InitSchema(cfg config.Config) error {
	schema := `
	CREATE TABLE IF NOT EXISTS rss_sources (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		url TEXT NOT NULL UNIQUE,
		site_name TEXT DEFAULT '',
		enabled INTEGER DEFAULT 1,
		refresh_interval INTEGER DEFAULT 0,
		last_refresh TEXT,
		created_at TEXT DEFAULT (datetime('now')),
		updated_at TEXT DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS torrents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		guid TEXT UNIQUE,
		title TEXT NOT NULL,
		parsed_name TEXT DEFAULT '',
		year INTEGER,
		season TEXT,
		episode TEXT,
		category TEXT DEFAULT '',
		media_type TEXT DEFAULT 'movie',
		size INTEGER DEFAULT 0,
		download_url TEXT NOT NULL,
		detail_url TEXT DEFAULT '',
		source_id INTEGER,
		site_name TEXT DEFAULT '',
		pub_date TEXT,
		tmdb_id INTEGER,
		tmdb_type TEXT,
		poster_url TEXT,
		backdrop_url TEXT,
		rating REAL,
		overview TEXT,
		genres TEXT DEFAULT '',
		original_title TEXT DEFAULT '',
		status TEXT DEFAULT 'new',
		created_at TEXT DEFAULT (datetime('now')),
		updated_at TEXT DEFAULT (datetime('now')),
		FOREIGN KEY (source_id) REFERENCES rss_sources(id) ON DELETE SET NULL
	);

	CREATE TABLE IF NOT EXISTS download_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		enabled INTEGER DEFAULT 1,
		keyword TEXT DEFAULT '',
		category_filter TEXT DEFAULT '',
		min_rating REAL DEFAULT 0,
		resolution_filter TEXT DEFAULT '',
		site_filter TEXT DEFAULT '',
		media_type_filter TEXT DEFAULT '',
		source_id_filter TEXT DEFAULT '',
		size_min REAL DEFAULT 0,
		size_max REAL DEFAULT 0,
		save_path TEXT DEFAULT '',
		qb_category TEXT DEFAULT '',
		created_at TEXT DEFAULT (datetime('now')),
		updated_at TEXT DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS subscriptions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		tmdb_id INTEGER NOT NULL,
		tmdb_type TEXT NOT NULL DEFAULT 'tv',
		title TEXT NOT NULL,
		original_title TEXT DEFAULT '',
		poster_url TEXT DEFAULT '',
		backdrop_url TEXT DEFAULT '',
		rating REAL DEFAULT 0,
		overview TEXT DEFAULT '',
		year TEXT DEFAULT '',
		enabled INTEGER DEFAULT 1,
		resolution_filter TEXT DEFAULT '',
		codec_filter TEXT DEFAULT '',
		source_filter TEXT DEFAULT '',
		group_filter TEXT DEFAULT '',
		site_filter TEXT DEFAULT '',
		season_filter TEXT DEFAULT '',
		save_path TEXT DEFAULT '',
		qb_category TEXT DEFAULT '',
		qb_client_id INTEGER,
		downloaded_count INTEGER DEFAULT 0,
		downloaded_episodes TEXT DEFAULT '',
		created_at TEXT DEFAULT (datetime('now')),
		updated_at TEXT DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS qb_clients (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		url TEXT NOT NULL,
		username TEXT DEFAULT 'admin',
		password TEXT DEFAULT '',
		is_default INTEGER DEFAULT 0,
		size_min REAL DEFAULT 0,
		size_max REAL DEFAULT 0,
		created_at TEXT DEFAULT (datetime('now')),
		updated_at TEXT DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS identify_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		pattern TEXT NOT NULL,
		replacement TEXT NOT NULL,
		enabled INTEGER DEFAULT 1,
		created_at TEXT DEFAULT (datetime('now'))
	);

	CREATE INDEX IF NOT EXISTS idx_torrents_guid ON torrents(guid);
	CREATE INDEX IF NOT EXISTS idx_torrents_status ON torrents(status);
	CREATE INDEX IF NOT EXISTS idx_torrents_tmdb_id ON torrents(tmdb_id);
	CREATE INDEX IF NOT EXISTS idx_torrents_source_id ON torrents(source_id);
	CREATE INDEX IF NOT EXISTS idx_subscriptions_tmdb ON subscriptions(tmdb_id, tmdb_type);
	`

	if _, err := s.DB.Exec(schema); err != nil {
		return err
	}

	defaults := map[string]string{
		"tmdb_api_key":            "",
		"rss_refresh_interval":    strconv.Itoa(cfg.DefaultRefreshSecs),
		"auto_identify":           "1",
		"tmdb_language":           "zh-CN",
		"auth_username":           "admin",
		"auth_password_hash":      sha256Hex("admin"),
		"auth_passkey":            randomTokenFallback(),
		"tg_enabled":              "0",
		"tg_bot_token":            "",
		"tg_chat_id":              "",
		"tg_notify_rss_success":   "1",
		"tg_notify_rss_fail":      "1",
		"tg_notify_sub_success":   "1",
		"tg_notify_sub_fail":      "1",
		"tg_notify_rule_success":  "1",
		"tg_notify_rule_fail":     "1",
		"webdav_enabled":          "0",
		"webdav_url":              "",
		"webdav_username":         "",
		"webdav_password":         "",
		"webdav_path":             "/",
		"webdav_interval":         "60",
		"global_size_min":         "0",
		"global_size_max":         "0",
		"emby_host":               "",
		"emby_api_key":            "",
		"emby_dedup_enabled":      "0",
		"sub_default_resolution":  "",
		"sub_default_codec":       "",
		"sub_default_source":      "",
		"sub_default_group":       "",
		"sub_default_site":        "",
		"sub_default_save_path":   "",
		"sub_default_qb_category": "",
		"_webdav_last_hash":       "",
		"_webdav_last_backup":     "",
	}

	for key, value := range defaults {
		if _, err := s.DB.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, key, value); err != nil {
			return err
		}
	}

	var qbCount int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM qb_clients`).Scan(&qbCount); err != nil {
		return err
	}
	if qbCount == 0 {
		if _, err := s.DB.Exec(`
			INSERT INTO qb_clients (name, url, username, password, is_default)
			VALUES (?, ?, ?, ?, 1)
		`, "Default qBittorrent", cfg.DefaultQBURL, cfg.DefaultQBUsername, cfg.DefaultQBPassword); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) QueryMaps(query string, args ...any) ([]map[string]any, error) {
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	result := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}

		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = normalizeValue(values[i])
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s *Store) QueryMap(query string, args ...any) (map[string]any, error) {
	rows, err := s.QueryMaps(query, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

func (s *Store) Exec(query string, args ...any) error {
	_, err := s.DB.Exec(query, args...)
	return err
}

func (s *Store) ExecResult(query string, args ...any) (sql.Result, error) {
	return s.DB.Exec(query, args...)
}

func (s *Store) GetSetting(key, fallback string) string {
	var value string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if err != nil {
		return fallback
	}
	return value
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.DB.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, key, value)
	return err
}

func normalizeValue(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case []byte:
		return string(val)
	case time.Time:
		return val.Format(time.RFC3339)
	default:
		return val
	}
}

func AsString(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case []byte:
		return string(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		if val {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprintf("%v", val)
	}
}

func AsInt(v any) int {
	switch val := v.(type) {
	case nil:
		return 0
	case int:
		return val
	case int64:
		return int(val)
	case float64:
		return int(val)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(val))
		return parsed
	default:
		parsed, _ := strconv.Atoi(AsString(val))
		return parsed
	}
}

func AsFloat(v any) float64 {
	switch val := v.(type) {
	case nil:
		return 0
	case float64:
		return val
	case int64:
		return float64(val)
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(val), 64)
		return parsed
	default:
		parsed, _ := strconv.ParseFloat(AsString(val), 64)
		return parsed
	}
}

func AsBool(v any) bool {
	switch val := v.(type) {
	case nil:
		return false
	case bool:
		return val
	case int:
		return val != 0
	case int64:
		return val != 0
	case float64:
		return val != 0
	case string:
		return val == "1" || strings.EqualFold(val, "true")
	default:
		return false
	}
}

func sha256Hex(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func randomTokenFallback() string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
	return hex.EncodeToString(sum[:24])
}
