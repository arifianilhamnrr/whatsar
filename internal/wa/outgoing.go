package wa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/whatsar/whatsar/internal/netguard"
	appstore "github.com/whatsar/whatsar/internal/store"
)

type OutgoingMessage struct {
	SessionID       string
	To              string
	Type            string // text, image, document, video, audio, location
	Text            string
	ImageURL        string
	ImageB64        string
	DocumentURL     string
	DocumentB64     string
	VideoURL        string
	VideoB64        string
	AudioURL        string
	AudioB64        string
	PTT             bool
	Latitude        *float64
	Longitude       *float64
	LocationName    string
	LocationAddress string
	FileName        string
	MimeType        string
	Caption         string
	ReplyTo         string
	QuotedText      string
	QueueRetry      bool
}

type queueExtra struct {
	PTT             bool     `json:"ptt,omitempty"`
	Latitude        *float64 `json:"latitude,omitempty"`
	Longitude       *float64 `json:"longitude,omitempty"`
	LocationName    string   `json:"location_name,omitempty"`
	LocationAddress string   `json:"location_address,omitempty"`
}

type SendResult struct {
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	Queued    bool   `json:"queued,omitempty"`
	QueueID   string `json:"queue_id,omitempty"`
}

func (m *Manager) SendOutgoing(ctx context.Context, msg OutgoingMessage) (*SendResult, error) {
	sess, err := m.Get(msg.SessionID)
	if err != nil {
		if !msg.QueueRetry {
			return nil, err
		}
		queueID, qerr := m.enqueueOutgoing(ctx, msg, err.Error())
		if qerr != nil {
			return nil, fmt.Errorf("%v (gagal enqueue: %v)", err, qerr)
		}
		return &SendResult{Status: "queued", Queued: true, QueueID: queueID}, nil
	}

	waID, err := sess.sendOutgoing(ctx, msg)
	if err == nil {
		return &SendResult{MessageID: waID, Status: "sent"}, nil
	}

	if !msg.QueueRetry {
		return nil, err
	}

	queueID, qerr := m.enqueueOutgoing(ctx, msg, err.Error())
	if qerr != nil {
		return nil, fmt.Errorf("%v (gagal enqueue: %v)", err, qerr)
	}
	return &SendResult{Status: "queued", Queued: true, QueueID: queueID}, nil
}

func (m *Manager) enqueueOutgoing(ctx context.Context, msg OutgoingMessage, lastErr string) (string, error) {
	msgType := strings.ToLower(strings.TrimSpace(msg.Type))
	if msgType == "" {
		msgType = "text"
	}
	extraBytes, _ := json.Marshal(queueExtra{
		PTT:             msg.PTT,
		Latitude:        msg.Latitude,
		Longitude:       msg.Longitude,
		LocationName:    msg.LocationName,
		LocationAddress: msg.LocationAddress,
	})

	id := uuid.New().String()
	rec := &appstore.QueueRecord{
		ID:          id,
		SessionID:   msg.SessionID,
		Recipient:   msg.To,
		MsgType:     msgType,
		Body:        msg.Text,
		Caption:     msg.Caption,
		FileName:    msg.FileName,
		MimeType:    msg.MimeType,
		ExtraJSON:   string(extraBytes),
		ReplyTo:     msg.ReplyTo,
		QuotedText:  msg.QuotedText,
		Attempts:    0,
		MaxAttempts: 5,
		NextRetryAt: time.Now().UTC().Add(30 * time.Second),
		Status:      "pending",
		LastError:   lastErr,
	}

	switch msgType {
	case "image":
		rec.MediaURL = msg.ImageURL
		if msg.ImageB64 != "" {
			rec.Body = msg.ImageB64
		}
	case "document":
		rec.MediaURL = msg.DocumentURL
		if msg.DocumentB64 != "" {
			rec.Body = msg.DocumentB64
		}
	case "video":
		rec.MediaURL = msg.VideoURL
		if msg.VideoB64 != "" {
			rec.Body = msg.VideoB64
		}
	case "audio":
		rec.MediaURL = msg.AudioURL
		if msg.AudioB64 != "" {
			rec.Body = msg.AudioB64
		}
	}

	if err := m.db.EnqueueMessage(ctx, rec); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Session) sendOutgoing(ctx context.Context, msg OutgoingMessage) (string, error) {
	if !s.IsConnected() {
		return "", fmt.Errorf("session %s tidak terkoneksi", s.ID)
	}

	jid, err := parseRecipient(msg.To)
	if err != nil {
		return "", err
	}

	switch strings.ToLower(strings.TrimSpace(msg.Type)) {
	case "", "text":
		return s.sendTextMessage(ctx, jid, msg)
	case "image":
		return s.sendImageMessage(ctx, jid, msg)
	case "document":
		return s.sendDocumentMessage(ctx, jid, msg)
	case "video":
		return s.sendVideoMessage(ctx, jid, msg)
	case "audio":
		return s.sendAudioMessage(ctx, jid, msg)
	case "location":
		return s.sendLocationMessage(ctx, jid, msg)
	default:
		return "", fmt.Errorf("tipe pesan tidak didukung: %s", msg.Type)
	}
}

