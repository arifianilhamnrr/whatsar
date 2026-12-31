package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestQueueUTCDueAndMetadata(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Simulate WIB (+07:00) timestamp that is 5 seconds in the past.
	wib := time.FixedZone("WIB", 7*3600)
	dueTime := time.Now().In(wib).Add(-5 * time.Second)

	rec := &QueueRecord{
		ID:          "q-1",
		SessionID:   "s-1",
		Recipient:   "6281234567890",
		MsgType:     "document",
		MediaURL:    "https://example.com/a.pdf",
		Caption:     "Laporan bulanan",
		FileName:    "laporan (1).pdf",
		MimeType:    "application/pdf",
		ExtraJSON:   `{"ptt":false}`,
		MaxAttempts: 5,
		NextRetryAt: dueTime,
		Status:      "pending",
	}
	if err := db.EnqueueMessage(ctx, rec); err != nil {
		t.Fatal(err)
	}

	due, err := db.ListDueQueue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 {
		t.Fatalf("expected 1 due queue item under WIB timezone, got %d", len(due))
	}
	if due[0].FileName != "laporan (1).pdf" || due[0].MimeType != "application/pdf" || due[0].Caption != "Laporan bulanan" {
		t.Fatalf("queue metadata corrupted: %+v", due[0])
	}

	if err := db.MarkQueueFailed(ctx, "q-1", "offline"); err != nil {
		t.Fatal(err)
	}
	if err := db.RetryQueueNow(ctx, "q-1"); err != nil {
		t.Fatal(err)
	}
	dueAfter, _ := db.ListDueQueue(ctx, 10)
	if len(dueAfter) != 1 {
		t.Fatalf("expected retried item to be immediately due, got %d", len(dueAfter))
	}
	if err := db.DeleteQueueItem(ctx, "q-1"); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookCRUDAndDeliveryTracking(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "wh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	wh := &WebhookRecord{
		ID:     "wh-1",
		URL:    "https://example.com/hook",
		Events: []string{"message.in", "message.status"},
		Secret: "sec-123",
		Active: true,
	}
	if err := db.CreateWebhook(ctx, wh); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateWebhookDelivery(ctx, "wh-1", 200, ""); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetWebhook(ctx, "wh-1")
	if err != nil || got == nil || got.LastStatus != 200 || got.LastTriggeredAt == nil {
		t.Fatalf("unexpected webhook after delivery update: %+v err=%v", got, err)
	}

	got.Active = false
	if err := db.UpdateWebhook(ctx, got); err != nil {
		t.Fatal(err)
	}
	active, _ := db.ListWebhooks(ctx, "")
	all, _ := db.ListAllWebhooks(ctx, "")
	if len(active) != 0 || len(all) != 1 {
		t.Fatalf("expected 0 active / 1 total, got %d / %d", len(active), len(all))
	}
	if err := db.DeleteWebhook(ctx, "wh-1"); err != nil {
		t.Fatal(err)
	}
}

func TestMessagesFilterAndReceiptStatus(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "msg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_ = db.CreateSession(ctx, "s-1", "toko", "chrome-linux", "1.0")
	_ = db.SaveMessage(ctx, &MessageRecord{
		ID: "m-1", SessionID: "s-1", Direction: "out", RemoteJID: "628111@s.whatsapp.net",
		Body: "Invoice #100", WAMsgID: "WA-1", Status: "sent", MsgType: "document", MediaFilename: "inv.pdf",
	})
	_ = db.UpdateMessageStatusByWAID(ctx, "s-1", "WA-1", "read")
	// Delivered after read must not downgrade status.
	_ = db.UpdateMessageStatusByWAID(ctx, "s-1", "WA-1", "delivered")

	msgs, total, err := db.QueryMessages(ctx, MessageFilter{SessionID: "s-1", Status: "read", Search: "Invoice"})
	if err != nil || total != 1 || len(msgs) != 1 || msgs[0].Status != "read" || msgs[0].SessionName != "toko" {
		t.Fatalf("unexpected query result: msgs=%+v total=%d err=%v", msgs, total, err)
	}
}
