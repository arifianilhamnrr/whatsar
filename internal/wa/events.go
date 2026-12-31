package wa

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/whatsar/whatsar/internal/store"
)

func (s *Session) handleEvent(evt any) {
	switch v := evt.(type) {
	case *events.Connected:
		s.setStatus(StatusConnected)
		var phone, jid string
		if s.client.Store.ID != nil {
			phone = s.client.Store.ID.User
			jid = s.client.Store.ID.String()
			s.mu.Lock()
			s.phone = phone
			s.mu.Unlock()
			s.manager.dbAsync(func() {
				_ = s.manager.db.UpdateSessionPaired(context.Background(), s.ID, jid, phone, string(StatusConnected))
			})
		}
		log.Printf("[%s] connected", s.ID)
		s.manager.emitEvent(WebhookEvent{
			Event:     "session.connected",
			SessionID: s.ID,
			Data:      map[string]any{"phone": phone, "jid": jid, "status": string(StatusConnected)},
		})

	case *events.Disconnected:
		if s.status() != StatusStopped {
			s.setStatus(StatusReconnect)
			s.manager.dbAsync(func() {
				_ = s.manager.db.UpdateSessionStatus(context.Background(), s.ID, string(StatusReconnect))
			})
		}
		log.Printf("[%s] disconnected — auto-reconnect aktif", s.ID)
		s.manager.emitEvent(WebhookEvent{
			Event:     "session.disconnected",
			SessionID: s.ID,
			Data:      map[string]any{"reason": "disconnected", "status": string(s.status())},
		})

	case *events.LoggedOut:
		s.setStatus(StatusStopped)
		s.mu.Lock()
		s.phone = ""
		s.mu.Unlock()
		s.manager.dbAsync(func() {
			_ = s.manager.db.ClearSessionPairing(context.Background(), s.ID, string(StatusStopped))
		})
		log.Printf("[%s] logged out", s.ID)
		s.manager.emitEvent(WebhookEvent{
			Event:     "session.disconnected",
			SessionID: s.ID,
			Data:      map[string]any{"reason": "logged_out", "status": string(StatusStopped)},
		})

	case *events.Message:
		s.handleMessageEvent(v)

	case *events.Receipt:
		var status string
		switch v.Type {
		case events.ReceiptTypeDelivered:
			status = "delivered"
		case events.ReceiptTypeRead, events.ReceiptTypeReadSelf:
			status = "read"
		default:
			return
		}
		msgIDs := append([]string(nil), v.MessageIDs...)
		s.manager.dbAsync(func() {
			for _, waID := range msgIDs {
				_ = s.manager.db.UpdateMessageStatusByWAID(context.Background(), s.ID, waID, status)
			}
		})
		s.manager.emitEvent(WebhookEvent{
			Event:     "message.status",
			SessionID: s.ID,
			Data: map[string]any{
				"status":      status,
				"message_ids": msgIDs,
				"chat":        v.Chat.String(),
				"sender":      v.Sender.String(),
			},
		})
	}
}

type parsedIncoming struct {
	msgType         string
	body            string
	downloadable    whatsmeow.DownloadableMessage
	mimeType        string
	filename        string
	fileLen         uint64
	latitude        *float64
	longitude       *float64
	locationName    string
	locationAddress string
}

func (s *Session) handleMessageEvent(v *events.Message) {
	parsed, ok := parseIncomingMessage(v)
	if !ok {
		return
	}

	msgID := uuid.New().String()
	var mediaRec *store.MediaRecord
	if !v.Info.IsFromMe && parsed.downloadable != nil {
		mediaRec = s.downloadIncomingMedia(msgID, parsed)
	}

	direction := "in"
	status := "received"
	remoteJID := v.Info.Sender.String()
	if v.Info.IsFromMe {
		direction = "out"
		status = "sent"
		remoteJID = v.Info.Chat.String()
	}

	rec := &store.MessageRecord{
		ID:            msgID,
		SessionID:     s.ID,
		Direction:     direction,
		RemoteJID:     remoteJID,
		Body:          parsed.body,
		WAMsgID:       v.Info.ID,
		Status:        status,
		MsgType:       parsed.msgType,
		MediaMime:     parsed.mimeType,
		MediaFilename: parsed.filename,
	}
	if mediaRec != nil {
		rec.MediaID = mediaRec.ID
		rec.MediaMime = mediaRec.MimeType
		rec.MediaFilename = mediaRec.Filename
	}

	s.manager.dbAsync(func() {
		_ = s.manager.db.SaveMessage(context.Background(), rec)
	})

	if v.Info.IsFromMe {
		return
	}

	log.Printf("[%s] pesan masuk (%s) dari %s: %s", s.ID, parsed.msgType, v.Info.Sender.User, parsed.body)

	if s.manager.onMessage != nil {
		incoming := IncomingMessage{
			SessionID:       s.ID,
			From:            v.Info.Sender.String(),
			Chat:            v.Info.Chat.String(),
			Body:            parsed.body,
			MessageID:       v.Info.ID,
			Type:            parsed.msgType,
			IsGroup:         v.Info.IsGroup,
			MimeType:        rec.MediaMime,
			Filename:        rec.MediaFilename,
			Latitude:        parsed.latitude,
			Longitude:       parsed.longitude,
			LocationName:    parsed.locationName,
			LocationAddress: parsed.locationAddress,
		}
		if mediaRec != nil {
			incoming.MediaID = mediaRec.ID
			incoming.MediaURL = s.manager.mediaAPIURL(mediaRec.ID)
			incoming.SizeBytes = mediaRec.SizeBytes
		}
		s.manager.onMessage(incoming)
	}
}

