package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type QueueRecord struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	Recipient   string    `json:"recipient"`
	MsgType     string    `json:"msg_type"`
	Body        string    `json:"body,omitempty"`
	MediaURL    string    `json:"media_url,omitempty"`
	Caption     string    `json:"caption,omitempty"`
	FileName    string    `json:"filename,omitempty"`
	MimeType    string    `json:"mimetype,omitempty"`
	ExtraJSON   string    `json:"extra_json,omitempty"`
	ReplyTo     string    `json:"reply_to,omitempty"`
	QuotedText  string    `json:"quoted_text,omitempty"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	NextRetryAt time.Time `json:"next_retry_at"`
	Status      string    `json:"status"`
	LastError   string    `json:"last_error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

func formatSQLiteUTC(t time.Time) string {
	return t.UTC().Format(sqliteTimeLayout)
}

func (db *DB) EnqueueMessage(ctx context.Context, rec *QueueRecord) error {
	_, err := db.conn.ExecContext(ctx,
		`INSERT INTO message_queue
		 (id, session_id, recipient, msg_type, body, media_url, caption, filename, mimetype, extra_json,
		  reply_to, quoted_text, attempts, max_attempts, next_retry_at, status, last_error)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.SessionID, rec.Recipient, rec.MsgType, rec.Body, rec.MediaURL, rec.Caption,
		rec.FileName, rec.MimeType, rec.ExtraJSON, rec.ReplyTo, rec.QuotedText,
		rec.Attempts, rec.MaxAttempts, formatSQLiteUTC(rec.NextRetryAt), rec.Status, rec.LastError,
	)
	if err != nil {
		return fmt.Errorf("enqueue message: %w", err)
	}
	return nil
}

func (db *DB) ListDueQueue(ctx context.Context, limit int) ([]*QueueRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	nowUTC := formatSQLiteUTC(time.Now())
	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, session_id, recipient, msg_type, COALESCE(body,''), COALESCE(media_url,''),
		        COALESCE(caption,''), COALESCE(filename,''), COALESCE(mimetype,''), COALESCE(extra_json,''),
		        COALESCE(reply_to,''), COALESCE(quoted_text,''),
		        attempts, max_attempts, next_retry_at, status, COALESCE(last_error,''), created_at
		 FROM message_queue
		 WHERE status = 'pending' AND next_retry_at <= ?
		 ORDER BY next_retry_at ASC LIMIT ?`, nowUTC, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list due queue: %w", err)
	}
	defer rows.Close()
	return scanQueueRows(rows)
}

func (db *DB) ListQueue(ctx context.Context, status string, limit, offset int) ([]*QueueRecord, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}

	clause := ""
	var args []any
	if status != "" {
		clause = " WHERE status = ?"
		args = append(args, status)
	}

	var total int
	if err := db.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_queue`+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count queue: %w", err)
	}

	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, session_id, recipient, msg_type, COALESCE(body,''), COALESCE(media_url,''),
		        COALESCE(caption,''), COALESCE(filename,''), COALESCE(mimetype,''), COALESCE(extra_json,''),
		        COALESCE(reply_to,''), COALESCE(quoted_text,''),
		        attempts, max_attempts, next_retry_at, status, COALESCE(last_error,''), created_at
		 FROM message_queue`+clause+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list queue: %w", err)
	}
	defer rows.Close()
	items, err := scanQueueRows(rows)
	return items, total, err
}

func (db *DB) GetQueueItem(ctx context.Context, id string) (*QueueRecord, error) {
	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, session_id, recipient, msg_type, COALESCE(body,''), COALESCE(media_url,''),
		        COALESCE(caption,''), COALESCE(filename,''), COALESCE(mimetype,''), COALESCE(extra_json,''),
		        COALESCE(reply_to,''), COALESCE(quoted_text,''),
		        attempts, max_attempts, next_retry_at, status, COALESCE(last_error,''), created_at
		 FROM message_queue WHERE id = ?`, id,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanQueueRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0], nil
}

func (db *DB) UpdateQueueAttempt(ctx context.Context, id string, attempts int, nextRetry time.Time, lastErr string) error {
	_, err := db.conn.ExecContext(ctx,
		`UPDATE message_queue SET attempts = ?, next_retry_at = ?, last_error = ?, status = 'pending'
		 WHERE id = ?`,
		attempts, formatSQLiteUTC(nextRetry), lastErr, id,
	)
	return err
}

func (db *DB) RetryQueueNow(ctx context.Context, id string) error {
	res, err := db.conn.ExecContext(ctx,
		`UPDATE message_queue
		 SET status = 'pending', attempts = CASE WHEN attempts >= max_attempts THEN max_attempts - 1 ELSE attempts END,
		     next_retry_at = ?
		 WHERE id = ?`,
		formatSQLiteUTC(time.Now()), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("item antrian tidak ditemukan")
	}
	return nil
}

func (db *DB) DeleteQueueItem(ctx context.Context, id string) error {
	res, err := db.conn.ExecContext(ctx, `DELETE FROM message_queue WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("item antrian tidak ditemukan")
	}
	return nil
}

func (db *DB) MarkQueueDone(ctx context.Context, id string) error {
	_, err := db.conn.ExecContext(ctx,
		`UPDATE message_queue SET status = 'sent', last_error = '' WHERE id = ?`, id,
	)
	return err
}

func (db *DB) MarkQueueFailed(ctx context.Context, id, lastErr string) error {
	_, err := db.conn.ExecContext(ctx,
		`UPDATE message_queue SET status = 'failed', last_error = ? WHERE id = ?`, lastErr, id,
	)
	return err
}

func (db *DB) CountPendingQueue(ctx context.Context) (int, error) {
	var n int
	err := db.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM message_queue WHERE status = 'pending'`,
	).Scan(&n)
	return n, err
}

func scanQueueRows(rows *sql.Rows) ([]*QueueRecord, error) {
	var out []*QueueRecord
	for rows.Next() {
		var r QueueRecord
		if err := rows.Scan(
			&r.ID, &r.SessionID, &r.Recipient, &r.MsgType, &r.Body, &r.MediaURL, &r.Caption,
			&r.FileName, &r.MimeType, &r.ExtraJSON, &r.ReplyTo, &r.QuotedText,
			&r.Attempts, &r.MaxAttempts, &r.NextRetryAt, &r.Status, &r.LastError, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}