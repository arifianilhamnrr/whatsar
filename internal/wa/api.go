package wa

import (
	"context"
	"encoding/base64"
	"fmt"

	qrcode "github.com/skip2/go-qrcode"

	appstore "github.com/whatsar/whatsar/internal/store"
)

type QRInfo struct {
	Code        string `json:"code"`
	ImageBase64 string `json:"image_base64"`
	Status      string `json:"status"`
}

type PairCodeInfo struct {
	Code   string `json:"code"`
	Status string `json:"status"`
}

func (m *Manager) ListSessionInfos(ctx context.Context) ([]SessionInfo, error) {
	records, err := m.db.ListSessions(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]SessionInfo, 0, len(records))
	for _, rec := range records {
		out = append(out, m.buildSessionInfo(rec))
	}
	return out, nil
}

func (m *Manager) GetSessionInfo(ctx context.Context, id string) (*SessionInfo, error) {
	rec, err := m.db.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("session %s tidak ditemukan", id)
	}
	info := m.buildSessionInfo(rec)
	return &info, nil
}

func (m *Manager) GetQRInfo(ctx context.Context, id string) (*QRInfo, error) {
	sess, err := m.EnsureLoaded(ctx, id)
	if err != nil {
		return nil, err
	}

	code := sess.GetQR()
	st := sess.GetStatus()

	info := &QRInfo{
		Code:   code,
		Status: string(st),
	}

	if code != "" {
		png, err := qrcode.Encode(code, qrcode.Medium, 256)
		if err != nil {
			return nil, fmt.Errorf("generate qr: %w", err)
		}
		info.ImageBase64 = base64.StdEncoding.EncodeToString(png)
	}

	return info, nil
}

func (m *Manager) ListMessages(ctx context.Context, sessionID string, limit, offset int) ([]*appstore.MessageRecord, error) {
	return m.db.ListMessages(ctx, sessionID, limit, offset)
}

func (m *Manager) ListAllMessages(ctx context.Context, limit, offset int) ([]*appstore.MessageRecord, error) {
	return m.db.ListAllMessages(ctx, limit, offset)
}

func (m *Manager) QueryMessages(ctx context.Context, filter appstore.MessageFilter) ([]*appstore.MessageRecord, int, error) {
	return m.db.QueryMessages(ctx, filter)
}

func (m *Manager) ListQueue(ctx context.Context, status string, limit, offset int) ([]*appstore.QueueRecord, int, error) {
	return m.db.ListQueue(ctx, status, limit, offset)
}

func (m *Manager) RetryQueueNow(ctx context.Context, id string) error {
	return m.db.RetryQueueNow(ctx, id)
}

func (m *Manager) DeleteQueueItem(ctx context.Context, id string) error {
	return m.db.DeleteQueueItem(ctx, id)
}

func (m *Manager) RegisterWebhook(ctx context.Context, wh *appstore.WebhookRecord) error {
	if wh.SessionID != "" {
		rec, err := m.db.GetSession(ctx, wh.SessionID)
		if err != nil {
			return err
		}
		if rec == nil {
			return fmt.Errorf("session %s tidak ditemukan", wh.SessionID)
		}
	}
	return m.db.CreateWebhook(ctx, wh)
}

func (m *Manager) ListWebhooks(ctx context.Context, sessionID string) ([]*appstore.WebhookRecord, error) {
	return m.db.ListWebhooks(ctx, sessionID)
}

func (m *Manager) ListAllWebhooks(ctx context.Context, sessionID string) ([]*appstore.WebhookRecord, error) {
	return m.db.ListAllWebhooks(ctx, sessionID)
}

func (m *Manager) GetWebhook(ctx context.Context, id string) (*appstore.WebhookRecord, error) {
	return m.db.GetWebhook(ctx, id)
}

func (m *Manager) UpdateWebhook(ctx context.Context, wh *appstore.WebhookRecord) error {
	if wh.SessionID != "" {
		rec, err := m.db.GetSession(ctx, wh.SessionID)
		if err != nil {
			return err
		}
		if rec == nil {
			return fmt.Errorf("session %s tidak ditemukan", wh.SessionID)
		}
	}
	return m.db.UpdateWebhook(ctx, wh)
}

func (m *Manager) DeleteWebhook(ctx context.Context, id string) error {
	return m.db.DeleteWebhook(ctx, id)
}
