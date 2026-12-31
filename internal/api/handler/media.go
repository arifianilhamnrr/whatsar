package handler

import (
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/whatsar/whatsar/internal/api/validate"
	"github.com/whatsar/whatsar/internal/httputil"
	"github.com/whatsar/whatsar/internal/wa"
)

type Media struct {
	Manager *wa.Manager
}

func (h *Media) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := validate.UUID(id, "media_id"); err != nil {
		httputil.Error(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	rec, fullPath, err := h.Manager.GetMedia(r.Context(), id)
	if err != nil {
		httputil.Error(w, http.StatusInternalServerError, "MEDIA_ERROR", err.Error())
		return
	}
	if rec == nil {
		httputil.Error(w, http.StatusNotFound, "MEDIA_NOT_FOUND", "media tidak ditemukan")
		return
	}
	if _, err := os.Stat(fullPath); err != nil {
		httputil.Error(w, http.StatusNotFound, "MEDIA_NOT_FOUND", "file media sudah tidak tersedia di disk")
		return
	}
	httputil.ServeMediaFile(w, r, rec, fullPath)
}
