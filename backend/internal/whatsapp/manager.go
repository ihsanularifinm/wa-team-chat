package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// EventHandler dipanggil oleh Manager saat ada event whatsmeow yang relevan.
// Implementasinya ada di package ini (file handlers.go) — meng-handle persistence.
type EventHandler interface {
	OnMessage(ctx context.Context, evt *events.Message)
	OnHistorySync(ctx context.Context, evt *events.HistorySync)
	OnConnected()
	OnLoggedOut()
}

// Manager adalah singleton untuk satu akun WhatsApp aktif.
//
// Aturan main:
//   - Connect() : pastikan client jalan; kalau belum login, generate QR
//   - Status()  : snapshot kondisi koneksi (untuk endpoint /status & /qr)
//   - Logout()  : clear session di server (admin saja)
//   - Disconnect(): cabut koneksi tapi simpan session
type Manager struct {
	container *sqlstore.Container
	handler   EventHandler
	logger    waLog.Logger

	mu       sync.RWMutex
	client   *whatsmeow.Client
	qrText   string
	state    State
	lastEvt  time.Time
}

// NewManager membuat Manager baru. Belum melakukan koneksi apapun sampai Connect() dipanggil.
func NewManager(container *sqlstore.Container, handler EventHandler, logger waLog.Logger) *Manager {
	return &Manager{
		container: container,
		handler:   handler,
		logger:    logger,
		state:     StateDisconnected,
		lastEvt:   time.Now(),
	}
}

// Connect memastikan client jalan. Idempotent: aman dipanggil berulang.
func (m *Manager) Connect(ctx context.Context) error {
	m.mu.Lock()
	if m.client != nil && m.client.IsConnected() {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	deviceStore, err := m.container.GetFirstDevice(ctx)
	if err != nil {
		return fmt.Errorf("get device: %w", err)
	}

	client := whatsmeow.NewClient(deviceStore, m.logger)
	client.AddEventHandler(m.dispatch)

	m.mu.Lock()
	m.client = client
	m.lastEvt = time.Now()
	m.mu.Unlock()

	if client.Store.ID == nil {
		// Belum login -> mulai phase QR
		qrChan, err := client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("get qr channel: %w", err)
		}
		m.setState(StateQR)
		if err := client.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		go m.listenQR(qrChan)
	} else {
		// Sudah login -> reconnect saja
		m.setState(StateConnecting)
		if err := client.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
	}
	return nil
}

// listenQR menerima event dari channel QR whatsmeow (code, success, timeout, dll).
func (m *Manager) listenQR(ch <-chan whatsmeow.QRChannelItem) {
	for evt := range ch {
		switch evt.Event {
		case "code":
			m.mu.Lock()
			m.qrText = evt.Code
			m.state = StateQR
			m.lastEvt = time.Now()
			m.mu.Unlock()
			log.Printf("[whatsapp] new QR (len=%d)", len(evt.Code))
		case "success":
			m.mu.Lock()
			m.qrText = ""
			m.state = StateConnecting
			m.lastEvt = time.Now()
			m.mu.Unlock()
			log.Printf("[whatsapp] QR scanned, finalizing connection...")
		case "timeout":
			log.Printf("[whatsapp] QR timeout, regenerating...")
		default:
			log.Printf("[whatsapp] qr event: %s", evt.Event)
		}
	}
}

// dispatch dipanggil whatsmeow untuk setiap event.
func (m *Manager) dispatch(rawEvt interface{}) {
	ctx := context.Background()
	switch evt := rawEvt.(type) {
	case *events.Connected:
		m.setState(StateConnected)
		m.handler.OnConnected()
	case *events.LoggedOut:
		m.setState(StateLoggedOut)
		m.handler.OnLoggedOut()
	case *events.Disconnected:
		m.setState(StateDisconnected)
	case *events.Message:
		m.handler.OnMessage(ctx, evt)
	case *events.HistorySync:
		m.handler.OnHistorySync(ctx, evt)
	}
}

// Disconnect memutus koneksi tapi mempertahankan session (bisa reconnect tanpa scan ulang).
func (m *Manager) Disconnect() {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil {
		return
	}
	c.Disconnect()
	m.setState(StateDisconnected)
}

// Logout menghapus session di server (perlu scan QR ulang untuk login lagi).
func (m *Manager) Logout(ctx context.Context) error {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil {
		return errors.New("whatsapp belum pernah connect")
	}
	if err := c.Logout(ctx); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	m.mu.Lock()
	m.client = nil
	m.qrText = ""
	m.state = StateLoggedOut
	m.lastEvt = time.Now()
	m.mu.Unlock()
	return nil
}

// Status mengembalikan snapshot kondisi terkini.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()

	s := Status{
		State:       m.state,
		QR:          m.qrText,
		LastEventAt: m.lastEvt,
	}
	if m.client != nil && m.client.Store != nil && m.client.Store.ID != nil {
		s.JID = m.client.Store.ID.String()
		s.Phone = m.client.Store.ID.User
		s.PushName = m.client.Store.PushName
	}
	return s
}

// Client mengembalikan whatsmeow client (dipakai untuk download media oleh handler).
// Aman dipanggil sebelum Connect — return nil.
func (m *Manager) Client() *whatsmeow.Client {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client
}

func (m *Manager) setState(s State) {
	m.mu.Lock()
	m.state = s
	m.lastEvt = time.Now()
	m.mu.Unlock()
}
