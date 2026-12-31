package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whatsar/whatsar/internal/store"
)

func TestRendererParsesAndRendersTemplates(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}

	pages := []string{"login.html", "dashboard", "session_new", "messages", "queue", "webhooks", "docs", "settings"}
	for _, p := range pages {
		rec := httptest.NewRecorder()
		r.Render(rec, p, map[string]any{
			"Title":     "Test",
			"ActiveNav": "dashboard",
			"CSRFToken": "tok-123",
			"BaseURL":   "http://localhost:8080",
			"RateLimit": 60,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("template %s failed: HTTP %d: %s", p, rec.Code, rec.Body.String())
		}
	}
}

func TestAuthHXRedirectAndMultiDeviceSessions(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	auth := NewPasswordStore(db, "secret123")
	tok1, err := auth.Login(ctx, "secret123", "Laptop", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	tok2, err := auth.Login(ctx, "secret123", "Phone", "127.0.0.2")
	if err != nil {
		t.Fatal(err)
	}

	// Both sessions must stay valid simultaneously.
	req1 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req1.AddCookie(&http.Cookie{Name: sessionCookie, Value: tok1})
	req2 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req2.AddCookie(&http.Cookie{Name: sessionCookie, Value: tok2})
	if !auth.ValidateSession(ctx, req1) || !auth.ValidateSession(ctx, req2) {
		t.Fatal("expected both multi-device sessions to be valid")
	}

	// Logging out session 1 invalidates only session 1.
	auth.Logout(ctx, req1)
	if auth.ValidateSession(ctx, req1) {
		t.Fatal("logged out session should be invalid")
	}
	if !auth.ValidateSession(ctx, req2) {
		t.Fatal("other device session should remain valid")
	}

	// HTMX unauthenticated request receives HX-Redirect instead of 303.
	mw := AuthMiddleware(auth)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	hxReq := httptest.NewRequest(http.MethodGet, "/admin/partials/dashboard", nil)
	hxReq.Header.Set("HX-Request", "true")
	hxRec := httptest.NewRecorder()
	mw.ServeHTTP(hxRec, hxReq)
	if hxRec.Code != http.StatusUnauthorized || hxRec.Header().Get("HX-Redirect") != "/admin/login" {
		t.Fatalf("expected 401 + HX-Redirect, got %d %q", hxRec.Code, hxRec.Header().Get("HX-Redirect"))
	}

	// HTTPS request sets Secure cookie flag.
	httpsReq := httptest.NewRequest(http.MethodPost, "/admin/login", nil)
	httpsReq.Header.Set("X-Forwarded-Proto", "https")
	secRec := httptest.NewRecorder()
	SetSession(secRec, httpsReq, tok2)
	cookies := secRec.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("expected Secure cookie for HTTPS request, got %+v", cookies)
	}
}

func TestCSRFMiddleware(t *testing.T) {
	h := CSRFMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// GET issues cookie.
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/admin/login", nil))
	var tok string
	for _, c := range getRec.Result().Cookies() {
		if c.Name == csrfCookie {
			tok = c.Value
		}
	}
	if tok == "" {
		t.Fatal("expected CSRF cookie on GET")
	}

	// POST without token is rejected with 403.
	badReq := httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	badReq.AddCookie(&http.Cookie{Name: csrfCookie, Value: tok})
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", badRec.Code)
	}

	// POST with matching X-CSRF-Token passes.
	okReq := httptest.NewRequest(http.MethodPost, "/admin/logout", strings.NewReader(""))
	okReq.AddCookie(&http.Cookie{Name: csrfCookie, Value: tok})
	okReq.Header.Set("X-CSRF-Token", tok)
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid CSRF token, got %d", okRec.Code)
	}
}

func TestMultiAPIKeyStore(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ks := NewAPIKeyStore(db, "legacy-env-api-key-123456")
	if !ks.Validate(ctx, "legacy-env-api-key-123456") {
		t.Fatal("expected legacy env API key to bootstrap and validate")
	}

	rec, raw, err := ks.Create(ctx, "laravel-app")
	if err != nil {
		t.Fatal(err)
	}
	if !ks.Validate(ctx, raw) {
		t.Fatal("expected newly generated API key to validate")
	}
	if err := ks.SetActive(ctx, rec.ID, false); err != nil {
		t.Fatal(err)
	}
	if ks.Validate(ctx, raw) {
		t.Fatal("disabled API key must not validate")
	}
}
