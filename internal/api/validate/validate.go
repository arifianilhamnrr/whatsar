package validate

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/whatsar/whatsar/internal/netguard"
)

const (
	MaxTextLen       = 4096
	MaxCaptionLen    = 1024
	MaxFilenameLen   = 255
	MaxURLLen        = 2048
	MaxSessionName   = 64
	MaxWebhookSecret = 128
	MaxPhonesBatch   = 50
	DefaultListLimit = 50
	MaxListLimit     = 200
)

var (
	phoneDigits = regexp.MustCompile(`^\+?[0-9]{8,15}$`)
	jidPattern  = regexp.MustCompile(`^[0-9-]+@(s\.whatsapp\.net|g\.us|lid)$`)
)

func SessionID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("session_id wajib diisi")
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("session_id harus UUID valid")
	}
	return nil
}

func UUID(id, field string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%s wajib diisi", field)
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("%s harus UUID valid", field)
	}
	return nil
}

func SessionName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if utf8.RuneCountInString(name) > MaxSessionName {
		return fmt.Errorf("nama session maks %d karakter", MaxSessionName)
	}
	return nil
}

func Recipient(to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return fmt.Errorf("nomor tujuan wajib diisi")
	}
	if strings.Contains(to, "@") {
		if !jidPattern.MatchString(to) {
			return fmt.Errorf("format JID tidak valid")
		}
		return nil
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.TrimPrefix(to, "+"))
	if !phoneDigits.MatchString(digits) {
		return fmt.Errorf("nomor harus 8-15 digit (format internasional 62xxx)")
	}
	return nil
}

func PairingPhone(phone string) error {
	phone = strings.TrimSpace(phone)
	if !phoneDigits.MatchString(phone) {
		return fmt.Errorf("nomor harus 8-15 digit dalam format internasional (contoh: 628123456789)")
	}
	digits := strings.TrimPrefix(phone, "+")
	if strings.HasPrefix(digits, "0") {
		return fmt.Errorf("gunakan kode negara, bukan awalan 0 (contoh: 628123456789)")
	}
	return nil
}

func PhonesBatch(phones []string) error {
	if len(phones) == 0 {
		return fmt.Errorf("phones wajib diisi minimal 1 nomor")
	}
	if len(phones) > MaxPhonesBatch {
		return fmt.Errorf("maksimal %d nomor per request", MaxPhonesBatch)
	}
	for _, p := range phones {
		if err := Recipient(p); err != nil {
			return fmt.Errorf("nomor %q tidak valid: %w", p, err)
		}
	}
	return nil
}

func MessageType(raw string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" {
		return "text", nil
	}
	switch t {
	case "text", "image", "document", "video", "audio", "location":
		return t, nil
	default:
		return "", fmt.Errorf("type tidak didukung: %s (text, image, document, video, audio, location)", raw)
	}
}

func Coordinates(lat, lng *float64) error {
	if lat == nil || lng == nil {
		return fmt.Errorf("latitude dan longitude wajib diisi untuk tipe location")
	}
	if math.IsNaN(*lat) || math.IsInf(*lat, 0) || *lat < -90 || *lat > 90 {
		return fmt.Errorf("latitude harus di antara -90 dan 90")
	}
	if math.IsNaN(*lng) || math.IsInf(*lng, 0) || *lng < -180 || *lng > 180 {
		return fmt.Errorf("longitude harus di antara -180 dan 180")
	}
	return nil
}

func Text(s string, required bool) error {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return fmt.Errorf("text wajib diisi")
	}
	if utf8.RuneCountInString(s) > MaxTextLen {
		return fmt.Errorf("text maks %d karakter", MaxTextLen)
	}
	return nil
}

func Caption(s string) error {
	if utf8.RuneCountInString(s) > MaxCaptionLen {
		return fmt.Errorf("caption maks %d karakter", MaxCaptionLen)
	}
	return nil
}

func Filename(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if utf8.RuneCountInString(s) > MaxFilenameLen {
		return fmt.Errorf("filename maks %d karakter", MaxFilenameLen)
	}
	if strings.ContainsAny(s, "/\\\x00") || strings.Contains(s, "..") {
		return fmt.Errorf("filename mengandung karakter tidak valid")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("filename mengandung karakter kontrol tidak valid")
		}
	}
	return nil
}

func HTTPURL(raw string) error {
	return HTTPURLWithPolicy(raw, true)
}

func HTTPURLWithPolicy(raw string, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("url wajib diisi")
	}
	if len(raw) > MaxURLLen {
		return fmt.Errorf("url terlalu panjang")
	}
	return netguard.ValidateURL(raw, allowPrivate)
}

func WebhookURL(raw string) error {
	return HTTPURL(raw)
}

func WebhookURLWithPolicy(raw string, allowPrivate bool) error {
	return HTTPURLWithPolicy(raw, allowPrivate)
}

var AllowedWebhookEvents = []string{
	"message.in",
	"message.status",
	"session.connected",
	"session.disconnected",
	"*",
}

func WebhookEvents(events []string) error {
	if len(events) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"message.in":           true,
		"message.status":       true,
		"session.connected":    true,
		"session.disconnected": true,
		"*":                    true,
	}
	for _, e := range events {
		if !allowed[e] {
			return fmt.Errorf("event tidak didukung: %s", e)
		}
	}
	return nil
}

func WebhookSecret(s string) error {
	if len(s) > MaxWebhookSecret {
		return fmt.Errorf("secret maks %d karakter", MaxWebhookSecret)
	}
	return nil
}

func Pagination(limit, offset int) (int, int, error) {
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		return 0, 0, fmt.Errorf("limit maks %d", MaxListLimit)
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset tidak boleh negatif")
	}
	return limit, offset, nil
}

func Base64Payload(s string, field string) error {
	if s == "" {
		return nil
	}
	if len(s) > 90<<20 {
		return fmt.Errorf("%s terlalu besar", field)
	}
	return nil
}
