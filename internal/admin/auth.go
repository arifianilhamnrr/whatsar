package admin

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
)

const (
	sessionCookie = "whatsar_admin"
	csrfCookie    = "whatsar_csrf"
)

type csrfCtxKey struct{}

func AuthMiddleware(auth *PasswordStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if auth.ValidateSession(r.Context(), r) {
				next.ServeHTTP(w, r)
				return
			}
			// Prevent HTMX partial polling from rendering the login page inside a container.
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/admin/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		})
	}
}

// CSRFMiddleware enforces double-submit cookie CSRF protection on state-changing admin routes.
func CSRFMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ""
			if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 32 {
				token = c.Value
			} else {
				token, _ = newSessionToken()
				http.SetCookie(w, &http.Cookie{
					Name:     csrfCookie,
					Value:    token,
					Path:     "/admin",
					HttpOnly: false,
					Secure:   isHTTPS(r),
					SameSite: http.SameSiteLaxMode,
					MaxAge:   86400 * 7,
				})
			}

			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				provided := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
				if provided == "" {
					if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
						_ = r.ParseMultipartForm(40 << 20)
					} else {
						_ = r.ParseForm()
					}
					provided = strings.TrimSpace(r.FormValue("_csrf"))
				}
				if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
					http.Error(w, "CSRF token tidak valid, silakan muat ulang halaman.", http.StatusForbidden)
					return
				}
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), csrfCtxKey{}, token)))
		})
	}
}

func CSRFToken(r *http.Request) string {
	if v, ok := r.Context().Value(csrfCtxKey{}).(string); ok {
		return v
	}
	if c, err := r.Cookie(csrfCookie); err == nil {
		return c.Value
	}
	return ""
}

func SetSession(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/admin",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400 * 7,
	})
}

func ClearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/admin",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func sessionCookieValue(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func isHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]))
	return proto == "https"
}

func isAuthed(ctx context.Context, auth *PasswordStore, r *http.Request) bool {
	return auth.ValidateSession(ctx, r)
}