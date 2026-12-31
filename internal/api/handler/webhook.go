package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/whatsar/whatsar/internal/api/validate"
	"github.com/whatsar/whatsar/internal/httputil"
	"github.com/whatsar/whatsar/internal/store"
	"github.com/whatsar/whatsar/internal/wa"
	"github.com/whatsar/whatsar/internal/webhook"
)

type Webhook struct {
	Manager    *wa.Manager
	Dispatcher *webhook.Dispatcher
}

type registerWebhookReq struct {
	URL       string   `json:"url"`
	SessionID string   `json:"session_id"`
	Events    []string `json:"events"`
	Secret    string   `json:"secret"`
	Active    *bool    `json:"active"`
}

type updateWebhookReq struct {
	URL       *string  `json:"url"`
	SessionID *string  `json:"session_id"`
	Events    []string `json:"events"`
	Secret    *string  `json:"secret"`
	Active    *bool    `json:"active"`
}

func (h *Webhook) List(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID != "" {
		if err := validate.SessionID(sessionID); err != nil {
			httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
	}
	list, err := h.Manager.ListAllWebhooks(r.Context(), sessionID)
	if err != nil {
		httputil.Error(w, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*store.WebhookRecord{}
	}
	httputil.JSON(w, http.StatusOK, list)
}

func (h *Webhook) Register(w http.ResponseWriter, r *http.Request) {
	var req registerWebhookReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.Error(w, http.StatusBadRequest, "INVALID_JSON", "Body tidak valid")
		return
	}
	if err := validate.WebhookURLWithPolicy(req.URL, h.Manager.AllowPrivateURLs()); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if req.SessionID != "" {
		if err := validate.SessionID(req.SessionID); err != nil {
			httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
	}
	if len(req.Events) == 0 {
		req.Events = []string{"message.in"}
	}
	if err := validate.WebhookEvents(req.Events); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := validate.WebhookSecret(req.Secret); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	active := true
	if req.Active != nil {
		active = *req.Active
	}
	wh := &store.WebhookRecord{
		ID:        uuid.New().String(),
		SessionID: req.SessionID,
		URL:       req.URL,
		Events:    req.Events,
		Secret:    req.Secret,
		Active:    active,
	}

	if err := h.Manager.RegisterWebhook(r.Context(), wh); err != nil {
		httputil.Error(w, http.StatusBadRequest, "REGISTER_FAILED", err.Error())
		return
	}

	httputil.JSON(w, http.StatusCreated, wh)
}

func (h *Webhook) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "webhook_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	existing, err := h.Manager.GetWebhook(r.Context(), id)
	if err != nil {
		httputil.Error(w, http.StatusInternalServerError, "GET_FAILED", err.Error())
		return
	}
	if existing == nil {
		httputil.Error(w, http.StatusNotFound, "WEBHOOK_NOT_FOUND", "webhook tidak ditemukan")
		return
	}

	var req updateWebhookReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.Error(w, http.StatusBadRequest, "INVALID_JSON", "Body tidak valid")
		return
	}

	if req.URL != nil {
		if err := validate.WebhookURLWithPolicy(*req.URL, h.Manager.AllowPrivateURLs()); err != nil {
			httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		existing.URL = *req.URL
	}
	if req.SessionID != nil {
		if *req.SessionID != "" {
			if err := validate.SessionID(*req.SessionID); err != nil {
				httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
				return
			}
		}
		existing.SessionID = *req.SessionID
	}
	if len(req.Events) > 0 {
		if err := validate.WebhookEvents(req.Events); err != nil {
			httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		existing.Events = req.Events
	}
	if req.Secret != nil {
		if err := validate.WebhookSecret(*req.Secret); err != nil {
			httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		existing.Secret = *req.Secret
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}

	if err := h.Manager.UpdateWebhook(r.Context(), existing); err != nil {
		httputil.Error(w, http.StatusBadRequest, "UPDATE_FAILED", err.Error())
		return
	}
	httputil.JSON(w, http.StatusOK, existing)
}

func (h *Webhook) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "webhook_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.Manager.DeleteWebhook(r.Context(), id); err != nil {
		httputil.Error(w, http.StatusNotFound, "WEBHOOK_NOT_FOUND", err.Error())
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *Webhook) Test(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "webhook_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	hook, err := h.Manager.GetWebhook(r.Context(), id)
	if err != nil {
		httputil.Error(w, http.StatusInternalServerError, "GET_FAILED", err.Error())
		return
	}
	if hook == nil {
		httputil.Error(w, http.StatusNotFound, "WEBHOOK_NOT_FOUND", "webhook tidak ditemukan")
		return
	}
	res := h.Dispatcher.Test(r.Context(), hook)
	httputil.JSON(w, http.StatusOK, res)
}