func (s *Session) sendTextMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	waMsg := buildTextProto(msg.Text, msg.ReplyTo, msg.QuotedText)
	resp, err := s.client.SendMessage(ctx, jid, waMsg)
	if err != nil {
		return "", fmt.Errorf("send message: %w", err)
	}
	s.saveOutgoing(jid, "text", msg.Text, "", resp.ID)
	return resp.ID, nil
}

func (s *Session) sendImageMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	data, err := s.loadMediaBytes(ctx, "image", msg.ImageURL, msg.ImageB64, 16<<20)
	if err != nil {
		return "", err
	}
	uploaded, err := s.client.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return "", fmt.Errorf("upload image: %w", err)
	}

	caption := firstNonEmpty(msg.Caption, msg.Text)
	mime := firstNonEmpty(strings.TrimSpace(msg.MimeType), http.DetectContentType(data))
	imageMsg := &waProto.ImageMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String(mime),
		URL:           proto.String(uploaded.URL),
		DirectPath:    proto.String(uploaded.DirectPath),
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    proto.Uint64(uint64(len(data))),
	}
	if msg.ReplyTo != "" {
		imageMsg.ContextInfo = buildContextInfo(msg.ReplyTo, msg.QuotedText)
	}

	resp, err := s.client.SendMessage(ctx, jid, &waProto.Message{ImageMessage: imageMsg})
	if err != nil {
		return "", fmt.Errorf("send image: %w", err)
	}
	s.saveOutgoing(jid, "image", firstNonEmpty(caption, "[image]"), "", resp.ID)
	return resp.ID, nil
}

func (s *Session) sendDocumentMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	data, err := s.loadMediaBytes(ctx, "document", msg.DocumentURL, msg.DocumentB64, 64<<20)
	if err != nil {
		return "", err
	}
	fileName := firstNonEmpty(strings.TrimSpace(msg.FileName), "document.pdf")
	uploaded, err := s.client.Upload(ctx, data, whatsmeow.MediaDocument)
	if err != nil {
		return "", fmt.Errorf("upload document: %w", err)
	}

	mime := strings.TrimSpace(msg.MimeType)
	if mime == "" {
		mime = http.DetectContentType(data)
		if mime == "application/octet-stream" && strings.HasSuffix(strings.ToLower(fileName), ".pdf") {
			mime = "application/pdf"
		}
	}

	docMsg := &waProto.DocumentMessage{
		FileName:      proto.String(fileName),
		Title:         proto.String(strings.TrimSuffix(fileName, filepath.Ext(fileName))),
		Caption:       proto.String(msg.Caption),
		Mimetype:      proto.String(mime),
		URL:           proto.String(uploaded.URL),
		DirectPath:    proto.String(uploaded.DirectPath),
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    proto.Uint64(uint64(len(data))),
	}
	if msg.ReplyTo != "" {
		docMsg.ContextInfo = buildContextInfo(msg.ReplyTo, msg.QuotedText)
	}

	resp, err := s.client.SendMessage(ctx, jid, &waProto.Message{DocumentMessage: docMsg})
	if err != nil {
		return "", fmt.Errorf("send document: %w", err)
	}
	s.saveOutgoing(jid, "document", firstNonEmpty(msg.Caption, fileName), fileName, resp.ID)
	return resp.ID, nil
}

