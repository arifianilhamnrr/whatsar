package admin

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/whatsar/whatsar/internal/api/validate"
	"github.com/whatsar/whatsar/internal/config"
	"github.com/whatsar/whatsar/internal/httputil"
	"github.com/whatsar/whatsar/internal/store"
	"github.com/whatsar/whatsar/internal/wa"
	"github.com/whatsar/whatsar/internal/webhook"
)

type Handler struct {
	Cfg        *config.Config
	Mgr        *wa.Manager
	Dispatcher *webhook.Dispatcher
	Render     *Renderer
	Auth       *PasswordStore
	Keys       *APIKeyStore
}

func (h *Handler) pageData(r *http.Request, active, title string, extra map[string]any) map[string]any {
	data := map[string]any{
		"Title":     title,
		"ActiveNav": active,
		"CSRFToken": CSRFToken(r),
	}
	for k, v := range extra {
		data[k] = v
	}
	return data
}

func (h *Handler) LoginPage(w http.ResponseWriter, r *http.Request) {
	if isAuthed(r.Context(), h.Auth, r) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	h.Render.Render(w, "login.html", map[string]any{"CSRFToken": CSRFToken(r)})
}

func (h *Handler) LoginRateLimited(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusTooManyRequests)
	h.Render.Render(w, "login.html", map[string]any{
		"CSRFToken": CSRFToken(r),
		"Error":     "Terlalu banyak percobaan login. Tunggu 1 menit lalu coba lagi.",
	})
}

func (h *Handler) LoginPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	token, err := h.Auth.Login(r.Context(), r.FormValue("password"), r.UserAgent(), ip)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		h.Render.Render(w, "login.html", map[string]any{
			"CSRFToken": CSRFToken(r),
			"Error":     "Password salah",
		})
		return
	}
	SetSession(w, r, token)
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	h.Auth.Logout(r.Context(), r)
	ClearSession(w, r)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	h.Render.Render(w, "dashboard", h.pageData(r, "dashboard", "Dashboard", nil))
}

