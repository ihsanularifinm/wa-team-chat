package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// maxQRTimeoutRestarts membatasi berapa kali Manager auto-regenerate QR
// session setelah timeout berturut-turut (tiap siklus ~2 menit). Setelah
// dilampaui, user harus klik Connect manual lagi (mencegah hot-loop kalau
// HP tidak pernah di-scan / offline).
const maxQRTimeoutRestarts = 5

// qrRestartDelay adalah jeda kecil sebelum auto-restart sesi QR baru, supaya
// WebSocket subscriber di FE sempat observe state disconnected -> qr dan
// untuk menghindari tight-loop jika error infrastruktur.
const qrRestartDelay = 2 * time.Second

// EventHandler dipanggil oleh Manager saat ada event whatsmeow yang relevan.
// Implementasinya ada di package ini (file handlers.go) — meng-handle persistence.
type EventHandler interface {
	OnMessage(ctx context.Context, evt *events.Message)
	OnHistorySync(ctx context.Context, evt *events.HistorySync)
	OnConnected()
	OnLoggedOut()
	OnChatPresence(ctx context.Context, evt *events.ChatPresence)
	OnPresence(ctx context.Context, evt *events.Presence)
	OnReceipt(ctx context.Context, evt *events.Receipt)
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
	notifier  Notifier

	mu             sync.RWMutex
	client         *whatsmeow.Client
	qrText         string
	state          State
	lastEvt        time.Time
	qrTimeoutCount int  // jumlah timeout QR berturut-turut (reset saat code/success)
	qrAutoRestart  bool // false setelah Logout / Disconnect eksplisit
}

// NewManager membuat Manager baru. Belum melakukan koneksi apapun sampai Connect() dipanggil.
func NewManager(container *sqlstore.Container, handler EventHandler, logger waLog.Logger) *Manager {
	return &Manager{
		container:     container,
		handler:       handler,
		logger:        logger,
		notifier:      noopNotifier{},
		state:         StateDisconnected,
		lastEvt:       time.Now(),
		qrAutoRestart: true,
	}
}

// SetNotifier menyuntikkan publisher event (mis. WebSocket hub) setelah Manager dibuat.
// Aman dipanggil dengan nil (akan di-fallback ke noop).
func (m *Manager) SetNotifier(n Notifier) {
	m.mu.Lock()
	if n == nil {
		m.notifier = noopNotifier{}
	} else {
		m.notifier = n
	}
	m.mu.Unlock()
}

// notify membaca notifier dengan lock-protect (Notifier bisa diganti runtime).
func (m *Manager) notify(eventType string, data interface{}) {
	m.mu.RLock()
	n := m.notifier
	m.mu.RUnlock()
	n.Notify(eventType, data)
}

// Connect memastikan client jalan. Idempotent: aman dipanggil berulang.
// Selalu re-enable auto-restart QR (user explicit intent untuk connect).
func (m *Manager) Connect(ctx context.Context) error {
	m.mu.Lock()
	m.qrAutoRestart = true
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
			m.qrTimeoutCount = 0 // ada rotasi baru -> reset counter
			m.mu.Unlock()
			log.Printf("[whatsapp] new QR (len=%d)", len(evt.Code))

			png, _ := EncodeQRToDataURI(evt.Code)
			m.notify("qr", map[string]string{
				"qr":     evt.Code,
				"qr_png": png,
			})
		case "success":
			m.mu.Lock()
			m.qrText = ""
			m.state = StateConnecting
			m.lastEvt = time.Now()
			m.qrTimeoutCount = 0
			m.mu.Unlock()
			log.Printf("[whatsapp] QR scanned, finalizing connection...")
		case "timeout":
			m.handleQRTimeout()
		default:
			log.Printf("[whatsapp] qr event: %s", evt.Event)
		}
	}
}

// handleQRTimeout dipanggil saat whatsmeow emit event "timeout" di QR channel.
// Channel akan close setelah ini, jadi kita harus buat sesi QR baru supaya
// user di /admin tidak stuck dengan PNG yang sudah expired.
//
// Safeguard: maksimal maxQRTimeoutRestarts kali berturut-turut. Setelah itu,
// state di-set disconnected dan user perlu klik Connect manual lagi.
func (m *Manager) handleQRTimeout() {
	m.mu.Lock()
	m.qrTimeoutCount++
	count := m.qrTimeoutCount
	autoRestart := m.qrAutoRestart
	m.qrText = ""
	m.state = StateDisconnected
	m.lastEvt = time.Now()
	m.mu.Unlock()

	log.Printf("[whatsapp] QR timeout (sesi expired tanpa scan, attempt=%d/%d)",
		count, maxQRTimeoutRestarts)
	m.notify("wa_disconnected", map[string]string{"reason": "qr_timeout"})

	if !autoRestart {
		log.Printf("[whatsapp] auto-restart disabled, tidak regenerate QR")
		return
	}
	if count > maxQRTimeoutRestarts {
		log.Printf("[whatsapp] batas %d restart tercapai, user harus klik Connect manual",
			maxQRTimeoutRestarts)
		return
	}

	// Cabut client lama supaya Connect() berikutnya bikin fresh client.
	m.mu.Lock()
	if m.client != nil {
		m.client.Disconnect()
		m.client = nil
	}
	m.mu.Unlock()

	go func() {
		time.Sleep(qrRestartDelay)
		// Kalau user sudah logout eksplisit selama delay, abort.
		m.mu.RLock()
		allow := m.qrAutoRestart && m.state == StateDisconnected
		m.mu.RUnlock()
		if !allow {
			return
		}
		log.Printf("[whatsapp] auto-restart QR session...")
		if err := m.Connect(context.Background()); err != nil {
			log.Printf("[whatsapp] auto-restart gagal: %v", err)
			m.notify("wa_error", map[string]string{"reason": err.Error()})
		}
	}()
}

