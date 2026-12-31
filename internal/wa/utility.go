package wa

import (
	"context"
	"fmt"
	"strings"
)

func (m *Manager) CheckNumbers(ctx context.Context, sessionID string, phones []string) ([]NumberCheckResult, error) {
	sess, err := m.Get(sessionID)
	if err != nil {
		return nil, err
	}
	if !sess.IsConnected() {
		return nil, fmt.Errorf("session %s tidak terkoneksi", sessionID)
	}

	normalized := make([]string, 0, len(phones))
	for _, p := range phones {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, strings.TrimSpace(p))
		if digits != "" {
			normalized = append(normalized, "+"+digits)
		}
	}
	if len(normalized) == 0 {
		return []NumberCheckResult{}, nil
	}

	resp, err := sess.client.IsOnWhatsApp(ctx, normalized)
	if err != nil {
		return nil, fmt.Errorf("cek nomor whatsapp: %w", err)
	}

	out := make([]NumberCheckResult, 0, len(resp))
	for _, item := range resp {
		res := NumberCheckResult{
			Query:      strings.TrimPrefix(item.Query, "+"),
			Registered: item.IsIn,
		}
		if item.IsIn && !item.JID.IsEmpty() {
			res.JID = item.JID.String()
		}
		out = append(out, res)
	}
	return out, nil
}

func (m *Manager) ListGroups(ctx context.Context, sessionID string) ([]GroupSummary, error) {
	sess, err := m.Get(sessionID)
	if err != nil {
		return nil, err
	}
	if !sess.IsConnected() {
		return nil, fmt.Errorf("session %s tidak terkoneksi", sessionID)
	}

	groups, err := sess.client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("ambil daftar grup: %w", err)
	}

	out := make([]GroupSummary, 0, len(groups))
	for _, g := range groups {
		if g == nil {
			continue
		}
		out = append(out, GroupSummary{
			JID:              g.JID.String(),
			Name:             g.Name,
			Topic:            g.Topic,
			ParticipantCount: len(g.Participants),
			IsAnnounce:       g.IsAnnounce,
			IsLocked:         g.IsLocked,
		})
	}
	return out, nil
}
