package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/whatsar/whatsar/internal/api/validate"
	"github.com/whatsar/whatsar/internal/httputil"
	"github.com/whatsar/whatsar/internal/store"
	"github.com/whatsar/whatsar/internal/wa"
)

type Queue struct {
	Manager *wa.Manager
}

func (h *Queue) List(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, offset, err := validate.Pagination(limit, offset)
	if err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	items, total, err := h.Manager.ListQueue(r.Context(), status, limit, offset)
	if err != nil {
		httputil.Error(w, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if items == nil {
		items = []*store.QueueRecord{}
	}
	httputil.JSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

func (h *Queue) Retry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "queue_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.Manager.RetryQueueNow(r.Context(), id); err != nil {
		httputil.Error(w, http.StatusNotFound, "QUEUE_NOT_FOUND", err.Error())
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]string{"retried": id})
}

func (h *Queue) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "queue_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.Manager.DeleteQueueItem(r.Context(), id); err != nil {
		httputil.Error(w, http.StatusNotFound, "QUEUE_NOT_FOUND", err.Error())
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]string{"deleted": id})
}
