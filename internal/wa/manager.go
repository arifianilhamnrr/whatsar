package wa

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"

	"github.com/whatsar/whatsar/internal/netguard"
	appstore "github.com/whatsar/whatsar/internal/store"
)

type MessageHandler func(IncomingMessage)
type EventHandler func(WebhookEvent)

type Manager struct {
	container          *sqlstore.Container
	db                 *appstore.DB
	sessions           map[string]*Session
	mu                 sync.RWMutex
	loadMu             sync.Mutex
	log                waLog.Logger
	maxSess            int
	onMessage          MessageHandler
	onEvent            EventHandler
	dataDir            string
	publicURL          string
	allowPrivateURLs   bool
	mediaMaxMB         int
	mediaRetentionDays int
	httpClient         *http.Client
	lockFile           *os.File

	dbMu     sync.RWMutex
	dbClosed bool
	dbQueue  chan func()
	dbDone   chan struct{}
}

type Options struct {
	DataDir            string
	AppDBPath          string
	MaxSessions        int
	LogLevel           string
	PublicURL          string
	AllowPrivateURLs   bool
	MediaMaxMB         int
	MediaRetentionDays int
	OnMessage          MessageHandler
	OnEvent            EventHandler
}

func NewManager(opts Options) (*Manager, error) {
	if opts.DataDir == "" {
		opts.DataDir = "./data"
	}
	if opts.MaxSessions < 0 {
		opts.MaxSessions = 5
	}
	if opts.MediaMaxMB <= 0 {
		opts.MediaMaxMB = 25
	}
	if opts.MediaRetentionDays < 0 {
		opts.MediaRetentionDays = 30
	}

	log := waLog.Stdout("WhatsApp", opts.LogLevel, true)

	lockFile, err := acquireInstanceLock(opts.DataDir)
	if err != nil {
		return nil, err
	}

	waDBPath := filepath.Join(opts.DataDir, "wa_store.db")
	waDB, err := sql.Open("sqlite", appstore.SQLiteDSN(waDBPath))
	if err != nil {
		releaseInstanceLock(lockFile, opts.DataDir)
		return nil, fmt.Errorf("open wa store: %w", err)
	}
	appstore.ConfigureSQLite(waDB)

	container := sqlstore.NewWithDB(waDB, "sqlite", log.Sub("Store"))
	if err := container.Upgrade(context.Background()); err != nil {
		waDB.Close()
		releaseInstanceLock(lockFile, opts.DataDir)
		return nil, fmt.Errorf("wa store upgrade: %w", err)
	}

	appDBPath := opts.AppDBPath
	if appDBPath == "" {
		appDBPath = filepath.Join(opts.DataDir, "whatsar.db")
	}
	db, err := appstore.Open(appDBPath)
	if err != nil {
		container.Close()
		releaseInstanceLock(lockFile, opts.DataDir)
		return nil, fmt.Errorf("app store: %w", err)
	}

	dbQueue := make(chan func(), 256)
	m := &Manager{
		container:          container,
		db:                 db,
		sessions:           make(map[string]*Session),
		log:                log,
		maxSess:            opts.MaxSessions,
		onMessage:          opts.OnMessage,
		onEvent:            opts.OnEvent,
		dataDir:            opts.DataDir,
		publicURL:          opts.PublicURL,
		allowPrivateURLs:   opts.AllowPrivateURLs,
		mediaMaxMB:         opts.MediaMaxMB,
		mediaRetentionDays: opts.MediaRetentionDays,
		httpClient:         netguard.NewHTTPClient(30*time.Second, opts.AllowPrivateURLs),
		lockFile:           lockFile,
		dbQueue:            dbQueue,
		dbDone:             make(chan struct{}),
	}
	go m.runDBQueue(dbQueue)

	if err := m.restoreSessions(context.Background()); err != nil {
		m.Close()
		return nil, err
	}

	return m, nil
}

func (m *Manager) AllowPrivateURLs() bool { return m.allowPrivateURLs }

func (m *Manager) mediaMaxBytes() int64 {
	if m.mediaMaxMB <= 0 {
		return 25 << 20
	}
	return int64(m.mediaMaxMB) << 20
}

func (m *Manager) emitEvent(evt WebhookEvent) {
	if m.onEvent != nil {
		m.onEvent(evt)
	}
}

func (m *Manager) restoreSessions(ctx context.Context) error {
	records, err := m.db.ListSessions(ctx)
	if err != nil {
		return err
	}

	for _, rec := range records {
		if rec.Status == string(StatusStopped) || rec.Status == string(StatusFailed) {
			continue
		}
		if rec.WAJID == "" {
			continue
		}
		if err := m.restoreSession(ctx, rec); err != nil {
			m.log.Warnf("gagal restore session %s: %v", rec.ID, err)
		}
	}
	return nil
}

