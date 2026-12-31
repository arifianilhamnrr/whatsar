package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type WebhookRecord struct {
	ID              string     `json:"id"`
	SessionID       string     `json:"session_id,omitempty"`
	URL             string     `json:"url"`
	Events          []string   `json:"events"`
	Secret          string     `json:"-"`
	HasSecret       bool       `json:"has_secret"`
	Active          bool       `json:"active"`
	LastStatus      int        `json:"last_status,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

func (db *DB) CreateWebhook(ctx context.Context, wh *WebhookRecord) error {
	events, err := json.Marshal(wh.Events)
	if err != nil {
		return err
	}
	active := boolInt(wh.Active)
	_, err = db.conn.ExecContext(ctx,
		`INSERT INTO webhooks (id, session_id, url, events, secret, active) VALUES (?, ?, ?, ?, ?, ?)`,
		wh.ID, nullIfEmpty(wh.SessionID), wh.URL, string(events), wh.Secret, active,
	)
	if err != nil {
		return fmt.Errorf("create webhook: %w", err)
	}
	wh.HasSecret = wh.Secret != ""
	return nil
}

func (db *DB) GetWebhook(ctx context.Context, id string) (*WebhookRecord, error) {
	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, COALESCE(session_id,''), url, events, COALESCE(secret,''), active,
		        COALESCE(last_status,0), COALESCE(last_error,''), last_triggered_at, created_at
		 FROM webhooks WHERE id = ?`, id,
	)
	if err != nil {
		return nil, fmt.Errorf("get webhook: %w", err)
	}
	defer rows.Close()
	list, err := scanWebhookRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListWebhooks returns active webhooks matching a session (or global) for event dispatch.
func (db *DB) ListWebhooks(ctx context.Context, sessionID string) ([]*WebhookRecord, error) {
	return db.queryWebhooks(ctx, sessionID, true)
}

// ListAllWebhooks returns all webhooks (active and inactive) for management API/UI.
func (db *DB) ListAllWebhooks(ctx context.Context, sessionID string) ([]*WebhookRecord, error) {
	return db.queryWebhooks(ctx, sessionID, false)
}

func (db *DB) queryWebhooks(ctx context.Context, sessionID string, activeOnly bool) ([]*WebhookRecord, error) {
	q := `SELECT id, COALESCE(session_id,''), url, events, COALESCE(secret,''), active,
	             COALESCE(last_status,0), COALESCE(last_error,''), last_triggered_at, created_at
	      FROM webhooks`
	var args []any
	switch {
	case activeOnly && sessionID != "":
		q += ` WHERE active = 1 AND (session_id = ? OR session_id IS NULL OR session_id = '')`
		args = append(args, sessionID)
	case activeOnly:
		q += ` WHERE active = 1`
	case sessionID != "":
		q += ` WHERE session_id = ?`
		args = append(args, sessionID)
	}
	q += ` ORDER BY created_at DESC`

	rows, err := db.conn.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	defer rows.Close()
	return scanWebhookRows(rows)
}

func (db *DB) UpdateWebhook(ctx context.Context, wh *WebhookRecord) error {
	events, err := json.Marshal(wh.Events)
	if err != nil {
		return err
	}
	res, err := db.conn.ExecContext(ctx,
		`UPDATE webhooks SET session_id = ?, url = ?, events = ?, secret = ?, active = ? WHERE id = ?`,
		nullIfEmpty(wh.SessionID), wh.URL, string(events), wh.Secret, boolInt(wh.Active), wh.ID,
	)
	if err != nil {
		return fmt.Errorf("update webhook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("webhook tidak ditemukan")
	}
	wh.HasSecret = wh.Secret != ""
	return nil
}

func (db *DB) UpdateWebhookDelivery(ctx context.Context, id string, statusCode int, errMsg string) error {
	_, err := db.conn.ExecContext(ctx,
		`UPDATE webhooks SET last_status = ?, last_error = ?, last_triggered_at = ? WHERE id = ?`,
		statusCode, errMsg, formatSQLiteUTC(time.Now()), id,
	)
	return err
}

func (db *DB) DeleteWebhook(ctx context.Context, id string) error {
	res, err := db.conn.ExecContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete webhook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("webhook tidak ditemukan")
	}
	return nil
}

func scanWebhookRows(rows *sql.Rows) ([]*WebhookRecord, error) {
	var out []*WebhookRecord
	for rows.Next() {
		var wh WebhookRecord
		var eventsJSON string
		var active int
		var lastAt sql.NullTime
		if err := rows.Scan(
			&wh.ID, &wh.SessionID, &wh.URL, &eventsJSON, &wh.Secret, &active,
			&wh.LastStatus, &wh.LastError, &lastAt, &wh.CreatedAt,
		); err != nil {
			return nil, err
		}
		wh.Active = active == 1
		wh.HasSecret = wh.Secret != ""
		if lastAt.Valid {
			t := lastAt.Time
			wh.LastTriggeredAt = &t
		}
		_ = json.Unmarshal([]byte(eventsJSON), &wh.Events)
		out = append(out, &wh)
	}
	return out, rows.Err()
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}