package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type MediaRecord struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	MessageID string    `json:"message_id,omitempty"`
	Filename  string    `json:"filename,omitempty"`
	MimeType  string    `json:"mimetype"`
	SizeBytes int64     `json:"size_bytes"`
	RelPath   string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

func (db *DB) SaveMedia(ctx context.Context, rec *MediaRecord) error {
	_, err := db.conn.ExecContext(ctx,
		`INSERT INTO media_files (id, session_id, message_id, filename, mimetype, size_bytes, rel_path)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.SessionID, rec.MessageID, rec.Filename, rec.MimeType, rec.SizeBytes, rec.RelPath,
	)
	if err != nil {
		return fmt.Errorf("save media: %w", err)
	}
	return nil
}

func (db *DB) GetMedia(ctx context.Context, id string) (*MediaRecord, error) {
	row := db.conn.QueryRowContext(ctx,
		`SELECT id, session_id, COALESCE(message_id,''), COALESCE(filename,''),
		        COALESCE(mimetype,'application/octet-stream'), size_bytes, rel_path, created_at
		 FROM media_files WHERE id = ?`, id,
	)
	var m MediaRecord
	err := row.Scan(&m.ID, &m.SessionID, &m.MessageID, &m.Filename, &m.MimeType, &m.SizeBytes, &m.RelPath, &m.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get media: %w", err)
	}
	return &m, nil
}

func (db *DB) ListExpiredMedia(ctx context.Context, before time.Time) ([]*MediaRecord, error) {
	rows, err := db.conn.QueryContext(ctx,
		`SELECT id, session_id, COALESCE(message_id,''), COALESCE(filename,''),
		        COALESCE(mimetype,'application/octet-stream'), size_bytes, rel_path, created_at
		 FROM media_files WHERE created_at < ?`,
		formatSQLiteUTC(before),
	)
	if err != nil {
		return nil, fmt.Errorf("list expired media: %w", err)
	}
	defer rows.Close()

	var out []*MediaRecord
	for rows.Next() {
		var m MediaRecord
		if err := rows.Scan(&m.ID, &m.SessionID, &m.MessageID, &m.Filename, &m.MimeType, &m.SizeBytes, &m.RelPath, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (db *DB) DeleteMedia(ctx context.Context, id string) error {
	_, err := db.conn.ExecContext(ctx, `DELETE FROM media_files WHERE id = ?`, id)
	return err
}