func (h *Handler) DashboardPartial(w http.ResponseWriter, r *http.Request) {
	data, err := h.Mgr.GetDashboard(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.Render.Render(w, "partials/dashboard_content.html", data)
}

func (h *Handler) SessionsPartial(w http.ResponseWriter, r *http.Request) {
	data, _ := h.Mgr.GetDashboard(r.Context())
	h.Render.Render(w, "partials/sessions_table.html", data)
}

func (h *Handler) NewSessionPage(w http.ResponseWriter, r *http.Request) {
	h.Render.Render(w, "session_new", h.pageData(r, "sessions", "Session Baru", nil))
}

func (h *Handler) CreateSession(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	name := r.FormValue("name")
	method := r.FormValue("method")
	if method != "qr" && method != "phone" {
		h.Render.Render(w, "session_new", h.pageData(r, "sessions", "Session Baru", map[string]any{
			"Error": "Pilih metode pairing QR atau nomor telepon",
		}))
		return
	}
	sess, err := h.Mgr.CreateWithDevice(r.Context(), name, wa.DeviceProfile{
		Preset:  r.FormValue("device_preset"),
		Version: r.FormValue("device_version"),
	})
	if err != nil {
		h.Render.Render(w, "session_new", h.pageData(r, "sessions", "Session Baru", map[string]any{
			"Error": err.Error(),
		}))
		return
	}
	http.Redirect(w, r, "/admin/sessions/"+sess.ID+"/pair/"+method, http.StatusSeeOther)
}

func (h *Handler) PairQRPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.UseQR(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.Render.Render(w, "session_new", h.pageData(r, "sessions", "Scan QR", map[string]any{
		"SessionID": id,
	}))
}

func (h *Handler) PairPhonePage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	info, err := h.Mgr.GetSessionInfo(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if info.Connected {
		http.Redirect(w, r, "/admin/sessions/"+id, http.StatusSeeOther)
		return
	}
	h.Render.Render(w, "session_phone", h.pageData(r, "sessions", "Pairing Nomor Telepon", map[string]any{
		"SessionID": id,
		"Info":      info,
	}))
}

func (h *Handler) SessionDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	info, err := h.Mgr.GetSessionInfo(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	h.Render.Render(w, "session_detail", h.pageData(r, "sessions", info.Name, map[string]any{
		"Info": info,
	}))
}

func (h *Handler) SessionStatusCardPartial(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	info, err := h.Mgr.GetSessionInfo(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	h.Render.Render(w, "partials/session_status_cards.html", map[string]any{"Info": info})
}

func (h *Handler) QRPartial(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	qr, err := h.Mgr.GetQRInfo(r.Context(), id)
	if err != nil {
		h.Render.Render(w, "partials/qr_box.html", map[string]any{
			"SessionID": id,
			"Error":     err.Error(),
		})
		return
	}
	h.Render.Render(w, "partials/qr_box.html", map[string]any{
		"SessionID":   id,
		"Status":      qr.Status,
		"Code":        qr.Code,
		"ImageBase64": qr.ImageBase64,
	})
}

func (h *Handler) PairPhone(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = r.ParseForm()
	phone := r.FormValue("phone")
	if err := validate.PairingPhone(phone); err != nil {
		h.Render.Render(w, "partials/pair_code_box.html", map[string]any{"Error": err.Error()})
		return
	}

	code, err := h.Mgr.PairPhone(r.Context(), id, phone)
	if err != nil {
		h.Render.Render(w, "partials/pair_code_box.html", map[string]any{"Error": err.Error()})
		return
	}
	h.Render.Render(w, "partials/pair_code_box.html", map[string]any{
		"SessionID": id,
		"Phone":     strings.TrimPrefix(phone, "+"),
		"Code":      code,
	})
}

func (h *Handler) StatusPartial(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	info, err := h.Mgr.GetSessionInfo(r.Context(), id)
	if err != nil {
		h.Render.Render(w, "partials/status_box.html", map[string]any{"Error": err.Error()})
		return
	}
	h.Render.Render(w, "partials/status_box.html", map[string]any{
		"SessionID": id,
		"Status":    info.Status,
		"Connected": info.Connected,
		"Phone":     info.Phone,
	})
}

func (h *Handler) ReconnectSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := h.Mgr.Reconnect(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin/sessions/"+id, http.StatusSeeOther)
}

func (h *Handler) DisconnectSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.Disconnect(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin/sessions/"+id, http.StatusSeeOther)
}

func (h *Handler) LogoutSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.Logout(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin/sessions/"+id, http.StatusSeeOther)
}

func (h *Handler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.Delete(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) SendMessage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(40 << 20); err != nil {
			h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": "File terlalu besar atau form tidak valid"})
			return
		}
	} else {
		_ = r.ParseForm()
	}

	to := strings.TrimSpace(r.FormValue("to"))
	if err := validate.Recipient(to); err != nil {
		h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": err.Error()})
		return
	}
	msgType, err := validate.MessageType(r.FormValue("type"))
	if err != nil {
		h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": err.Error()})
		return
	}

	out := wa.OutgoingMessage{
		SessionID:  id,
		To:         to,
		Type:       msgType,
		Text:       r.FormValue("text"),
		Caption:    r.FormValue("caption"),
		FileName:   strings.TrimSpace(r.FormValue("filename")),
		ReplyTo:    strings.TrimSpace(r.FormValue("reply_to")),
		QuotedText: strings.TrimSpace(r.FormValue("quoted_text")),
		PTT:        r.FormValue("ptt") == "on" || r.FormValue("ptt") == "true",
		QueueRetry: r.FormValue("retry") == "on" || r.FormValue("retry") == "true",
	}

	mediaURL := strings.TrimSpace(r.FormValue("media_url"))
	uploadedB64, uploadedName, uploadedMime, uploadErr := readUploadedMedia(r, "media_file")
	if uploadErr != nil {
		h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": uploadErr.Error()})
		return
	}
	if out.FileName == "" && uploadedName != "" {
		out.FileName = uploadedName
	}
	if uploadedMime != "" {
		out.MimeType = uploadedMime
	}

	switch msgType {
	case "text":
		if err := validate.Text(out.Text, true); err != nil {
			h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": err.Error()})
			return
		}
	case "image":
		out.ImageURL, out.ImageB64 = mediaURL, uploadedB64
	case "document":
		out.DocumentURL, out.DocumentB64 = mediaURL, uploadedB64
	case "video":
		out.VideoURL, out.VideoB64 = mediaURL, uploadedB64
	case "audio":
		out.AudioURL, out.AudioB64 = mediaURL, uploadedB64
	case "location":
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(r.FormValue("latitude")), 64)
		lng, err2 := strconv.ParseFloat(strings.TrimSpace(r.FormValue("longitude")), 64)
		if err1 != nil || err2 != nil {
			h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": "Latitude dan longitude harus berupa angka valid"})
			return
		}
		if err := validate.Coordinates(&lat, &lng); err != nil {
			h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": err.Error()})
			return
		}
		out.Latitude, out.Longitude = &lat, &lng
		out.LocationName = strings.TrimSpace(r.FormValue("location_name"))
		out.LocationAddress = strings.TrimSpace(r.FormValue("location_address"))
	}

	res, err := h.Mgr.SendOutgoing(r.Context(), out)
	if err != nil {
		h.Render.Render(w, "partials/send_result.html", map[string]any{"Error": err.Error()})
		return
	}
	h.Render.Render(w, "partials/send_result.html", map[string]any{
		"MessageID": res.MessageID,
		"Queued":    res.Queued,
		"QueueID":   res.QueueID,
	})
}