func (s *Session) downloadIncomingMedia(msgID string, p parsedIncoming) *store.MediaRecord {
	maxBytes := s.manager.mediaMaxBytes()
	if maxBytes > 0 && p.fileLen > uint64(maxBytes) {
		log.Printf("[%s] skip media terlalu besar (%d bytes > %d bytes)", s.ID, p.fileLen, maxBytes)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	data, err := s.client.Download(ctx, p.downloadable)
	if err != nil {
		log.Printf("[%s] gagal download media masuk: %v", s.ID, err)
		return nil
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		log.Printf("[%s] skip media terlalu besar setelah download (%d bytes)", s.ID, len(data))
		return nil
	}
	rec, err := s.manager.saveIncomingMedia(ctx, s.ID, msgID, data, p.mimeType, p.filename)
	if err != nil {
		log.Printf("[%s] gagal simpan media masuk: %v", s.ID, err)
		return nil
	}
	return rec
}

func parseIncomingMessage(msg *events.Message) (parsedIncoming, bool) {
	if msg.Message == nil {
		return parsedIncoming{}, false
	}
	m := msg.Message
	if c := m.GetConversation(); c != "" {
		return parsedIncoming{msgType: "text", body: c}, true
	}
	if ext := m.GetExtendedTextMessage(); ext != nil && ext.GetText() != "" {
		return parsedIncoming{msgType: "text", body: ext.GetText()}, true
	}
	if img := m.GetImageMessage(); img != nil {
		body := strings.TrimSpace(img.GetCaption())
		if body == "" {
			body = "[image]"
		}
		return parsedIncoming{
			msgType:      "image",
			body:         body,
			downloadable: img,
			mimeType:     img.GetMimetype(),
			fileLen:      img.GetFileLength(),
		}, true
	}
	if vid := m.GetVideoMessage(); vid != nil {
		body := strings.TrimSpace(vid.GetCaption())
		if body == "" {
			body = "[video]"
		}
		return parsedIncoming{
			msgType:      "video",
			body:         body,
			downloadable: vid,
			mimeType:     vid.GetMimetype(),
			fileLen:      vid.GetFileLength(),
		}, true
	}
	if doc := m.GetDocumentMessage(); doc != nil {
		fname := strings.TrimSpace(doc.GetFileName())
		body := strings.TrimSpace(doc.GetCaption())
		if body == "" {
			if fname != "" {
				body = "[document] " + fname
			} else {
				body = "[document]"
			}
		}
		return parsedIncoming{
			msgType:      "document",
			body:         body,
			downloadable: doc,
			mimeType:     doc.GetMimetype(),
			filename:     fname,
			fileLen:      doc.GetFileLength(),
		}, true
	}
	if aud := m.GetAudioMessage(); aud != nil {
		body := "[audio]"
		if aud.GetPTT() {
			body = "[voice]"
		}
		return parsedIncoming{
			msgType:      "audio",
			body:         body,
			downloadable: aud,
			mimeType:     aud.GetMimetype(),
			fileLen:      aud.GetFileLength(),
		}, true
	}
	if stk := m.GetStickerMessage(); stk != nil {
		return parsedIncoming{
			msgType:      "sticker",
			body:         "[sticker]",
			downloadable: stk,
			mimeType:     stk.GetMimetype(),
			fileLen:      stk.GetFileLength(),
		}, true
	}
	if loc := m.GetLocationMessage(); loc != nil {
		lat := loc.GetDegreesLatitude()
		lng := loc.GetDegreesLongitude()
		name := strings.TrimSpace(loc.GetName())
		addr := strings.TrimSpace(loc.GetAddress())
		body := fmt.Sprintf("[location] %.6f, %.6f", lat, lng)
		if name != "" {
			body = fmt.Sprintf("[location] %s (%.6f, %.6f)", name, lat, lng)
		}
		return parsedIncoming{
			msgType:         "location",
			body:            body,
			latitude:        &lat,
			longitude:       &lng,
			locationName:    name,
			locationAddress: addr,
		}, true
	}
	return parsedIncoming{}, false
}