// dispatch dipanggil whatsmeow untuk setiap event.
func (m *Manager) dispatch(rawEvt interface{}) {
	ctx := context.Background()
	switch evt := rawEvt.(type) {
	case *events.Connected:
		m.setState(StateConnected)
		m.handler.OnConnected()
		m.notify("wa_connected", m.Status())
	case *events.LoggedOut:
		m.setState(StateLoggedOut)
		m.handler.OnLoggedOut()
		m.notify("wa_logged_out", nil)
	case *events.Disconnected:
		m.setState(StateDisconnected)
		m.notify("wa_disconnected", nil)
	case *events.Message:
		m.handler.OnMessage(ctx, evt)
	case *events.HistorySync:
		m.handler.OnHistorySync(ctx, evt)
	case *events.ChatPresence:
		m.handler.OnChatPresence(ctx, evt)
	case *events.Presence:
		m.handler.OnPresence(ctx, evt)
	case *events.Receipt:
		m.handler.OnReceipt(ctx, evt)
	}
}

// Disconnect memutus koneksi tapi mempertahankan session (bisa reconnect tanpa scan ulang).
// Juga mematikan auto-restart QR sampai Connect() dipanggil lagi.
func (m *Manager) Disconnect() {
	m.mu.Lock()
	c := m.client
	m.qrAutoRestart = false
	m.mu.Unlock()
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
	m.qrAutoRestart = false // user eksplisit logout -> jangan auto-restart
	m.qrTimeoutCount = 0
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

// QuoteRef adalah referensi ke pesan yang di-quote saat agent membalas.
// Caller (ChatUseCase) sudah resolve dari quoted_id ke field-field ini.
type QuoteRef struct {
	WAMessageID string // stanza id asli
	Participant string // JID pengirim asli (DM: contact JID, group: member JID)
	RemoteJID   string // chat JID (DM: contact, group: group)
	Content     string // konten asli (text atau caption) untuk QuotedMessage
	MessageType string // domain msg type asli (untuk recompose QuotedMessage)
}

// SendText mengirim pesan teks ke JID tujuan. Jika quote != nil, pesan akan
// di-bungkus ExtendedTextMessage dengan ContextInfo agar tampil sebagai reply.
func (m *Manager) SendText(ctx context.Context, jidStr, text string, quote *QuoteRef) (string, time.Time, error) {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil {
		return "", time.Time{}, errors.New("whatsapp belum connect")
	}
	if !c.IsConnected() {
		return "", time.Time{}, errors.New("whatsapp tidak terhubung (state != connected)")
	}

	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("parse jid: %w", err)
	}

	var msg *waE2E.Message
	if quote != nil {
		msg = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:        proto.String(text),
				ContextInfo: buildQuoteContextInfo(quote),
			},
		}
	} else {
		msg = &waE2E.Message{
			Conversation: proto.String(text),
		}
	}

	resp, err := c.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("send message: %w", err)
	}
	return resp.ID, resp.Timestamp, nil
}

// buildQuoteContextInfo membentuk *waE2E.ContextInfo untuk reply.
// QuotedMessage diisi minimal (Conversation untuk text, atau pesan kosong untuk
// media — cukup agar WhatsApp render reply preview di sisi penerima).
func buildQuoteContextInfo(q *QuoteRef) *waE2E.ContextInfo {
	quoted := &waE2E.Message{}
	if q.MessageType == "text" || q.Content != "" {
		quoted.Conversation = proto.String(q.Content)
	}
	ci := &waE2E.ContextInfo{
		StanzaID:      proto.String(q.WAMessageID),
		QuotedMessage: quoted,
	}
	if q.Participant != "" {
		ci.Participant = proto.String(q.Participant)
	}
	if q.RemoteJID != "" {
		ci.RemoteJID = proto.String(q.RemoteJID)
	}
	return ci
}