func (s *Session) sendVideoMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	data, err := s.loadMediaBytes(ctx, "video", msg.VideoURL, msg.VideoB64, 32<<20)
	if err != nil {
		return "", err
	}
	uploaded, err := s.client.Upload(ctx, data, whatsmeow.MediaVideo)
	if err != nil {
		return "", fmt.Errorf("upload video: %w", err)
	}

	caption := firstNonEmpty(msg.Caption, msg.Text)
	mime := firstNonEmpty(strings.TrimSpace(msg.MimeType), http.DetectContentType(data))
	if mime == "application/octet-stream" {
		mime = "video/mp4"
	}
	vidMsg := &waProto.VideoMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String(mime),
		URL:           proto.String(uploaded.URL),
		DirectPath:    proto.String(uploaded.DirectPath),
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    proto.Uint64(uint64(len(data))),
	}
	if msg.ReplyTo != "" {
		vidMsg.ContextInfo = buildContextInfo(msg.ReplyTo, msg.QuotedText)
	}

	resp, err := s.client.SendMessage(ctx, jid, &waProto.Message{VideoMessage: vidMsg})
	if err != nil {
		return "", fmt.Errorf("send video: %w", err)
	}
	s.saveOutgoing(jid, "video", firstNonEmpty(caption, "[video]"), "", resp.ID)
	return resp.ID, nil
}

func (s *Session) sendAudioMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	data, err := s.loadMediaBytes(ctx, "audio", msg.AudioURL, msg.AudioB64, 16<<20)
	if err != nil {
		return "", err
	}
	uploaded, err := s.client.Upload(ctx, data, whatsmeow.MediaAudio)
	if err != nil {
		return "", fmt.Errorf("upload audio: %w", err)
	}

	mime := strings.TrimSpace(msg.MimeType)
	if mime == "" {
		if msg.PTT {
			mime = "audio/ogg; codecs=opus"
		} else {
			mime = http.DetectContentType(data)
			if mime == "application/octet-stream" {
				mime = "audio/mpeg"
			}
		}
	}
	audMsg := &waProto.AudioMessage{
		Mimetype:      proto.String(mime),
		PTT:           proto.Bool(msg.PTT),
		URL:           proto.String(uploaded.URL),
		DirectPath:    proto.String(uploaded.DirectPath),
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    proto.Uint64(uint64(len(data))),
	}
	if msg.ReplyTo != "" {
		audMsg.ContextInfo = buildContextInfo(msg.ReplyTo, msg.QuotedText)
	}

	resp, err := s.client.SendMessage(ctx, jid, &waProto.Message{AudioMessage: audMsg})
	if err != nil {
		return "", fmt.Errorf("send audio: %w", err)
	}
	body := "[audio]"
	if msg.PTT {
		body = "[voice]"
	}
	s.saveOutgoing(jid, "audio", body, msg.FileName, resp.ID)
	return resp.ID, nil
}

