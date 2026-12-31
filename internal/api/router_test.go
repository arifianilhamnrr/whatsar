package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/whatsar/whatsar/internal/admin"
	"github.com/whatsar/whatsar/internal/config"
	"github.com/whatsar/whatsar/internal/wa"
	"github.com/whatsar/whatsar/internal/webhook"
)

func TestRouterRootRedirectLoginLimitAndWebhookCRUD(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		Host:                 "127.0.0.1",
		Port:                 8080,
		DBPath:               filepath.Join(tmp, "whatsar.db"),
		APIKey:               "test-api-key-1234567890",
		AdminPassword:        "supersecret",
		MaxSessions:          2,
		LogLevel:             "error",
		RateLimitPerMin:      60,
		LoginRateLimitPerMin: 2,
		AllowPrivateURLs:     false,
	}

	mgr, err := wa.NewManager(wa.Options{
		DataDir:          tmp,
		AppDBPath:        cfg.DBPath,
		MaxSessions:      cfg.MaxSessions,
		LogLevel:         cfg.LogLevel,
		AllowPrivateURLs: cfg.AllowPrivateURLs,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	renderer, err := admin.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	disp := webhook.NewDispatcher(context.Background(), mgr)
	adminH := &admin.Handler{
		Cfg:        cfg,
		Mgr:        mgr,
		Dispatcher: disp,
		Render:     renderer,
		Auth:       admin.NewPasswordStore(mgr.AppDB(), cfg.AdminPassword),
		Keys:       admin.NewAPIKeyStore(mgr.AppDB(), cfg.APIKey),
	}
	router := NewRouter(cfg, mgr, adminH)

	// 1. Root redirects to /admin.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("expected 302 -> /admin, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// 2. Login rate limiter triggers 429 on 3rd POST.
	csrfGet := httptest.NewRecorder()
	router.ServeHTTP(csrfGet, httptest.NewRequest(http.MethodGet, "/admin/login", nil))
	csrfCookie := csrfGet.Result().Cookies()[0]
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/admin/login", bytes.NewBufferString("password=wrong"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", csrfCookie.Value)
		req.AddCookie(csrfCookie)
		req.RemoteAddr = "203.0.113.9:12345"
		r := httptest.NewRecorder()
		router.ServeHTTP(r, req)
		if i < 2 && r.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, r.Code)
		}
		if i == 2 && r.Code != http.StatusTooManyRequests {
			t.Fatalf("attempt 3: expected 429, got %d", r.Code)
		}
	}

	// 3. Webhook CRUD + SSRF rejection via API.
	ssrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewBufferString(`{"url":"http://127.0.0.1:9999/hook"}`))
	ssrfReq.Header.Set("X-API-Key", cfg.APIKey)
	ssrfRec := httptest.NewRecorder()
	router.ServeHTTP(ssrfRec, ssrfReq)
	if ssrfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected SSRF webhook URL rejected (400), got %d", ssrfRec.Code)
	}

	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewBufferString(`{"url":"https://example.com/hook","events":["message.in","message.status"]}`))
	createReq.Header.Set("X-API-Key", cfg.APIKey)
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(createRec.Body).Decode(&created)
	if created.Data.ID == "" {
		t.Fatal("expected webhook id")
	}

	// PATCH toggle active=false
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/webhooks/"+created.Data.ID, bytes.NewBufferString(`{"active":false}`))
	patchReq.Header.Set("X-API-Key", cfg.APIKey)
	patchRec := httptest.NewRecorder()
	router.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch webhook failed: %d %s", patchRec.Code, patchRec.Body.String())
	}

	// DELETE webhook
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/webhooks/"+created.Data.ID, nil)
	delReq.Header.Set("X-API-Key", cfg.APIKey)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete webhook failed: %d %s", delRec.Code, delRec.Body.String())
	}
}