// SendTyping mengirim chat presence (typing/paused) ke kontak. Dipanggil saat
// agen sedang mengetik di UI; WhatsApp akan menampilkan "typing..." di sisi
// klien.
func (m *Manager) SendTyping(ctx context.Context, jidStr string, composing bool) error {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil || !c.IsConnected() {
		return errors.New("whatsapp tidak terhubung")
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	state := types.ChatPresencePaused
	if composing {
		state = types.ChatPresenceComposing
	}
	return c.SendChatPresence(ctx, jid, state, types.ChatPresenceMediaText)
}

// SendMedia mengirim media (image/audio/video/document) ke kontak. Mengembalikan
// ID pesan & timestamp dari server WhatsApp.
//
// Caller bertanggung jawab pass `kind` yang sesuai dengan domain.MsgType*
// (image/audio/video/document). MIME type dipakai untuk metadata pesan
// (mis. "image/png", "audio/ogg").
func (m *Manager) SendMedia(
	ctx context.Context,
	jidStr, kind string,
	data []byte,
	mime, filename, caption string,
	quote *QuoteRef,
) (string, time.Time, error) {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil || !c.IsConnected() {
		return "", time.Time{}, errors.New("whatsapp tidak terhubung")
	}

	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("parse jid: %w", err)
	}

	mediaType, err := mediaTypeForKind(kind)
	if err != nil {
		return "", time.Time{}, err
	}

	resp, err := c.Upload(ctx, data, mediaType)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("upload media: %w", err)
	}

	waMsg, err := buildOutgoingMediaMessage(kind, &resp, mime, filename, caption)
	if err != nil {
		return "", time.Time{}, err
	}
	if quote != nil {
		attachQuoteToMedia(waMsg, quote)
	}

	sendResp, err := c.SendMessage(ctx, jid, waMsg)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("send media: %w", err)
	}
	return sendResp.ID, sendResp.Timestamp, nil
}

// attachQuoteToMedia menyisipkan ContextInfo (quote) ke pesan media yang sudah dibangun.
func attachQuoteToMedia(msg *waE2E.Message, q *QuoteRef) {
	ci := buildQuoteContextInfo(q)
	switch {
	case msg.GetImageMessage() != nil:
		msg.GetImageMessage().ContextInfo = ci
	case msg.GetAudioMessage() != nil:
		msg.GetAudioMessage().ContextInfo = ci
	case msg.GetVideoMessage() != nil:
		msg.GetVideoMessage().ContextInfo = ci
	case msg.GetDocumentMessage() != nil:
		msg.GetDocumentMessage().ContextInfo = ci
	}
}

func mediaTypeForKind(kind string) (whatsmeow.MediaType, error) {
	switch kind {
	case "image":
		return whatsmeow.MediaImage, nil
	case "audio":
		return whatsmeow.MediaAudio, nil
	case "video":
		return whatsmeow.MediaVideo, nil
	case "document":
		return whatsmeow.MediaDocument, nil
	default:
		return "", fmt.Errorf("unsupported media kind: %s", kind)
	}
}

func buildOutgoingMediaMessage(kind string, resp *whatsmeow.UploadResponse, mime, filename, caption string) (*waE2E.Message, error) {
	switch kind {
	case "image":
		m := &waE2E.ImageMessage{
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			Mimetype:      proto.String(mime),
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		}
		if caption != "" {
			m.Caption = proto.String(caption)
		}
		return &waE2E.Message{ImageMessage: m}, nil
	case "audio":
		m := &waE2E.AudioMessage{
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			Mimetype:      proto.String(mime),
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		}
		return &waE2E.Message{AudioMessage: m}, nil
	case "video":
		m := &waE2E.VideoMessage{
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			Mimetype:      proto.String(mime),
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		}
		if caption != "" {
			m.Caption = proto.String(caption)
		}
		return &waE2E.Message{VideoMessage: m}, nil
	case "document":
		m := &waE2E.DocumentMessage{
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			Mimetype:      proto.String(mime),
			FileName:      proto.String(filename),
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		}
		if caption != "" {
			m.Caption = proto.String(caption)
		}
		return &waE2E.Message{DocumentMessage: m}, nil
	}
	return nil, fmt.Errorf("unsupported kind: %s", kind)
}

// GetAvatarURL mengembalikan URL HTTP profile picture kontak (full size).
// Mengembalikan ("", nil) jika kontak tidak punya foto, atau privacy setting
// melarang. Caller harus tahan terhadap error transient (jaringan, dll).
func (m *Manager) GetAvatarURL(ctx context.Context, jidStr string) (string, error) {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil || !c.IsConnected() {
		return "", errors.New("whatsapp tidak terhubung")
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", fmt.Errorf("parse jid: %w", err)
	}
	info, err := c.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{Preview: false})
	if err != nil {
		// ErrProfilePictureNotSet / ErrProfilePictureUnauthorized: kontak tidak
		// expose foto. Treat sebagai non-error agar caller cukup skip.
		if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) ||
			errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) {
			return "", nil
		}
		return "", fmt.Errorf("get profile picture: %w", err)
	}
	if info == nil {
		return "", nil
	}
	return info.URL, nil
}

// SubscribePresence subscribe ke presence updates kontak (online/offline + last seen).
// WhatsApp tidak push presence kontak by default; harus subscribe per JID.
func (m *Manager) SubscribePresence(ctx context.Context, jidStr string) error {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil || !c.IsConnected() {
		return errors.New("whatsapp tidak terhubung")
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.SubscribePresence(ctx, jid)
}