func (m *Manager) restoreSession(ctx context.Context, rec *appstore.SessionRecord) error {
	jid, err := types.ParseJID(rec.WAJID)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}

	device, err := m.container.GetDevice(ctx, jid)
	if err != nil {
		return err
	}
	if device == nil {
		return fmt.Errorf("device tidak ditemukan untuk %s", rec.WAJID)
	}

	identity, err := resolveDeviceProfile(DeviceProfile{Preset: rec.DevicePreset, Version: rec.DeviceVersion})
	if err != nil {
		return err
	}
	_, err = m.startSessionWithDevice(ctx, rec.ID, rec.Name, device, rec.Phone, identity, StatusConnecting)
	return err
}

func (m *Manager) Create(ctx context.Context, name string) (*Session, error) {
	return m.CreateWithDevice(ctx, name, DeviceProfile{})
}

func (m *Manager) CreateWithDevice(ctx context.Context, name string, profile DeviceProfile) (*Session, error) {
	if err := m.checkCanAddSession(); err != nil {
		return nil, err
	}
	identity, err := resolveDeviceProfile(profile)
	if err != nil {
		return nil, err
	}

	if name == "" {
		name = "default"
	}

	id := uuid.New().String()
	device := m.container.NewDevice()

	storedProfile := identity.profile()
	if err := m.db.CreateSession(ctx, id, name, storedProfile.Preset, storedProfile.Version); err != nil {
		return nil, err
	}

	sess, err := m.startSessionWithDevice(ctx, id, name, device, "", identity, StatusCreated)
	if err != nil {
		_ = m.db.DeleteSession(ctx, id)
		return nil, err
	}

	go func() {
		if err := sess.connect(context.Background()); err != nil {
			m.log.Errorf("[%s] connect error: %v", id, err)
		}
	}()

	return sess, nil
}

func (m *Manager) Connect(ctx context.Context, sessionID string) error {
	sess, err := m.Get(sessionID)
	if err != nil {
		return err
	}
	return sess.connect(ctx)
}

// Reconnect reloads a session from DB (even if stopped/failed/logged out) and connects it.
func (m *Manager) Reconnect(ctx context.Context, sessionID string) (*Session, error) {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	rec, err := m.db.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("session %s tidak ditemukan", sessionID)
	}

	if existing, err := m.Get(sessionID); err == nil {
		if existing.IsConnected() {
			return existing, nil
		}
		existing.gracefulDisconnect()
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
	}

	if err := m.checkCanAddSession(); err != nil {
		return nil, err
	}

	identity, err := resolveDeviceProfile(DeviceProfile{Preset: rec.DevicePreset, Version: rec.DeviceVersion})
	if err != nil {
		return nil, err
	}

	var device *store.Device
	if rec.WAJID != "" {
		if jid, parseErr := types.ParseJID(rec.WAJID); parseErr == nil {
			device, _ = m.container.GetDevice(ctx, jid)
		}
	}
	phone := rec.Phone
	initialStatus := StatusConnecting
	if device == nil {
		device = m.container.NewDevice()
		phone = ""
		initialStatus = StatusCreated
	}

	sess, err := m.startSessionWithDevice(ctx, rec.ID, rec.Name, device, phone, identity, initialStatus)
	if err != nil {
		return nil, err
	}

	go func() {
		if err := sess.connect(context.Background()); err != nil {
			m.log.Errorf("[%s] reconnect error: %v", rec.ID, err)
		}
	}()
	return sess, nil
}

// Disconnect temporarily stops a session without logging out from WhatsApp or deleting history.
func (m *Manager) Disconnect(ctx context.Context, sessionID string) error {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	rec, err := m.db.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if rec == nil {
		return fmt.Errorf("session %s tidak ditemukan", sessionID)
	}

	if sess, err := m.Get(sessionID); err == nil {
		sess.disconnect()
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
	}
	return m.db.UpdateSessionStatus(ctx, sessionID, string(StatusStopped))
}

// Logout unlinks the WhatsApp device while preserving the session record and message history.
func (m *Manager) Logout(ctx context.Context, sessionID string) error {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	rec, err := m.db.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if rec == nil {
		return fmt.Errorf("session %s tidak ditemukan", sessionID)
	}

	if sess, err := m.Get(sessionID); err == nil {
		if sess.client != nil && sess.client.Store.ID != nil {
			_ = sess.client.Logout(ctx)
		}
		sess.disconnect()
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
	}

	if rec.WAJID != "" {
		m.deleteDeviceByJID(ctx, rec.WAJID)
	}
	return m.db.ClearSessionPairing(ctx, sessionID, string(StatusStopped))
}

