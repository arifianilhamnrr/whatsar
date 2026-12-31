package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/whatsar/whatsar/internal/netguard"
	"github.com/whatsar/whatsar/internal/store"
	"github.com/whatsar/whatsar/internal/wa"
)

const maxWebhookAttempts = 5

type TestResult struct {
	Delivered  bool   `json:"delivered"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

type Dispatcher struct {
	ctx    context.Context
	mgr    *wa.Manager
	client *http.Client
}

func NewDispatcher(ctx context.Context, mgr *wa.Manager) *Dispatcher {
	if ctx == nil {
		ctx = context.Background()
	}
	allowPrivate := false
	if mgr != nil {
		allowPrivate = mgr.AllowPrivateURLs()
	}
	return &Dispatcher{
		ctx:    ctx,
		mgr:    mgr,
		client: netguard.NewHTTPClient(15*time.Second, allowPrivate),
	}
}

func (d *Dispatcher) Handle(msg wa.IncomingMessage) {
	msgType := msg.Type
	if msgType == "" {
		msgType = "text"
	}
	data := map[string]any{
		"from":       msg.From,
		"chat":       msg.Chat,
		"body":       msg.Body,
		"message_id": msg.MessageID,
		"type":       msgType,
		"is_group":   msg.IsGroup,
	}
	if msg.MediaID != "" {
		data["media_id"] = msg.MediaID
		data["media_url"] = msg.MediaURL
		data["size_bytes"] = msg.SizeBytes
	}
	if msg.MimeType != "" {
		data["mimetype"] = msg.MimeType
	}
	if msg.Filename != "" {
		data["filename"] = msg.Filename
	}
	if msg.Latitude != nil && msg.Longitude != nil {
		data["latitude"] = *msg.Latitude
		data["longitude"] = *msg.Longitude
		if msg.LocationName != "" {
			data["location_name"] = msg.LocationName
		}
		if msg.LocationAddress != "" {
			data["location_address"] = msg.LocationAddress
		}
	}

	d.HandleEvent(wa.WebhookEvent{
		Event:     "message.in",
		SessionID: msg.SessionID,
		Data:      data,
	})
}

func (d *Dispatcher) HandleEvent(evt wa.WebhookEvent) {
	hooks, err := d.mgr.ListWebhooks(d.ctx, evt.SessionID)
	if err != nil {
		log.Printf("[webhook] list error: %v", err)
		return
	}
	if len(hooks) == 0 {
		return
	}

	body, err := json.Marshal(map[string]any{
		"event":      evt.Event,
		"session_id": evt.SessionID,
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"data":       evt.Data,
	})
	if err != nil {
		return
	}

	for _, hook := range hooks {
		if !containsEvent(hook.Events, evt.Event) {
			continue
		}
		go d.deliver(hook, body)
	}
}

func (d *Dispatcher) Test(ctx context.Context, hook *store.WebhookRecord) TestResult {
	body, _ := json.Marshal(map[string]any{
		"event":      "webhook.test",
		"session_id": hook.SessionID,
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"webhook_id": hook.ID,
			"message":    "Ping test dari Whatsar",
		},
	})

	start := time.Now()
	statusCode, err := d.sendOnce(ctx, hook.URL, hook.Secret, body)
	latency := time.Since(start).Milliseconds()

	res := TestResult{
		StatusCode: statusCode,
		LatencyMs:  latency,
	}
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		res.Error = errMsg
	} else if statusCode >= 400 {
		errMsg = fmt.Sprintf("HTTP %d", statusCode)
		res.Error = errMsg
	} else {
		res.Delivered = true
	}

	if d.mgr != nil {
		_ = d.mgr.AppDB().UpdateWebhookDelivery(ctx, hook.ID, statusCode, errMsg)
	}
	return res
}

func (d *Dispatcher) deliver(hook *store.WebhookRecord, body []byte) {
	var lastStatus int
	var lastErr string

	for attempt := 1; attempt <= maxWebhookAttempts; attempt++ {
		if d.ctx.Err() != nil {
			return
		}
		statusCode, err := d.sendOnce(d.ctx, hook.URL, hook.Secret, body)
		lastStatus = statusCode

		if err != nil {
			lastErr = err.Error()
			log.Printf("[webhook] %s attempt %d: %v", hook.URL, attempt, err)
		} else if statusCode < 400 {
			if attempt > 1 {
				log.Printf("[webhook] %s sukses attempt %d", hook.URL, attempt)
			}
			d.recordDelivery(hook.ID, statusCode, "")
			return
		} else if statusCode < 500 && statusCode != http.StatusTooManyRequests {
			lastErr = fmt.Sprintf("HTTP %d", statusCode)
			log.Printf("[webhook] %s gagal permanen (4xx): status %d", hook.URL, statusCode)
			d.recordDelivery(hook.ID, statusCode, lastErr)
			return
		} else {
			lastErr = fmt.Sprintf("HTTP %d", statusCode)
			log.Printf("[webhook] %s attempt %d: status %d", hook.URL, attempt, statusCode)
		}

		if attempt < maxWebhookAttempts {
			timer := time.NewTimer(webhookBackoff(attempt))
			select {
			case <-d.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}

	d.recordDelivery(hook.ID, lastStatus, lastErr)
	log.Printf("[webhook] %s gagal setelah %d attempt (%s)", hook.URL, maxWebhookAttempts, lastErr)
}

func (d *Dispatcher) sendOnce(ctx context.Context, targetURL, secret string, body []byte) (int, error) {
	if err := netguard.ValidateURL(targetURL, d.mgr != nil && d.mgr.AllowPrivateURLs()); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Whatsar-Webhook/1.0")
	if secret != "" {
		req.Header.Set("X-Whatsar-Signature", SignPayload(body, secret))
	}

	resp, err := d.client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	return resp.StatusCode, nil
}

func (d *Dispatcher) recordDelivery(id string, statusCode int, errMsg string) {
	if d.mgr == nil || id == "" {
		return
	}
	_ = d.mgr.AppDB().UpdateWebhookDelivery(context.Background(), id, statusCode, errMsg)
}

func SignPayload(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func webhookBackoff(attempt int) time.Duration {
	sec := math.Pow(2, float64(attempt-1))
	return time.Duration(sec) * time.Second
}

func containsEvent(events []string, target string) bool {
	if len(events) == 0 {
		return target == "message.in"
	}
	for _, e := range events {
		if e == target || e == "*" {
			return true
		}
	}
	return false
}