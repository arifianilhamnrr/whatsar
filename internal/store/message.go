package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type MessageRecord struct {
	ID            string    `json:"id"`
	SessionID     string    `json:"session_id"`
	SessionName   string    `json:"session_name,omitempty"`
	Direction     string    `json:"direction"`
	RemoteJID     string    `json:"remote_jid"`
	Body          string    `json:"body"`
	WAMsgID       string    `json:"wa_msg_id,omitempty"`
	Status        string    `json:"status"`
	MsgType       string    `json:"msg_type"`
	MediaID       string    `json:"media_id,omitempty"`
	MediaMime     string    `json:"media_mime,omitempty"`
	MediaFilename string    `json:"media_filename,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type MessageFilter struct {
	SessionID string
	Direction string
	MsgType   string
	Status    string
	Search    string
	Limit     int
	Offset    int
}

func (db *DB) SaveMessage(ctx context.Context, msg *MessageRecord) error {
	if msg.MsgType == "" {
		msg.MsgType = "text"
	}
	_, err := db.conn.ExecContext(ctx,
		`INSERT INTO messages (id, session_id, direction, remote_jid, body, wa_msg_id, status, msg_type, media_id, media_mime, media_filename)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.SessionID, msg.Direction, msg.RemoteJID, msg.Body, msg.WAMsgID, msg.Status,
		msg.MsgType, msg.MediaID, msg.MediaMime, msg.MediaFilename,
	)
	if err != nil {
		return fmt.Errorf("save message: %w", err)
	}
	return nil
}

func (db *DB) UpdateMessageStatusByWAID(ctx context.Context, sessionID, waMsgID, status string) error {
	if waMsgID == "" {
		return nil
	}
	_, err := db.conn.ExecContext(ctx,
		`UPDATE messages SET status = ?
		 WHERE session_id = ? AND wa_msg_id = ?
		   AND NOT (status = 'read' AND ? = 'delivered')`,
		status, sessionID, waMsgID, status,
	)
	return err
}

func (db *DB) QueryMessages(ctx context.Context, f MessageFilter) ([]*MessageRecord, int, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	var where []string
	var args []any
	if f.SessionID != "" {
		where = append(where, "m.session_id = ?")
		args = append(args, f.SessionID)
	}
	if f.Direction != "" {
		where = append(where, "m.direction = ?")
		args = append(args, f.Direction)
	}
	if f.MsgType != "" {
		where = append(where, "m.msg_type = ?")
		args = append(args, f.MsgType)
	}
	if f.Status != "" {
		where = append(where, "m.status = ?")
		args = append(args, f.Status)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(m.body LIKE ? OR m.remote_jid LIKE ? OR m.media_filename LIKE ?)")
		args = append(args, like, like, like)
	}

	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := db.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m`+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count messages: %w", err)
	}

	query := `SELECT m.id, m.session_id, COALESCE(s.name, ''), m.direction, m.remote_jid,
	                 COALESCE(m.body,''), COALESCE(m.wa_msg_id,''), m.status,
	                 COALESCE(m.msg_type,'text'), COALESCE(m.media_id,''), COALESCE(m.media_mime,''), COALESCE(m.media_filename,''),
	                 m.created_at
	          FROM messages m
	          LEFT JOIN sessions s ON s.id = m.session_id` + clause + ` ORDER BY m.created_at DESC LIMIT ? OFFSET ?`
	rows, err := db.conn.QueryContext(ctx, query, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	var out []*MessageRecord
	for rows.Next() {
		var m MessageRecord
		if err := rows.Scan(
			&m.ID, &m.SessionID, &m.SessionName, &m.Direction, &m.RemoteJID,
			&m.Body, &m.WAMsgID, &m.Status, &m.MsgType, &m.MediaID, &m.MediaMime, &m.MediaFilename,
			&m.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, &m)
	}
	return out, total, rows.Err()
}

func (db *DB) ListMessages(ctx context.Context, sessionID string, limit, offset int) ([]*MessageRecord, error) {
	msgs, _, err := db.QueryMessages(ctx, MessageFilter{SessionID: sessionID, Limit: limit, Offset: offset})
	return msgs, err
}

func (db *DB) ListAllMessages(ctx context.Context, limit, offset int) ([]*MessageRecord, error) {
	msgs, _, err := db.QueryMessages(ctx, MessageFilter{Limit: limit, Offset: offset})
	return msgs, err
}