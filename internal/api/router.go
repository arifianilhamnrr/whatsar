package api

import (
	"io/fs"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/whatsar/whatsar/internal/admin"
	"github.com/whatsar/whatsar/internal/api/handler"
	"github.com/whatsar/whatsar/internal/api/middleware"
	"github.com/whatsar/whatsar/internal/config"
	"github.com/whatsar/whatsar/internal/wa"
	"github.com/whatsar/whatsar/web"
)

func NewRouter(cfg *config.Config, mgr *wa.Manager, adminH *admin.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RealIP)
	r.Use(chimw.Recoverer)
	r.Use(middleware.Logger)

	// Redirect root to Admin UI
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin", http.StatusFound)
	})

	health := &handler.Health{Manager: mgr}
	r.Get("/health", health.ServeHTTP)

	sessH := &handler.Session{Manager: mgr}
	msgH := &handler.Message{Manager: mgr}
	whH := &handler.Webhook{Manager: mgr, Dispatcher: adminH.Dispatcher}
	mediaH := &handler.Media{Manager: mgr}
	queueH := &handler.Queue{Manager: mgr}

	limit := cfg.RateLimitPerMin
	if limit <= 0 {
		limit = 60
	}
	loginLimit := cfg.LoginRateLimitPerMin
	if loginLimit <= 0 {
		loginLimit = 10
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(chimw.RequestSize(72 << 20))
		r.Use(middleware.APIKeyAuth(adminH.Keys))
		r.Use(middleware.RateLimit(limit))

		r.Post("/sessions", sessH.Create)
		r.Get("/sessions", sessH.List)
		r.Get("/sessions/{id}", sessH.Get)
		r.Delete("/sessions/{id}", sessH.Delete)
		r.Post("/sessions/{id}/reconnect", sessH.Reconnect)
		r.Post("/sessions/{id}/disconnect", sessH.Disconnect)
		r.Post("/sessions/{id}/logout", sessH.Logout)
		r.Get("/sessions/{id}/pair/qr", sessH.QR)
		r.Get("/sessions/{id}/qr", sessH.QR)
		r.Post("/sessions/{id}/pair/phone", sessH.PairPhone)
		r.Get("/sessions/{id}/status", sessH.Status)
		r.Post("/sessions/{id}/check-numbers", sessH.CheckNumbers)
		r.Get("/sessions/{id}/groups", sessH.Groups)

		r.Post("/messages/send", msgH.Send)
		r.Get("/messages", msgH.List)

		r.Get("/media/{id}", mediaH.Get)

		r.Get("/queue", queueH.List)
		r.Post("/queue/{id}/retry", queueH.Retry)
		r.Delete("/queue/{id}", queueH.Delete)

		r.Get("/webhooks", whH.List)
		r.Post("/webhooks", whH.Register)
		r.Patch("/webhooks/{id}", whH.Update)
		r.Delete("/webhooks/{id}", whH.Delete)
		r.Post("/webhooks/{id}/test", whH.Test)
	})

	// Embedded static assets (Tailwind app.css, HTMX, admin.js)
	staticFS, _ := fs.Sub(web.Static, "static")
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	// Admin UI (CSRF protected across login and authenticated routes)
	r.Route("/admin", func(r chi.Router) {
		r.Use(admin.CSRFMiddleware())

		r.Get("/login", adminH.LoginPage)
		r.With(middleware.RateLimitIP(loginLimit, adminH.LoginRateLimited)).Post("/login", adminH.LoginPost)

		r.Group(func(r chi.Router) {
			r.Use(admin.AuthMiddleware(adminH.Auth))

			r.Post("/logout", adminH.Logout)
			r.Get("/", adminH.Dashboard)
			r.Get("/partials/dashboard", adminH.DashboardPartial)
			r.Get("/partials/sessions", adminH.SessionsPartial)

			r.Get("/sessions/new", adminH.NewSessionPage)
			r.Post("/sessions", adminH.CreateSession)
			r.Get("/sessions/{id}", adminH.SessionDetail)
			r.Get("/sessions/{id}/cards-partial", adminH.SessionStatusCardPartial)
			r.Get("/sessions/{id}/pair/qr", adminH.PairQRPage)
			r.Get("/sessions/{id}/pair/phone", adminH.PairPhonePage)
			r.Get("/sessions/{id}/qr-partial", adminH.QRPartial)
			r.Post("/sessions/{id}/pair/phone", adminH.PairPhone)
			r.Get("/sessions/{id}/status-partial", adminH.StatusPartial)
			r.Post("/sessions/{id}/reconnect", adminH.ReconnectSession)
			r.Post("/sessions/{id}/disconnect", adminH.DisconnectSession)
			r.Post("/sessions/{id}/logout", adminH.LogoutSession)
			r.Delete("/sessions/{id}", adminH.DeleteSession)
			r.Post("/sessions/{id}/send", adminH.SendMessage)
			r.Post("/sessions/{id}/check-numbers", adminH.CheckNumbers)
			r.Get("/sessions/{id}/groups-partial", adminH.GroupsPartial)

			r.Get("/media/{id}", adminH.ServeMedia)

			r.Get("/messages", adminH.MessagesPage)
			r.Get("/partials/messages", adminH.MessagesPartial)

			r.Get("/queue", adminH.QueuePage)
			r.Get("/partials/queue", adminH.QueuePartial)
			r.Post("/queue/{id}/retry", adminH.RetryQueueItem)
			r.Delete("/queue/{id}", adminH.DeleteQueueItem)

			r.Get("/webhooks", adminH.WebhooksPage)
			r.Get("/partials/webhooks", adminH.WebhooksPartial)
			r.Post("/webhooks", adminH.CreateWebhook)
			r.Post("/webhooks/{id}/toggle", adminH.ToggleWebhook)
			r.Post("/webhooks/{id}/test", adminH.TestWebhook)
			r.Delete("/webhooks/{id}", adminH.DeleteWebhook)

			r.Get("/docs", adminH.DocsPage)

			r.Get("/settings", adminH.SettingsPage)
			r.Post("/settings/password", adminH.ChangePasswordPost)
			r.Post("/settings/sessions/logout-others", adminH.LogoutOtherSessionsPost)
			r.Post("/settings/api-keys", adminH.CreateAPIKeyPost)
			r.Post("/settings/api-keys/custom", adminH.CreateCustomAPIKeyPost)
			r.Post("/settings/api-keys/{id}/toggle", adminH.ToggleAPIKeyPost)
			r.Delete("/settings/api-keys/{id}", adminH.DeleteAPIKeyPost)
		})
	})

	return r
}
