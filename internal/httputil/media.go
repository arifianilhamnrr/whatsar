package httputil

import (
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/whatsar/whatsar/internal/store"
)

// ServeMediaFile writes a stored media file with anti-XSS headers.
func ServeMediaFile(w http.ResponseWriter, r *http.Request, rec *store.MediaRecord, fullPath string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")

	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(rec.MimeType, ";")[0]))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	inlineSafe := strings.HasPrefix(mimeType, "image/") && mimeType != "image/svg+xml" ||
		strings.HasPrefix(mimeType, "video/") ||
		strings.HasPrefix(mimeType, "audio/") ||
		mimeType == "application/pdf"

	disposition := "attachment"
	if inlineSafe && r.URL.Query().Get("download") != "1" {
		disposition = "inline"
	}

	name := filepath.Base(rec.Filename)
	if name == "" || name == "." || name == "/" {
		name = rec.ID
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	if !inlineSafe {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}

	http.ServeFile(w, r, fullPath)
}

func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
