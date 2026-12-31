package wa

type Status string

const (
	StatusCreated    Status = "created"
	StatusQRReady    Status = "qr_ready"
	StatusPairCode   Status = "pair_code_ready"
	StatusConnecting Status = "connecting"
	StatusConnected  Status = "connected"
	StatusReconnect  Status = "reconnecting"
	StatusDisconnect Status = "disconnected"
	StatusFailed     Status = "failed"
	StatusStopped    Status = "stopped"
)

type IncomingMessage struct {
	SessionID       string
	From            string
	Chat            string
	Body            string
	MessageID       string
	Type            string
	IsGroup         bool
	MediaID         string
	MediaURL        string
	MimeType        string
	Filename        string
	SizeBytes       int64
	Latitude        *float64
	Longitude       *float64
	LocationName    string
	LocationAddress string
}

type WebhookEvent struct {
	Event     string
	SessionID string
	Data      map[string]any
}

type NumberCheckResult struct {
	Query      string `json:"query"`
	Registered bool   `json:"registered"`
	JID        string `json:"jid,omitempty"`
}

type GroupSummary struct {
	JID              string `json:"jid"`
	Name             string `json:"name"`
	Topic            string `json:"topic,omitempty"`
	ParticipantCount int    `json:"participant_count"`
	IsAnnounce       bool   `json:"is_announce"`
	IsLocked         bool   `json:"is_locked"`
}