func readUploadedMedia(r *http.Request, field string) (b64, name, mimeType string, err error) {
	if r.MultipartForm == nil {
		return "", "", "", nil
	}
	file, header, ferr := r.FormFile(field)
	if ferr == http.ErrMissingFile {
		return "", "", "", nil
	}
	if ferr != nil {
		return "", "", "", ferr
	}
	defer file.Close()
	data, rerr := io.ReadAll(io.LimitReader(file, (64<<20)+1))
	if rerr != nil {
		return "", "", "", rerr
	}
	if len(data) > 64<<20 {
		return "", "", "", fmt.Errorf("ukuran file melebihi batas 64 MB")
	}
	if len(data) == 0 {
		return "", "", "", fmt.Errorf("file upload kosong")
	}
	return base64.StdEncoding.EncodeToString(data), header.Filename, header.Header.Get("Content-Type"), nil
}

func (h *Handler) CheckNumbers(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = r.ParseForm()
	raw := r.FormValue("phones")
	parts := strings.FieldsFunc(raw, func(c rune) bool {
		return c == '\n' || c == '\r' || c == ',' || c == ';'
	})
	var phones []string
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			phones = append(phones, s)
		}
	}
	if err := validate.PhonesBatch(phones); err != nil {
		h.Render.Render(w, "partials/check_numbers_result.html", map[string]any{"Error": err.Error()})
		return
	}
	results, err := h.Mgr.CheckNumbers(r.Context(), id, phones)
	if err != nil {
		h.Render.Render(w, "partials/check_numbers_result.html", map[string]any{"Error": err.Error()})
		return
	}
	h.Render.Render(w, "partials/check_numbers_result.html", map[string]any{"Results": results})
}

func (h *Handler) GroupsPartial(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	groups, err := h.Mgr.ListGroups(r.Context(), id)
	if err != nil {
		h.Render.Render(w, "partials/groups_list.html", map[string]any{"Error": err.Error()})
		return
	}
	h.Render.Render(w, "partials/groups_list.html", map[string]any{"Groups": groups})
}

func (h *Handler) ServeMedia(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "media_id"); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rec, fullPath, err := h.Mgr.GetMedia(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if rec == nil {
		http.NotFound(w, r)
		return
	}
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	httputil.ServeMediaFile(w, r, rec, fullPath)
}

func (h *Handler) MessagesPage(w http.ResponseWriter, r *http.Request) {
	sessions, _ := h.Mgr.ListSessionInfos(r.Context())
	h.Render.Render(w, "messages", h.pageData(r, "messages", "Log Pesan", map[string]any{
		"Sessions": sessions,
	}))
}

func (h *Handler) MessagesPartial(w http.ResponseWriter, r *http.Request) {
	const pageSize = 30
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	filter := store.MessageFilter{
		SessionID: strings.TrimSpace(r.URL.Query().Get("session_id")),
		Direction: strings.TrimSpace(r.URL.Query().Get("direction")),
		MsgType:   strings.TrimSpace(r.URL.Query().Get("type")),
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Search:    strings.TrimSpace(r.URL.Query().Get("q")),
		Limit:     pageSize,
		Offset:    (page - 1) * pageSize,
	}

	msgs, total, err := h.Mgr.QueryMessages(r.Context(), filter)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}

	h.Render.Render(w, "partials/messages_table.html", map[string]any{
		"Messages":    msgs,
		"Total":       total,
		"Page":        page,
		"TotalPages":  totalPages,
		"HasPrev":     page > 1,
		"HasNext":     page < totalPages,
		"Filter":      filter,
		"HideSession": r.URL.Query().Get("compact") == "1",
	})
}

