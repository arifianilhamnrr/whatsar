package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const sqliteTimeLayout = "2006-01-02 15:04:05"

type DB struct {
	conn *sql.DB
}

func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	conn, err := sql.Open("sqlite", SQLiteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	ConfigureSQLite(conn)

	db := &DB{conn: conn}
	if err := db.migrate(context.Background()); err != nil {
		conn.Close()
		return nil, err
	}

	return db, nil
}

func (db *DB) Close() error {
	if db.conn != nil {
		return db.conn.Close()
	}
	return nil
}

func (db *DB) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS sessions (
			id             TEXT PRIMARY KEY,
			name           TEXT NOT NULL,
			wa_jid         TEXT,
			phone          TEXT,
			status         TEXT NOT NULL DEFAULT 'created',
			device_preset  TEXT NOT NULL DEFAULT 'chrome-linux',
			device_version TEXT NOT NULL DEFAULT '1.0',
			created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id             TEXT PRIMARY KEY,
			session_id     TEXT NOT NULL REFERENCES sessions(id),
			direction      TEXT NOT NULL,
			remote_jid     TEXT NOT NULL,
			body           TEXT,
			wa_msg_id      TEXT,
			status         TEXT NOT NULL DEFAULT 'received',
			msg_type       TEXT NOT NULL DEFAULT 'text',
			media_id       TEXT NOT NULL DEFAULT '',
			media_mime     TEXT NOT NULL DEFAULT '',
			media_filename TEXT NOT NULL DEFAULT '',
			created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_wa_msg_id ON messages(session_id, wa_msg_id)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_created_at ON messages(created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS webhooks (
			id                TEXT PRIMARY KEY,
			session_id        TEXT,
			url               TEXT NOT NULL,
			events            TEXT NOT NULL DEFAULT '["message.in"]',
			secret            TEXT,
			active            INTEGER NOT NULL DEFAULT 1,
			last_status       INTEGER NOT NULL DEFAULT 0,
			last_error        TEXT NOT NULL DEFAULT '',
			last_triggered_at DATETIME,
			created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key        TEXT PRIMARY KEY,
			value      TEXT NOT NULL,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS message_queue (
			id            TEXT PRIMARY KEY,
			session_id    TEXT NOT NULL,
			recipient     TEXT NOT NULL,
			msg_type      TEXT NOT NULL DEFAULT 'text',
			body          TEXT,
			media_url     TEXT,
			caption       TEXT,
			filename      TEXT NOT NULL DEFAULT '',
			mimetype      TEXT NOT NULL DEFAULT '',
			extra_json    TEXT NOT NULL DEFAULT '',
			reply_to      TEXT,
			quoted_text   TEXT,
			attempts      INTEGER NOT NULL DEFAULT 0,
			max_attempts  INTEGER NOT NULL DEFAULT 5,
			next_retry_at DATETIME NOT NULL,
			status        TEXT NOT NULL DEFAULT 'pending',
			last_error    TEXT,
			created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_queue_pending ON message_queue(status, next_retry_at)`,
		`CREATE TABLE IF NOT EXISTS media_files (
			id         TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			message_id TEXT NOT NULL DEFAULT '',
			filename   TEXT NOT NULL DEFAULT '',
			mimetype   TEXT NOT NULL DEFAULT 'application/octet-stream',
			size_bytes INTEGER NOT NULL DEFAULT 0,
			rel_path   TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_media_session ON media_files(session_id)`,
		`CREATE INDEX IF NOT EXISTS idx_media_created_at ON media_files(created_at)`,
		`CREATE TABLE IF NOT EXISTS admin_sessions (
			token_hash TEXT PRIMARY KEY,
			user_agent TEXT NOT NULL DEFAULT '',
			ip         TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS api_keys (
			id           TEXT PRIMARY KEY,
			label        TEXT NOT NULL,
			prefix       TEXT NOT NULL,
			key_hash     TEXT NOT NULL UNIQUE,
			active       INTEGER NOT NULL DEFAULT 1,
			last_used_at DATETIME,
			created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
	}

	for _, stmt := range stmts {
		if _, err := db.conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}

	alters := []string{
		`ALTER TABLE sessions ADD COLUMN device_preset TEXT NOT NULL DEFAULT 'chrome-linux'`,
		`ALTER TABLE sessions ADD COLUMN device_version TEXT NOT NULL DEFAULT '1.0'`,
		`ALTER TABLE messages ADD COLUMN msg_type TEXT NOT NULL DEFAULT 'text'`,
		`ALTER TABLE messages ADD COLUMN media_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE messages ADD COLUMN media_mime TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE messages ADD COLUMN media_filename TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE message_queue ADD COLUMN filename TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE message_queue ADD COLUMN mimetype TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE message_queue ADD COLUMN extra_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE webhooks ADD COLUMN last_status INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE webhooks ADD COLUMN last_error TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE webhooks ADD COLUMN last_triggered_at DATETIME`,
	}
	for _, stmt := range alters {
		if _, err := db.conn.ExecContext(ctx, stmt); err != nil && !isDuplicateColumnError(err) {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

func isDuplicateColumnError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "duplicate column name")
}
