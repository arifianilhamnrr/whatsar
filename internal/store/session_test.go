package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionProfileAndCascadeDelete(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const sessionID = "session-1"
	if err := db.CreateSession(ctx, sessionID, "test", "safari-mac", "26.5.0"); err != nil {
		t.Fatal(err)
	}
	rec, err := db.GetSession(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.DevicePreset != "safari-mac" || rec.DeviceVersion != "26.5.0" {
		t.Fatalf("unexpected device profile: %s %s", rec.DevicePreset, rec.DeviceVersion)
	}

	if err := db.SaveMessage(ctx, &MessageRecord{
		ID: sessionID + "-message", SessionID: sessionID, Direction: "out",
		RemoteJID: "628123456789@s.whatsapp.net", Body: "test", Status: "sent",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueMessage(ctx, &QueueRecord{
		ID: sessionID + "-queue", SessionID: sessionID, Recipient: "628123456789",
		MsgType: "text", Body: "queued", MaxAttempts: 5, NextRetryAt: time.Now(), Status: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateWebhook(ctx, &WebhookRecord{
		ID: sessionID + "-webhook", SessionID: sessionID, URL: "https://example.com/hook",
		Events: []string{"message.in"}, Active: true,
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.DeleteSession(ctx, sessionID); err != nil {
		t.Fatal(err)
	}
	if rec, err := db.GetSession(ctx, sessionID); err != nil || rec != nil {
		t.Fatalf("session still exists: rec=%v err=%v", rec, err)
	}

	for table := range map[string]struct{}{"messages": {}, "message_queue": {}, "webhooks": {}} {
		var count int
		if err := db.conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE session_id = ?", sessionID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s still has %d rows", table, count)
		}
	}
}

func TestMigratesExistingSessionsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", SQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE sessions (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, wa_jid TEXT, phone TEXT,
		status TEXT NOT NULL DEFAULT 'created', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(`INSERT INTO sessions (id, name) VALUES ('legacy', 'legacy')`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec, err := db.GetSession(context.Background(), "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if rec.DevicePreset != "chrome-linux" || rec.DeviceVersion != "1.0" {
		t.Fatalf("unexpected migrated profile: %s %s", rec.DevicePreset, rec.DeviceVersion)
	}
}