func (h *Handler) QueuePage(w http.ResponseWriter, r *http.Request) {
	h.Render.Render(w, "queue", h.pageData(r, "queue", "Antrian Retry", nil))
}

func (h *Handler) QueuePartial(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	items, total, err := h.Mgr.ListQueue(r.Context(), status, 100, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.Render.Render(w, "partials/queue_table.html", map[string]any{
		"Items":  items,
		"Total":  total,
		"Status": status,
	})
}

func (h *Handler) RetryQueueItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.RetryQueueNow(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.QueuePartial(w, r)
}

func (h *Handler) DeleteQueueItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.DeleteQueueItem(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) WebhooksPage(w http.ResponseWriter, r *http.Request) {
	sessions, _ := h.Mgr.ListSessionInfos(r.Context())
	hooks, _ := h.Mgr.ListAllWebhooks(r.Context(), "")
	h.Render.Render(w, "webhooks", h.pageData(r, "webhooks", "Webhook", map[string]any{
		"Sessions":      sessions,
		"Webhooks":      hooks,
		"AllowedEvents": validate.AllowedWebhookEvents,
		"AllowPrivate":  h.Mgr.AllowPrivateURLs(),
	}))
}

func (h *Handler) WebhooksPartial(w http.ResponseWriter, r *http.Request) {
	hooks, err := h.Mgr.ListAllWebhooks(r.Context(), "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.Render.Render(w, "partials/webhooks_list.html", map[string]any{"Webhooks": hooks})
}

func (h *Handler) CreateWebhook(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	urlStr := strings.TrimSpace(r.FormValue("url"))
	sessionID := strings.TrimSpace(r.FormValue("session_id"))
	secret := strings.TrimSpace(r.FormValue("secret"))
	events := r.Form["events"]
	if len(events) == 0 {
		events = []string{"message.in"}
	}

	renderErr := func(msg string) {
		sessions, _ := h.Mgr.ListSessionInfos(r.Context())
		hooks, _ := h.Mgr.ListAllWebhooks(r.Context(), "")
		h.Render.Render(w, "webhooks", h.pageData(r, "webhooks", "Webhook", map[string]any{
			"Sessions":      sessions,
			"Webhooks":      hooks,
			"AllowedEvents": validate.AllowedWebhookEvents,
			"AllowPrivate":  h.Mgr.AllowPrivateURLs(),
			"Error":         msg,
		}))
	}

	if err := validate.WebhookURLWithPolicy(urlStr, h.Mgr.AllowPrivateURLs()); err != nil {
		renderErr(err.Error())
		return
	}
	if sessionID != "" {
		if err := validate.SessionID(sessionID); err != nil {
			renderErr(err.Error())
			return
		}
	}
	if err := validate.WebhookEvents(events); err != nil {
		renderErr(err.Error())
		return
	}
	if err := validate.WebhookSecret(secret); err != nil {
		renderErr(err.Error())
		return
	}

	wh := &store.WebhookRecord{
		ID:        uuid.New().String(),
		SessionID: sessionID,
		URL:       urlStr,
		Events:    events,
		Secret:    secret,
		Active:    true,
	}
	if err := h.Mgr.RegisterWebhook(r.Context(), wh); err != nil {
		renderErr(err.Error())
		return
	}
	http.Redirect(w, r, "/admin/webhooks", http.StatusSeeOther)
}

func (h *Handler) ToggleWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wh, err := h.Mgr.GetWebhook(r.Context(), id)
	if err != nil || wh == nil {
		http.Error(w, "Webhook tidak ditemukan", http.StatusNotFound)
		return
	}
	wh.Active = !wh.Active
	if err := h.Mgr.UpdateWebhook(r.Context(), wh); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.WebhooksPartial(w, r)
}

func (h *Handler) TestWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wh, err := h.Mgr.GetWebhook(r.Context(), id)
	if err != nil || wh == nil {
		h.Render.Render(w, "partials/webhook_test_result.html", map[string]any{"Error": "Webhook tidak ditemukan"})
		return
	}
	res := h.Dispatcher.Test(r.Context(), wh)
	h.Render.Render(w, "partials/webhook_test_result.html", map[string]any{
		"WebhookID": id,
		"Result":    res,
	})
}