func (s *Session) sendLocationMessage(ctx context.Context, jid types.JID, msg OutgoingMessage) (string, error) {
	if msg.Latitude == nil || msg.Longitude == nil {
		return "", fmt.Errorf("latitude dan longitude wajib untuk tipe location")
	}
	locMsg := &waProto.LocationMessage{
		DegreesLatitude:  proto.Float64(*msg.Latitude),
		DegreesLongitude: proto.Float64(*msg.Longitude),
		Name:             proto.String(msg.LocationName),
		Address:          proto.String(msg.LocationAddress),
	}
	if msg.ReplyTo != "" {
		locMsg.ContextInfo = buildContextInfo(msg.ReplyTo, msg.QuotedText)
	}

	resp, err := s.client.SendMessage(ctx, jid, &waProto.Message{LocationMessage: locMsg})
	if err != nil {
		return "", fmt.Errorf("send location: %w", err)
	}
	body := fmt.Sprintf("[location] %.6f, %.6f", *msg.Latitude, *msg.Longitude)
	if msg.LocationName != "" {
		body = fmt.Sprintf("[location] %s (%.6f, %.6f)", msg.LocationName, *msg.Latitude, *msg.Longitude)
	}
	s.saveOutgoing(jid, "location", body, "", resp.ID)
	return resp.ID, nil
}

func buildTextProto(text, replyTo, quotedText string) *waProto.Message {
	if replyTo != "" {
		return &waProto.Message{
			ExtendedTextMessage: &waProto.ExtendedTextMessage{
				Text:        proto.String(text),
				ContextInfo: buildContextInfo(replyTo, quotedText),
			},
		}
	}
	return &waProto.Message{Conversation: proto.String(text)}
}

func buildContextInfo(replyTo, quotedText string) *waProto.ContextInfo {
	ci := &waProto.ContextInfo{StanzaID: proto.String(replyTo)}
	if quotedText != "" {
		ci.QuotedMessage = &waProto.Message{Conversation: proto.String(quotedText)}
	}
	return ci
}

func (s *Session) loadMediaBytes(ctx context.Context, kind, mediaURL, b64 string, maxSize int64) ([]byte, error) {
	if b64 != "" {
		raw := b64
		if idx := strings.Index(raw, ","); idx >= 0 {
			raw = raw[idx+1:]
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("decode %s base64: %w", kind, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("%s kosong", kind)
		}
		if int64(len(data)) > maxSize {
			return nil, fmt.Errorf("ukuran %s melebihi batas %d MB", kind, maxSize>>20)
		}
		return data, nil
	}
	if mediaURL == "" {
		return nil, fmt.Errorf("%s_url atau %s_base64 wajib diisi", kind, kind)
	}
	if err := netguard.ValidateURL(mediaURL, s.manager.allowPrivateURLs); err != nil {
		return nil, fmt.Errorf("url %s ditolak: %w", kind, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mediaURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.manager.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", kind, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("fetch %s: HTTP %d", kind, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%s kosong", kind)
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("ukuran %s melebihi batas %d MB", kind, maxSize>>20)
	}
	return data, nil
}

func (s *Session) saveOutgoing(jid types.JID, msgType, body, filename, waMsgID string) {
	rec := &appstore.MessageRecord{
		ID:            uuid.New().String(),
		SessionID:     s.ID,
		Direction:     "out",
		RemoteJID:     jid.String(),
		Body:          body,
		WAMsgID:       waMsgID,
		Status:        "sent",
		MsgType:       msgType,
		MediaFilename: filename,
	}
	s.manager.dbAsync(func() {
		_ = s.manager.db.SaveMessage(context.Background(), rec)
	})
}

func parseRecipient(to string) (types.JID, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return types.JID{}, fmt.Errorf("nomor tujuan kosong")
	}

	if strings.Contains(to, "@") {
		return types.ParseJID(to)
	}

	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.TrimPrefix(to, "+"))

	if digits == "" {
		return types.JID{}, fmt.Errorf("nomor tidak valid: %s", to)
	}

	return types.NewJID(digits, types.DefaultUserServer), nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}