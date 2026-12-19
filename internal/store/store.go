// Package store wraps the SQLite database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct{ DB *sql.DB }

var migrations = []string{
	`CREATE TABLE media(
		id INTEGER PRIMARY KEY,
		path TEXT UNIQUE NOT NULL,
		size INTEGER NOT NULL,
		mtime INTEGER NOT NULL,
		title TEXT NOT NULL,
		year INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT 0,
		container TEXT NOT NULL DEFAULT '',
		bitrate_kbps INTEGER NOT NULL DEFAULT 0,
		video_codec TEXT NOT NULL DEFAULT '',
		video_profile TEXT NOT NULL DEFAULT '',
		bit_depth INTEGER NOT NULL DEFAULT 8,
		width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0,
		has_cues INTEGER NOT NULL DEFAULT 1,
		probe_error TEXT NOT NULL DEFAULT '',
		missing INTEGER NOT NULL DEFAULT 0,
		last_played_at INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE media_tracks(
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,            -- audio | subtitle | sidecar
		idx INTEGER NOT NULL,          -- index among tracks of this kind
		stream_index INTEGER NOT NULL, -- ffprobe stream index (-1 for sidecar)
		codec TEXT NOT NULL DEFAULT '',
		channels INTEGER NOT NULL DEFAULT 0,
		lang TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		is_default INTEGER NOT NULL DEFAULT 0,
		path TEXT NOT NULL DEFAULT '', -- sidecar file path
		PRIMARY KEY(media_id, kind, idx)
	);
	CREATE TABLE renditions(
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		level TEXT NOT NULL,
		audio_idx INTEGER NOT NULL,
		status TEXT NOT NULL,          -- preparing | ready | failed
		progress REAL NOT NULL DEFAULT 0,
		size INTEGER NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		last_used_at INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY(media_id, level, audio_idx)
	);
	CREATE TABLE share_links(
		id INTEGER PRIMARY KEY,
		token_hash TEXT UNIQUE NOT NULL,
		label TEXT NOT NULL,
		expires_at INTEGER,
		max_uses INTEGER,
		uses INTEGER NOT NULL DEFAULT 0,
		revoked_at INTEGER,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE sessions(
		id INTEGER PRIMARY KEY,
		token_hash TEXT UNIQUE NOT NULL,
		role TEXT NOT NULL,
		display_name TEXT NOT NULL,
		share_link_id INTEGER REFERENCES share_links(id) ON DELETE SET NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		revoked_at INTEGER
	);
	CREATE TABLE messages(
		id INTEGER PRIMARY KEY,
		session_id INTEGER,
		display_name TEXT NOT NULL,
		kind TEXT NOT NULL,            -- chat | system
		body TEXT NOT NULL,
		media_pos_ms INTEGER,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);`,
	// TMDB metadata is kept as a JSON document plus a timestamp so failed or
	// empty lookups are not repeated on every scan.
	`ALTER TABLE media ADD COLUMN tmdb_json TEXT NOT NULL DEFAULT '';
	 ALTER TABLE media ADD COLUMN tmdb_checked_at INTEGER NOT NULL DEFAULT 0;`,
}

func Open(dataDir string) (*Store, error) {
	dsn := "file:" + filepath.Join(dataDir, "watchparty.db") +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; keeps things simple and safe
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_version(v INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v int
	if err := s.DB.QueryRow(`SELECT COALESCE(MAX(v),0) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version(v) VALUES(?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() int64 { return time.Now().UnixMilli() }

// ---------- settings ----------

func (s *Store) Setting(ctx context.Context, key, def string) string {
	var v string
	if err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
