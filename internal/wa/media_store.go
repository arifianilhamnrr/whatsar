package wa

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	appstore "github.com/whatsar/whatsar/internal/store"
)

func (m *Manager) mediaRootDir() string {
	return filepath.Join(m.dataDir, "media")
}

func (m *Manager) saveIncomingMedia(ctx context.Context, sessionID, messageID string, data []byte, mimeType, filename string) (*appstore.MediaRecord, error) {
	id := uuid.New().String()
	mimeType = strings.TrimSpace(mimeType)
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}

	ext := extForMedia(filename, mimeType)
	relPath := filepath.Join(sessionID, id+ext)
	fullPath := filepath.Join(m.mediaRootDir(), relPath)

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return nil, fmt.Errorf("mkdir media: %w", err)
	}
	if err := os.WriteFile(fullPath, data, 0o640); err != nil {
		return nil, fmt.Errorf("write media: %w", err)
	}

	if filename == "" {
		filename = id + ext
	}
	rec := &appstore.MediaRecord{
		ID:        id,
		SessionID: sessionID,
		MessageID: messageID,
		Filename:  filename,
		MimeType:  mimeType,
		SizeBytes: int64(len(data)),
		RelPath:   filepath.ToSlash(relPath),
	}
	if err := m.db.SaveMedia(ctx, rec); err != nil {
		_ = os.Remove(fullPath)
		return nil, err
	}
	return rec, nil
}

func (m *Manager) GetMedia(ctx context.Context, id string) (*appstore.MediaRecord, string, error) {
	rec, err := m.db.GetMedia(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if rec == nil {
		return nil, "", nil
	}
	root := filepath.Clean(m.mediaRootDir())
	full := filepath.Clean(filepath.Join(root, filepath.FromSlash(rec.RelPath)))
	if !strings.HasPrefix(full, root+string(os.PathSeparator)) {
		return nil, "", fmt.Errorf("path media tidak valid")
	}
	return rec, full, nil
}

func (m *Manager) deleteSessionMediaFiles(sessionID string) {
	if sessionID == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(m.mediaRootDir(), filepath.Base(sessionID)))
}

func (m *Manager) StartMediaCleanupWorker(ctx context.Context) {
	if m.mediaRetentionDays <= 0 {
		return
	}
	go func() {
		m.cleanupExpiredMedia(ctx)
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.cleanupExpiredMedia(ctx)
			}
		}
	}()
}

func (m *Manager) cleanupExpiredMedia(ctx context.Context) {
	if m.mediaRetentionDays <= 0 {
		return
	}
	cutoff := time.Now().UTC().Add(-time.Duration(m.mediaRetentionDays) * 24 * time.Hour)
	expired, err := m.db.ListExpiredMedia(ctx, cutoff)
	if err != nil {
		m.log.Errorf("cleanup media list: %v", err)
		return
	}
	root := filepath.Clean(m.mediaRootDir())
	for _, rec := range expired {
		full := filepath.Clean(filepath.Join(root, filepath.FromSlash(rec.RelPath)))
		if strings.HasPrefix(full, root+string(os.PathSeparator)) {
			_ = os.Remove(full)
		}
		_ = m.db.DeleteMedia(ctx, rec.ID)
	}
	if len(expired) > 0 {
		m.log.Infof("cleanup media: %d file lama dihapus", len(expired))
	}
}

func (m *Manager) mediaAPIURL(mediaID string) string {
	path := "/api/v1/media/" + mediaID
	if base := strings.TrimRight(strings.TrimSpace(m.publicURL), "/"); base != "" {
		return base + path
	}
	return path
}

func extForMedia(filename, mimeType string) string {
	if ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename))); ext != "" && len(ext) <= 10 {
		return ext
	}
	baseMime := strings.Split(mimeType, ";")[0]
	if exts, _ := mime.ExtensionsByType(strings.TrimSpace(baseMime)); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}
