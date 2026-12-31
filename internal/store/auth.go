package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type AdminSessionRecord struct {
	TokenHash string    `json:"-"`
	UserAgent string    `json:"user_agent"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type APIKeyRecord struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Prefix     string     `json:"prefix"`
	KeyHash    string     `json:"-"`
	Active     bool       `json:"active"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (db *DB) CreateAdminSession(ctx context.Context, s *AdminSessionRecord) error {
	_, err := db.conn.ExecContext(ctx,
		`INSERT INTO admin_sessions (token_hash, user_agent, ip, expires_at) VALUES (?, ?, ?, ?)`,
		s.TokenHash, s.UserAgent, s.IP, formatSQLiteUTC(s.ExpiresAt),
	)
	return err
}

func (db *DB) GetAdminSession(ctx context.Context, tokenHash string) (*AdminSessionRecord, error) {
	row := db.conn.QueryRowContext(ctx,
		`SELECT token_hash, COALESCE(user_agent,''), COALESCE(ip,''), created_at, expires_at
		 FROM admin_sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, formatSQLiteUTC(time.Now()),
	)
	var s AdminSessionRecord
	err := row.Scan(&s.TokenHash, &s.UserAgent, &s.IP, &s.CreatedAt, &s.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &s, err
}

func (db *DB) ListAdminSessions(ctx context.Context) ([]*AdminSessionRecord, error) {
	rows, err := db.conn.QueryContext(ctx,
		`SELECT token_hash, COALESCE(user_agent,''), COALESCE(ip,''), created_at, expires_at
		 FROM admin_sessions WHERE expires_at > ? ORDER BY created_at DESC`,
		formatSQLiteUTC(time.Now()),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AdminSessionRecord
	for rows.Next() {
		var s AdminSessionRecord
		if err := rows.Scan(&s.TokenHash, &s.UserAgent, &s.IP, &s.CreatedAt, &s.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

func (db *DB) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	_, err := db.conn.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (db *DB) DeleteOtherAdminSessions(ctx context.Context, keepHash string) error {
	if keepHash == "" {
		_, err := db.conn.ExecContext(ctx, `DELETE FROM admin_sessions`)
		return err
	}
	_, err := db.conn.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash != ?`, keepHash)
	return err
}

func (db *DB) PruneExpiredAdminSessions(ctx context.Context) error {
	_, err := db.conn.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, formatSQLiteUTC(time.Now()))
	return err
}

func (db *DB) CreateAPIKey(ctx context.Context, rec *APIKeyRecord) error {
	_, err := db.conn.ExecContext(ctx,
		`INSERT INTO api_keys (id, label, prefix, key_hash, active) VALUES (?, ?, ?, ?, ?)`,
		rec.ID, rec.Label, rec.Prefix, rec.KeyHash, boolInt(rec.Active),
	)
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	return nil
}

func (db *DB) GetAPIKeyByHash(ctx context.Context, hash string) (*APIKeyRecord, error) {
	row := db.conn.QueryRowContext(ctx,
		`SELECT id, label, prefix, key_hash, active, last_used_at, created_at
		 FROM api_keys WHERE key_hash = ? AND active = 1`, hash,
	)
	var k APIKeyRecord
	var active int
	var lastUsed sql.NullTime
	err := row.Scan(&k.ID, &k.Label, &k.Prefix, &k.KeyHash, &active, &lastUsed, &k.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	k.Active = active == 1
	if lastUsed.Valid {
		t := lastUsed.Time
		k.LastUsedAt = &t
	}
	return &k, nil
}

func (db *DB) ListAPIKeys(ctx context.Context) ([]*APIKeyRecord, error) {
	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, label, prefix, key_hash, active, last_used_at, created_at
		 FROM api_keys ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*APIKeyRecord
	for rows.Next() {
		var k APIKeyRecord
		var active int
		var lastUsed sql.NullTime
		if err := rows.Scan(&k.ID, &k.Label, &k.Prefix, &k.KeyHash, &active, &lastUsed, &k.CreatedAt); err != nil {
			return nil, err
		}
		k.Active = active == 1
		if lastUsed.Valid {
			t := lastUsed.Time
			k.LastUsedAt = &t
		}
		out = append(out, &k)
	}
	return out, rows.Err()
}

func (db *DB) CountAPIKeys(ctx context.Context) (int, error) {
	var n int
	err := db.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&n)
	return n, err
}

func (db *DB) TouchAPIKey(ctx context.Context, id string) error {
	_, err := db.conn.ExecContext(ctx,
		`UPDATE api_keys SET last_used_at = ? WHERE id = ?`,
		formatSQLiteUTC(time.Now()), id,
	)
	return err
}

func (db *DB) SetAPIKeyActive(ctx context.Context, id string, active bool) error {
	res, err := db.conn.ExecContext(ctx, `UPDATE api_keys SET active = ? WHERE id = ?`, boolInt(active), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("API key tidak ditemukan")
	}
	return nil
}

func (db *DB) DeleteAPIKey(ctx context.Context, id string) error {
	res, err := db.conn.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("API key tidak ditemukan")
	}
	return nil
}
