package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	appstore "github.com/whatsar/whatsar/internal/store"
)

const minAPIKeyLen = 16

var ErrAPIKeyTooShort = errors.New("API key minimal 16 karakter")

type APIKeyStore struct {
	db     *appstore.DB
	envKey string
	mu     sync.Mutex
	booted bool
}

func NewAPIKeyStore(db *appstore.DB, envKey string) *APIKeyStore {
	return &APIKeyStore{db: db, envKey: strings.TrimSpace(envKey)}
}

func (k *APIKeyStore) ensureBootstrap(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.booted {
		return nil
	}

	count, err := k.db.CountAPIKeys(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		// Migrate legacy single key from settings table, or fallback to WHATSAR_API_KEY.
		legacy, _ := k.db.GetSetting(ctx, appstore.SettingAPIKey)
		seed := strings.TrimSpace(legacy)
		if seed == "" {
			seed = k.envKey
		}
		if seed != "" {
			rec := &appstore.APIKeyRecord{
				ID:      uuid.New().String(),
				Label:   "Default Key",
				Prefix:  maskKey(seed),
				KeyHash: hashSecret(seed),
				Active:  true,
			}
			if err := k.db.CreateAPIKey(ctx, rec); err != nil {
				return err
			}
		}
	}
	k.booted = true
	return nil
}

func (k *APIKeyStore) Validate(ctx context.Context, rawKey string) bool {
	_, ok := k.ValidateKey(ctx, rawKey)
	return ok
}

func (k *APIKeyStore) ValidateKey(ctx context.Context, rawKey string) (string, bool) {
	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" {
		return "", false
	}
	if err := k.ensureBootstrap(ctx); err != nil {
		return "", false
	}
	rec, err := k.db.GetAPIKeyByHash(ctx, hashSecret(rawKey))
	if err != nil || rec == nil {
		return "", false
	}
	go func(id string) {
		_ = k.db.TouchAPIKey(context.Background(), id)
	}(rec.ID)
	return rec.ID, true
}

func (k *APIKeyStore) List(ctx context.Context) ([]*appstore.APIKeyRecord, error) {
	if err := k.ensureBootstrap(ctx); err != nil {
		return nil, err
	}
	return k.db.ListAPIKeys(ctx)
}

func (k *APIKeyStore) Create(ctx context.Context, label string) (*appstore.APIKeyRecord, string, error) {
	if err := k.ensureBootstrap(ctx); err != nil {
		return nil, "", err
	}
	raw, err := generateAPIKey()
	if err != nil {
		return nil, "", err
	}
	rec, err := k.createRecord(ctx, label, raw)
	return rec, raw, err
}

func (k *APIKeyStore) CreateCustom(ctx context.Context, label, rawKey string) (*appstore.APIKeyRecord, error) {
	if err := k.ensureBootstrap(ctx); err != nil {
		return nil, err
	}
	rawKey = strings.TrimSpace(rawKey)
	if len(rawKey) < minAPIKeyLen {
		return nil, ErrAPIKeyTooShort
	}
	return k.createRecord(ctx, label, rawKey)
}

func (k *APIKeyStore) createRecord(ctx context.Context, label, rawKey string) (*appstore.APIKeyRecord, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "API Key"
	}
	if len(label) > 64 {
		label = label[:64]
	}
	rec := &appstore.APIKeyRecord{
		ID:      uuid.New().String(),
		Label:   label,
		Prefix:  maskKey(rawKey),
		KeyHash: hashSecret(rawKey),
		Active:  true,
	}
	if err := k.db.CreateAPIKey(ctx, rec); err != nil {
		return nil, fmt.Errorf("simpan API key (pastikan key belum pernah dipakai): %w", err)
	}
	return rec, nil
}

func (k *APIKeyStore) SetActive(ctx context.Context, id string, active bool) error {
	return k.db.SetAPIKeyActive(ctx, id, active)
}

func (k *APIKeyStore) Delete(ctx context.Context, id string) error {
	return k.db.DeleteAPIKey(ctx, id)
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func maskKey(key string) string {
	if key == "" {
		return "—"
	}
	if len(key) <= 12 {
		return key[:min(4, len(key))] + "••••"
	}
	return key[:8] + "••••" + key[len(key)-4:]
}

func generateAPIKey() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate api key: %w", err)
	}
	return "wsk_" + hex.EncodeToString(b), nil
}