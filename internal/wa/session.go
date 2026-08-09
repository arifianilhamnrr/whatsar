package wa

import (
	"context"
	"fmt"
	"sync"

	"go.mau.fi/whatsmeow"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type Session struct {
	ID     string
	Name   string
	client *whatsmeow.Client

	mu             sync.RWMutex
	state          Status
	qrCode         string
	pairByPhone    bool
	pairingPhone   bool
	pairCodeActive bool
	phone          string
	qrReady        chan struct{}
	qrReadyOnce    sync.Once
	device         deviceIdentity

	manager *Manager
	log     waLog.Logger
}

func (s *Session) status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Session) setStatus(st Status) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

func (s *Session) GetStatus() Status {
	return s.status()
}

func (s *Session) GetQR() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.qrCode
}

func (s *Session) setQR(code string) {
	s.mu.Lock()
	s.qrCode = code
	if !s.pairByPhone {
		s.state = StatusQRReady
	}
	status := s.state
	s.mu.Unlock()
	s.qrReadyOnce.Do(func() { close(s.qrReady) })
	if status != StatusQRReady {
		return
	}
	s.manager.dbAsync(func() {
		_ = s.manager.db.UpdateSessionStatus(context.Background(), s.ID, string(StatusQRReady))
	})
}

func (s *Session) pairPhone(ctx context.Context, phone string) (string, error) {
	if s.client.Store.ID != nil || s.IsConnected() {
		return "", fmt.Errorf("session sudah terhubung")
	}

	select {
	case <-s.qrReady:
	case <-ctx.Done():
		return "", fmt.Errorf("koneksi WhatsApp belum siap: %w", ctx.Err())
	}

	s.mu.Lock()
	if s.pairingPhone {
		s.mu.Unlock()
		return "", fmt.Errorf("permintaan pairing nomor sedang diproses")
	}
	s.pairingPhone = true
	s.pairByPhone = true
	s.mu.Unlock()
	code, err := s.client.PairPhone(ctx, phone, true, s.device.clientType, s.device.displayName())
	s.mu.Lock()
	s.pairingPhone = false
	if err != nil {
		s.pairByPhone = false
		s.mu.Unlock()
		return "", fmt.Errorf("buat pairing code: %w", err)
	}
	s.state = StatusPairCode
	s.pairCodeActive = true
	s.mu.Unlock()
	s.manager.dbAsync(func() {
		_ = s.manager.db.UpdateSessionStatus(context.Background(), s.ID, string(StatusPairCode))
	})
	return code, nil
}

func (s *Session) useQR() error {
	if s.client.Store.ID != nil || s.IsConnected() {
		return fmt.Errorf("session sudah terhubung")
	}

	s.mu.Lock()
	if s.pairingPhone {
		s.mu.Unlock()
		return fmt.Errorf("permintaan pairing nomor sedang diproses")
	}
	if s.pairCodeActive {
		s.mu.Unlock()
		return fmt.Errorf("pairing code nomor sudah aktif; selesaikan pairing atau buat session baru untuk memakai QR")
	}
	s.pairByPhone = false
	if s.qrCode != "" {
		s.state = StatusQRReady
	}
	status := s.state
	s.mu.Unlock()
	if status == StatusQRReady {
		s.manager.dbAsync(func() {
			_ = s.manager.db.UpdateSessionStatus(context.Background(), s.ID, string(StatusQRReady))
		})
	}
	return nil
}

func (s *Session) IsConnected() bool {
	return s.client != nil && s.client.IsConnected() && s.client.IsLoggedIn()
}

func (s *Session) Phone() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.phone != "" {
		return s.phone
	}
	if s.client != nil && s.client.Store.ID != nil {
		return s.client.Store.ID.User
	}
	return ""
}

func (s *Session) connect(ctx context.Context) error {
	if s.client.Store.ID == nil {
		return s.pairNew(ctx)
	}
	return s.connectExisting(ctx)
}

func (s *Session) pairNew(ctx context.Context) error {
	s.setStatus(StatusConnecting)
	s.manager.dbAsync(func() {
		_ = s.manager.db.UpdateSessionStatus(ctx, s.ID, string(StatusConnecting))
	})

	qrChan, err := s.client.GetQRChannel(ctx)
	if err != nil {
		s.setStatus(StatusFailed)
		return fmt.Errorf("qr channel: %w", err)
	}

	go s.watchQR(ctx, qrChan)

	if err := s.client.Connect(); err != nil {
		s.setStatus(StatusFailed)
		return fmt.Errorf("connect: %w", err)
	}

	return nil
}

func (s *Session) connectExisting(ctx context.Context) error {
	s.setStatus(StatusConnecting)
	s.manager.dbAsync(func() {
		_ = s.manager.db.UpdateSessionStatus(ctx, s.ID, string(StatusConnecting))
	})

	if err := s.client.Connect(); err != nil {
		s.setStatus(StatusFailed)
		return fmt.Errorf("connect: %w", err)
	}
	return nil
}

func (s *Session) watchQR(ctx context.Context, qrChan <-chan whatsmeow.QRChannelItem) {
	for item := range qrChan {
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			s.setQR(item.Code)
			s.log.Infof("QR updated (timeout %s)", item.Timeout)
		case "success":
			s.setStatus(StatusConnected)
			s.mu.Lock()
			s.pairCodeActive = false
			s.mu.Unlock()
			if s.client.Store.ID != nil {
				s.mu.Lock()
				s.phone = s.client.Store.ID.User
				s.mu.Unlock()
				jid := s.client.Store.ID.String()
				phone := s.client.Store.ID.User
				s.manager.dbAsync(func() {
					_ = s.manager.db.UpdateSessionPaired(ctx, s.ID, jid, phone, string(StatusConnected))
				})
			}
			s.log.Infof("pairing berhasil")
			return
		default:
			s.setStatus(StatusFailed)
			s.mu.Lock()
			s.pairCodeActive = false
			s.mu.Unlock()
			s.manager.dbAsync(func() {
				_ = s.manager.db.UpdateSessionStatus(ctx, s.ID, string(StatusFailed))
			})
			if item.Error != nil {
				s.log.Errorf("pairing gagal: %v", item.Error)
			} else {
				s.log.Errorf("pairing gagal: %s", item.Event)
			}
			return
		}
	}
}

func (s *Session) disconnect() {
	if s.client != nil {
		s.client.Disconnect()
	}
	s.setStatus(StatusStopped)
}

func (s *Session) gracefulDisconnect() {
	if s.client != nil && s.client.IsConnected() {
		s.client.Disconnect()
	}
}