func (h *Handler) DeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Mgr.DeleteWebhook(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) DocsPage(w http.ResponseWriter, r *http.Request) {
	h.Render.Render(w, "docs", h.pageData(r, "docs", "Dokumentasi API", map[string]any{
		"BaseURL":           httputil.BaseURL(r, h.Cfg.PublicURL),
		"PublicURLOverride": h.Cfg.PublicURL != "",
		"RateLimit":         h.Cfg.RateLimitPerMin,
	}))
}

func (h *Handler) SettingsPage(w http.ResponseWriter, r *http.Request) {
	h.Render.Render(w, "settings", h.settingsData(r, nil))
}

func (h *Handler) settingsData(r *http.Request, extra map[string]any) map[string]any {
	ctx := r.Context()
	keys, _ := h.Keys.List(ctx)
	adminSessions, _ := h.Auth.ListSessions(ctx)
	base := map[string]any{
		"APIKeys":           keys,
		"AdminSessionCount": len(adminSessions),
		"AllowPrivateURLs":  h.Cfg.AllowPrivateURLs,
		"MediaMaxMB":        h.Cfg.MediaMaxMB,
		"MediaRetention":    h.Cfg.MediaRetentionDays,
	}
	for k, v := range extra {
		base[k] = v
	}
	return h.pageData(r, "settings", "Pengaturan", base)
}

func (h *Handler) ChangePasswordPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	token, err := h.Auth.ChangePassword(
		r.Context(),
		r.FormValue("current_password"),
		r.FormValue("new_password"),
		r.FormValue("confirm_password"),
		r.UserAgent(),
		ip,
	)
	if err != nil {
		h.Render.Render(w, "settings", h.settingsData(r, map[string]any{"Error": err.Error()}))
		return
	}
	SetSession(w, r, token)
	h.Render.Render(w, "settings", h.settingsData(r, map[string]any{
		"Success": "Password berhasil diubah dan sesi perangkat lain telah dikeluarkan.",
	}))
}

func (h *Handler) LogoutOtherSessionsPost(w http.ResponseWriter, r *http.Request) {
	if err := h.Auth.LogoutOthers(r.Context(), r); err != nil {
		h.Render.Render(w, "settings", h.settingsData(r, map[string]any{"Error": err.Error()}))
		return
	}
	h.Render.Render(w, "settings", h.settingsData(r, map[string]any{
		"Success": "Semua sesi perangkat lain berhasil dikeluarkan.",
	}))
}

func (h *Handler) CreateAPIKeyPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	label := r.FormValue("label")
	_, raw, err := h.Keys.Create(r.Context(), label)
	if err != nil {
		h.Render.Render(w, "settings", h.settingsData(r, map[string]any{"APIKeyError": err.Error()}))
		return
	}
	h.Render.Render(w, "settings", h.settingsData(r, map[string]any{
		"APIKeySuccess": "API key baru berhasil dibuat. Salin sekarang — tidak ditampilkan lagi setelah refresh.",
		"NewAPIKey":     raw,
	}))
}

func (h *Handler) CreateCustomAPIKeyPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if _, err := h.Keys.CreateCustom(r.Context(), r.FormValue("label"), r.FormValue("api_key")); err != nil {
		h.Render.Render(w, "settings", h.settingsData(r, map[string]any{"APIKeyError": err.Error()}))
		return
	}
	h.Render.Render(w, "settings", h.settingsData(r, map[string]any{
		"APIKeySuccess": "API key manual berhasil ditambahkan.",
	}))
}

func (h *Handler) ToggleAPIKeyPost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = r.ParseForm()
	active := r.FormValue("active") == "1" || r.FormValue("active") == "true"
	if err := h.Keys.SetActive(r.Context(), id, active); err != nil {
		h.Render.Render(w, "settings", h.settingsData(r, map[string]any{"APIKeyError": err.Error()}))
		return
	}
	http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
}

func (h *Handler) DeleteAPIKeyPost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Keys.Delete(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
}

// Keep unused import check happy if needed.
var _ context.Context
