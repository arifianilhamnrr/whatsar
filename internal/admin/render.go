package admin

import (
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/whatsar/whatsar/internal/httputil"
	"github.com/whatsar/whatsar/web"
)

type Renderer struct {
	templates *template.Template
}

func NewRenderer() (*Renderer, error) {
	tplFS, err := fs.Sub(web.Templates, "templates")
	if err != nil {
		return nil, err
	}

	funcs := template.FuncMap{
		"statusBadge": statusBadge,
		"msgBadge":    msgStatusBadge,
		"queueBadge":  queueStatusBadge,
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s)
		},
		"truncate": func(s string, n int) string {
			r := []rune(s)
			if len(r) <= n {
				return s
			}
			return string(r[:n]) + "…"
		},
		"fmtTime": func(t time.Time) string {
			if t.IsZero() {
				return "—"
			}
			return t.Local().Format("02/01 15:04")
		},
		"fmtTimePtr": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "Belum pernah"
			}
			return t.Local().Format("02/01/06 15:04")
		},
		"fmtTimeNow": func() string {
			return time.Now().Local().Format("15:04:05")
		},
		"fmtBytes": httputil.FormatBytes,
		"join":     strings.Join,
		"add":      func(a, b int) int { return a + b },
		"sub":      func(a, b int) int { return a - b },
		"hasPrefix": strings.HasPrefix,
		"deviceLabel": func(preset, ver string) string {
			names := map[string]string{
				"chrome-linux":    "Chrome · Linux",
				"safari-mac":      "Safari · Mac",
				"chrome-windows":  "Chrome · Win",
				"firefox-linux":   "Firefox · Linux",
				"firefox-windows": "Firefox · Win",
				"edge-windows":    "Edge · Win",
			}
			label := names[preset]
			if label == "" {
				label = preset
			}
			if ver != "" {
				return label + " " + ver
			}
			return label
		},
	}

	tpl, err := template.New("").Funcs(funcs).ParseFS(tplFS, "*.html", "partials/*.html")
	if err != nil {
		return nil, err
	}

	return &Renderer{templates: tpl}, nil
}

func (r *Renderer) Render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := r.templates.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func statusBadge(status string) string {
	switch status {
	case "connected":
		return `<span class="badge badge-ok">connected</span>`
	case "qr_ready", "pair_code_ready", "connecting", "reconnecting":
		return `<span class="badge badge-warn">` + template.HTMLEscapeString(status) + `</span>`
	case "failed", "stopped", "disconnected":
		return `<span class="badge badge-err">` + template.HTMLEscapeString(status) + `</span>`
	default:
		return `<span class="badge badge-muted">` + template.HTMLEscapeString(status) + `</span>`
	}
}

func msgStatusBadge(status string) string {
	switch status {
	case "read":
		return `<span class="badge badge-info">read</span>`
	case "delivered":
		return `<span class="badge badge-ok">delivered</span>`
	case "sent", "received":
		return `<span class="badge badge-muted">` + template.HTMLEscapeString(status) + `</span>`
	default:
		return `<span class="badge badge-warn">` + template.HTMLEscapeString(status) + `</span>`
	}
}

func queueStatusBadge(status string) string {
	switch status {
	case "sent":
		return `<span class="badge badge-ok">sent</span>`
	case "pending":
		return `<span class="badge badge-warn">pending</span>`
	case "failed":
		return `<span class="badge badge-err">failed</span>`
	default:
		return `<span class="badge badge-muted">` + template.HTMLEscapeString(status) + `</span>`
	}
}