func (m *Manager) startSessionWithDevice(ctx context.Context, id, name string, device *store.Device, phone string, identity deviceIdentity, initialStatus Status) (*Session, error) {
	client := newClient(device, m.log.Sub(id[:8]))
	configureClientDevice(client, identity)
	sess := &Session{
		ID:      id,
		Name:    name,
		client:  client,
		state:   initialStatus,
		phone:   phone,
		qrReady: make(chan struct{}),
		device:  identity,
		manager: m,
		log:     m.log.Sub(id[:8]),
	}

	client.AddEventHandler(sess.handleEvent)

	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()

	return sess, nil
}

func (m *Manager) AppDB() *appstore.DB {
	return m.db
}

func (m *Manager) Get(id string) (*Session, error) {
	m.mu.RLock()
	sess, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("session %s tidak ditemukan", id)
	}
	return sess, nil
}

func (m *Manager) PairPhone(ctx context.Context, sessionID, phone string) (string, error) {
	sess, err := m.EnsureLoaded(ctx, sessionID)
	if err != nil {
		return "", err
	}
	pairCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return sess.pairPhone(pairCtx, phone)
}

func (m *Manager) UseQR(ctx context.Context, sessionID string) error {
	sess, err := m.EnsureLoaded(ctx, sessionID)
	if err != nil {
		return err
	}
	return sess.useQR()
}

// EnsureLoaded returns an in-memory session, loading from DB when needed.
func (m *Manager) EnsureLoaded(ctx context.Context, id string) (*Session, error) {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	if sess, err := m.Get(id); err == nil {
		return sess, nil
	}

	rec, err := m.db.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("session %s tidak ditemukan", id)
	}

	if rec.WAJID != "" {
		if err := m.restoreSession(ctx, rec); err != nil {
			return nil, err
		}
		return m.Get(id)
	}

	if err := m.checkCanAddSession(); err != nil {
		return nil, err
	}

	identity, err := resolveDeviceProfile(DeviceProfile{Preset: rec.DevicePreset, Version: rec.DeviceVersion})
	if err != nil {
		return nil, err
	}
	device := m.container.NewDevice()
	sess, err := m.startSessionWithDevice(ctx, id, rec.Name, device, "", identity, StatusCreated)
	if err != nil {
		return nil, err
	}

	go func() {
		if err := sess.connect(context.Background()); err != nil {
			m.log.Errorf("[%s] connect error: %v", id, err)
		}
	}()

	return sess, nil
}

func (m *Manager) List() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}

func (m *Manager) SendText(ctx context.Context, sessionID, to, text string) (string, error) {
	res, err := m.SendOutgoing(ctx, OutgoingMessage{
		SessionID: sessionID,
		To:        to,
		Text:      text,
		Type:      "text",
	})
	if err != nil {
		return "", err
	}
	return res.MessageID, nil
}

func (m *Manager) Delete(ctx context.Context, sessionID string) error {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	rec, _ := m.db.GetSession(ctx, sessionID)
	if err := m.db.DeleteSession(ctx, sessionID); err != nil {
		return err
	}

	if sess, err := m.Get(sessionID); err == nil {
		if sess.client != nil && sess.client.Store.ID != nil {
			_ = sess.client.Logout(ctx)
		}
		sess.disconnect()
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
	}

	if rec != nil && rec.WAJID != "" {
		m.deleteDeviceByJID(ctx, rec.WAJID)
	}
	m.deleteSessionMediaFiles(sessionID)
	return nil
}

func (m *Manager) deleteDeviceByJID(ctx context.Context, rawJID string) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return
	}
	dev, err := m.container.GetDevice(ctx, jid)
	if err == nil && dev != nil {
		_ = m.container.DeleteDevice(ctx, dev)
	}
}

func (m *Manager) runDBQueue(q <-chan func()) {
	defer close(m.dbDone)
	for fn := range q {
		fn()
	}
}

func (m *Manager) dbAsync(fn func()) {
	m.dbMu.RLock()
	defer m.dbMu.RUnlock()
	if m.dbClosed || m.dbQueue == nil {
		return
	}
	select {
	case m.dbQueue <- fn:
	default:
		// Queue full; run synchronously to avoid dropping DB writes.
		fn()
	}
}

func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()

	for _, s := range sessions {
		s.gracefulDisconnect()
	}

	m.drainDBQueue(ctx)
}

func (m *Manager) drainDBQueue(ctx context.Context) {
	m.dbMu.Lock()
	if m.dbClosed || m.dbQueue == nil {
		m.dbMu.Unlock()
		return
	}
	m.dbClosed = true
	q := m.dbQueue
	m.dbQueue = nil
	close(q)
	m.dbMu.Unlock()

	if m.dbDone != nil {
		select {
		case <-m.dbDone:
		case <-ctx.Done():
		}
	}
}

func (m *Manager) Close() {
	m.drainDBQueue(context.Background())
	if m.container != nil {
		m.container.Close()
	}
	if m.db != nil {
		m.db.Close()
	}
	releaseInstanceLock(m.lockFile, m.dataDir)
}
