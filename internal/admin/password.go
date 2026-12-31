package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	appstore "github.com/whatsar/whatsar/internal/store"
)

const (
	minPasswordLen = 6
	sessionTTL     = 7 * 24 * time.Hour
)

var (
	ErrWrongPassword    = errors.New("password lama salah")
	ErrPasswordMismatch = errors.New("konfirmasi password tidak cocok")
	ErrPasswordTooShort = errors.New("password minimal 6 karakter")
)

type PasswordStore struct {
	db          *appstore.DB
	envPassword string
}

func NewPasswordStore(db *appstore.DB, envPassword string) *PasswordStore {
	return &PasswordStore{db: db, envPassword: envPassword}
}

func (p *PasswordStore) Verify(ctx context.Context, password string) bool {
	hash, err := p.db.GetSetting(ctx, appstore.SettingAdminPasswordHash)
	if err != nil || hash == "" {
		return subtle.ConstantTimeCompare([]byte(password), []byte(p.envPassword)) == 1
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (p *PasswordStore) ValidateSession(ctx context.Context, r *http.Request) bool {
	token := sessionCookieValue(r)
	if token == "" {
		return false
	}
	rec, err := p.db.GetAdminSession(ctx, hashSecret(token))
	return err == nil && rec != nil
}

func (p *PasswordStore) Login(ctx context.Context, password, userAgent, ip string) (string, error) {
	if !p.Verify(ctx, password) {
		return "", ErrWrongPassword
	}
	if err := p.ensureHash(ctx, password); err != nil {
		return "", err
	}
	_ = p.db.PruneExpiredAdminSessions(ctx)
	return p.createSession(ctx, userAgent, ip)
}

func (p *PasswordStore) Logout(ctx context.Context, r *http.Request) {
	if token := sessionCookieValue(r); token != "" {
		_ = p.db.DeleteAdminSession(ctx, hashSecret(token))
	}
}

func (p *PasswordStore) LogoutOthers(ctx context.Context, r *http.Request) error {
	keep := ""
	if token := sessionCookieValue(r); token != "" {
		keep = hashSecret(token)
	}
	return p.db.DeleteOtherAdminSessions(ctx, keep)
}

func (p *PasswordStore) ListSessions(ctx context.Context) ([]*appstore.AdminSessionRecord, error) {
	return p.db.ListAdminSessions(ctx)
}

func (p *PasswordStore) ChangePassword(ctx context.Context, current, newPassword, confirm, userAgent, ip string) (string, error) {
	if !p.Verify(ctx, current) {
		return "", ErrWrongPassword
	}
	if newPassword != confirm {
		return "", ErrPasswordMismatch
	}
	if len(newPassword) < minPasswordLen {
		return "", ErrPasswordTooShort
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	if err := p.db.SetSetting(ctx, appstore.SettingAdminPasswordHash, string(hash)); err != nil {
		return "", err
	}
	token, err := p.createSession(ctx, userAgent, ip)
	if err != nil {
		return "", err
	}
	// Invalidate all other device sessions after password change.
	_ = p.db.DeleteOtherAdminSessions(ctx, hashSecret(token))
	return token, nil
}

func (p *PasswordStore) createSession(ctx context.Context, userAgent, ip string) (string, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	if len(userAgent) > 200 {
		userAgent = userAgent[:200]
	}
	err = p.db.CreateAdminSession(ctx, &appstore.AdminSessionRecord{
		TokenHash: hashSecret(token),
		UserAgent: userAgent,
		IP:        ip,
		ExpiresAt: time.Now().UTC().Add(sessionTTL),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (p *PasswordStore) ensureHash(ctx context.Context, password string) error {
	existing, err := p.db.GetSetting(ctx, appstore.SettingAdminPasswordHash)
	if err != nil {
		return err
	}
	if existing != "" {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return p.db.SetSetting(ctx, appstore.SettingAdminPasswordHash, string(hash))
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}