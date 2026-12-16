package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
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
	// Group lifecycle events.
	OnGroupInfo(ctx context.Context, evt *events.GroupInfo)
	OnJoinedGroup(ctx context.Context, evt *events.JoinedGroup)
	OnPicture(ctx context.Context, evt *events.Picture)
	// AppState (multi-device sync) events.
	OnPin(ctx context.Context, evt *events.Pin)
	OnMute(ctx context.Context, evt *events.Mute)
	OnArchive(ctx context.Context, evt *events.Archive)
	OnMarkChatAsRead(ctx context.Context, evt *events.MarkChatAsRead)
	OnStar(ctx context.Context, evt *events.Star)
	OnContact(ctx context.Context, evt *events.Contact)
	// Newsletter / Channel events.
	OnNewsletterJoin(ctx context.Context, evt *events.NewsletterJoin)
	OnNewsletterLeave(ctx context.Context, evt *events.NewsletterLeave)
	OnNewsletterLiveUpdate(ctx context.Context, evt *events.NewsletterLiveUpdate)
	// Call events. Dispatch cuma 2 yang kita persist: offer (call masuk) +
	// terminate (panggilan berakhir / di-decline / missed).
	OnCallOffer(ctx context.Context, evt *events.CallOffer)
	OnCallTerminate(ctx context.Context, evt *events.CallTerminate)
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
			m.resetAfterConnectError(client)
			return fmt.Errorf("connect: %w", err)
		}
		go m.listenQR(qrChan)
	} else {
		// Sudah login -> reconnect saja
		m.setState(StateConnecting)
		if err := client.Connect(); err != nil {
			m.resetAfterConnectError(client)
			return fmt.Errorf("connect: %w", err)
		}
	}
	return nil
}

// resetAfterConnectError mengembalikan state ke disconnected bila dial ke
// server WhatsApp gagal. Tanpa ini state tertinggal "qr"/"connecting" dan
// status terlihat menunggu scan padahal tidak ada QR yang akan datang.
func (m *Manager) resetAfterConnectError(client *whatsmeow.Client) {
	m.mu.Lock()
	if m.client == client {
		m.client = nil
		m.qrText = ""
		m.state = StateDisconnected
		m.lastEvt = time.Now()
	}
	m.mu.Unlock()
	m.notify("wa_disconnected", map[string]string{"reason": "connect_failed"})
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
	case *events.GroupInfo:
		m.handler.OnGroupInfo(ctx, evt)
	case *events.JoinedGroup:
		m.handler.OnJoinedGroup(ctx, evt)
	case *events.Picture:
		m.handler.OnPicture(ctx, evt)
	case *events.Pin:
		m.handler.OnPin(ctx, evt)
	case *events.Mute:
		m.handler.OnMute(ctx, evt)
	case *events.Archive:
		m.handler.OnArchive(ctx, evt)
	case *events.MarkChatAsRead:
		m.handler.OnMarkChatAsRead(ctx, evt)
	case *events.Star:
		m.handler.OnStar(ctx, evt)
	case *events.Contact:
		m.handler.OnContact(ctx, evt)
	case *events.NewsletterJoin:
		m.handler.OnNewsletterJoin(ctx, evt)
	case *events.NewsletterLeave:
		m.handler.OnNewsletterLeave(ctx, evt)
	case *events.NewsletterLiveUpdate:
		m.handler.OnNewsletterLiveUpdate(ctx, evt)
	case *events.CallOffer:
		m.handler.OnCallOffer(ctx, evt)
	case *events.CallTerminate:
		m.handler.OnCallTerminate(ctx, evt)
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

// OwnJID mengembalikan non-AD JID akun WhatsApp kita (mis. "62812...@s.whatsapp.net").
// Return string kosong kalau belum pair / belum connect. Aman dipanggil dari
// goroutine handler — pakai RLock seperti accessor lain.
func (m *Manager) OwnJID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.client == nil || m.client.Store == nil || m.client.Store.ID == nil {
		return ""
	}
	return m.client.Store.ID.ToNonAD().String()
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

// statusBroadcastJID adalah JID khusus untuk posting WhatsApp Status/Story.
var statusBroadcastJID = types.JID{User: "status", Server: "broadcast"}

// SendStatusText memposting status teks (story). Kalau backgroundARGB != 0,
// status dirender dengan background warna penuh (seperti WA "Ketik status").
// Return: wa_message_id, server timestamp, error.
func (m *Manager) SendStatusText(ctx context.Context, text string, backgroundARGB uint32) (string, time.Time, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return "", time.Time{}, err
	}
	var msg *waE2E.Message
	if backgroundARGB != 0 {
		msg = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:           proto.String(text),
				BackgroundArgb: proto.Uint32(backgroundARGB),
			},
		}
	} else {
		msg = &waE2E.Message{Conversation: proto.String(text)}
	}
	resp, err := c.SendMessage(ctx, statusBroadcastJID, msg)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("send status: %w", err)
	}
	return resp.ID, resp.Timestamp, nil
}

// SendOwnPresence mem-broadcast presence akun kita (available / unavailable)
// ke server WhatsApp. Diperlukan minimal sekali setelah connect supaya server
// tahu pushname kita; tanpa itu, kontak akan lihat "-" sebagai nama.
//
// `available` = online (kontak yang punya privilege lihat presence kita akan
// melihat avatar bawah label "online"). `unavailable` = offline.
func (m *Manager) SendOwnPresence(ctx context.Context, available bool) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	state := types.PresenceUnavailable
	if available {
		state = types.PresenceAvailable
	}
	return c.SendPresence(ctx, state)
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

// =====================================================================
// Group management wrappers
// =====================================================================

// ParticipantAction adalah aksi yang valid untuk UpdateGroupParticipants.
type ParticipantAction string

const (
	ParticipantActionAdd     ParticipantAction = "add"
	ParticipantActionRemove  ParticipantAction = "remove"
	ParticipantActionPromote ParticipantAction = "promote"
	ParticipantActionDemote  ParticipantAction = "demote"
)

// requireConnectedClient adalah helper internal: lock-free RLock + cek state +
// return *whatsmeow.Client yang siap pakai. Dipakai di hampir semua wrapper
// supaya tidak duplicate boilerplate.
func (m *Manager) requireConnectedClient() (*whatsmeow.Client, error) {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	if c == nil || !c.IsConnected() {
		return nil, errors.New("whatsapp tidak terhubung")
	}
	// Saat fase QR klien sudah tersambung ke server tapi belum login;
	// query (grup, kontak, dll.) akan menggantung sampai timeout.
	if !c.IsLoggedIn() {
		return nil, errors.New("whatsapp belum login (pindai QR dulu)")
	}
	return c, nil
}

// GetGroupInfo mengambil metadata group (nama, topic, participants, settings).
func (m *Manager) GetGroupInfo(ctx context.Context, jidStr string) (*types.GroupInfo, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return nil, fmt.Errorf("parse jid: %w", err)
	}
	if jid.Server != types.GroupServer {
		return nil, fmt.Errorf("jid bukan group: %s", jidStr)
	}
	return c.GetGroupInfo(ctx, jid)
}

// GetJoinedGroups mengambil semua group yang kita ikuti.
func (m *Manager) GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	return c.GetJoinedGroups(ctx)
}

// CreateGroup membuat group baru. participants boleh kosong (group hanya kita)
// atau berisi JID member awal. Server otomatis menambahkan kita sendiri.
func (m *Manager) CreateGroup(ctx context.Context, name string, participants []string) (*types.GroupInfo, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, errors.New("nama group wajib diisi")
	}
	jids := make([]types.JID, 0, len(participants))
	for _, p := range participants {
		j, perr := types.ParseJID(p)
		if perr != nil {
			return nil, fmt.Errorf("parse participant jid %q: %w", p, perr)
		}
		jids = append(jids, j)
	}
	req := whatsmeow.ReqCreateGroup{Name: name, Participants: jids}
	return c.CreateGroup(ctx, req)
}

// LeaveGroup keluar dari group.
func (m *Manager) LeaveGroup(ctx context.Context, jidStr string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.LeaveGroup(ctx, jid)
}

// SetGroupName mengganti nama group.
func (m *Manager) SetGroupName(ctx context.Context, jidStr, name string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.SetGroupName(ctx, jid, name)
}

// SetGroupTopic mengganti deskripsi/topic group. previousID dan newID boleh
// kosong (whatsmeow akan generate ID baru).
func (m *Manager) SetGroupTopic(ctx context.Context, jidStr, topic string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.SetGroupTopic(ctx, jid, "", "", topic)
}

// SetGroupPhoto upload foto profil group baru. Pass data=nil untuk hapus foto.
// Return picture ID baru (kalau set) atau empty string (kalau remove).
func (m *Manager) SetGroupPhoto(ctx context.Context, jidStr string, data []byte) (string, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return "", err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", fmt.Errorf("parse jid: %w", err)
	}
	return c.SetGroupPhoto(ctx, jid, data)
}

// UpdateGroupParticipants menambah / mengeluarkan / promote / demote member.
// participants list = JID lengkap (misal "62812...@s.whatsapp.net").
func (m *Manager) UpdateGroupParticipants(
	ctx context.Context,
	groupJID string,
	participants []string,
	action ParticipantAction,
) ([]types.GroupParticipant, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return nil, fmt.Errorf("parse group jid: %w", err)
	}
	jids := make([]types.JID, 0, len(participants))
	for _, p := range participants {
		j, perr := types.ParseJID(p)
		if perr != nil {
			return nil, fmt.Errorf("parse participant jid %q: %w", p, perr)
		}
		jids = append(jids, j)
	}
	var waAction whatsmeow.ParticipantChange
	switch action {
	case ParticipantActionAdd:
		waAction = whatsmeow.ParticipantChangeAdd
	case ParticipantActionRemove:
		waAction = whatsmeow.ParticipantChangeRemove
	case ParticipantActionPromote:
		waAction = whatsmeow.ParticipantChangePromote
	case ParticipantActionDemote:
		waAction = whatsmeow.ParticipantChangeDemote
	default:
		return nil, fmt.Errorf("unknown participant action: %s", action)
	}
	return c.UpdateGroupParticipants(ctx, jid, jids, waAction)
}

// GetGroupInviteLink mengambil link invite group. reset=true akan revoke link
// lama dan generate yang baru (admin only).
func (m *Manager) GetGroupInviteLink(ctx context.Context, jidStr string, reset bool) (string, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return "", err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", fmt.Errorf("parse jid: %w", err)
	}
	return c.GetGroupInviteLink(ctx, jid, reset)
}

// =====================================================================
// AppState wrappers (pin / mute / archive / mark-read)
// =====================================================================

// SendReaction mengirim reaksi emoji ke pesan. emoji="" → hapus reaksi.
// chatJID: JID chat (DM/group). senderJID: pengirim asli pesan target
// (buat DM: chatJID; group: participant JID; outgoing: own JID).
// messageID: wa_message_id target.
func (m *Manager) SendReaction(
	ctx context.Context,
	chatJIDStr, senderJIDStr, messageID, emoji string,
	fromMe bool,
) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	chatJID, err := types.ParseJID(chatJIDStr)
	if err != nil {
		return fmt.Errorf("parse chat jid: %w", err)
	}
	senderJID, err := types.ParseJID(senderJIDStr)
	if err != nil {
		return fmt.Errorf("parse sender jid: %w", err)
	}
	// ReactionMessage.Key.FromMe harus match asal pesan target.
	reaction := c.BuildReaction(chatJID, senderJID, messageID, emoji)
	if reaction.ReactionMessage != nil && reaction.ReactionMessage.Key != nil {
		v := fromMe
		reaction.ReactionMessage.Key.FromMe = &v
	}
	_, err = c.SendMessage(ctx, chatJID, reaction)
	return err
}

// GetAllSavedContacts mengembalikan semua entry address book yang tersimpan
// di device store (dipopulasikan lewat AppState contact action). Dipakai saat
// post-login untuk bulk-import nama tersimpan ke DB kita.
func (m *Manager) GetAllSavedContacts(ctx context.Context) (map[types.JID]types.ContactInfo, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	return c.Store.Contacts.GetAllContacts(ctx)
}

// SendStar mengirim AppState patch untuk star/unstar pesan. Sync ke semua
// device (WA HP, WA Web official) lewat action primary-version.
//
// chatJID: JID chat tempat pesan berada (DM / group).
// senderJID: JID pengirim asli pesan — untuk DM biasanya sama dengan chatJID
// untuk incoming, atau own JID untuk outgoing. Biar pemanggil yang tentukan.
// messageID: wa_message_id pesan target.
// fromMe: true kalau pesan outgoing kita.
// starred: true = star, false = unstar.
func (m *Manager) SendStar(
	ctx context.Context,
	chatJIDStr, senderJIDStr, messageID string,
	fromMe, starred bool,
) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	chatJID, err := types.ParseJID(chatJIDStr)
	if err != nil {
		return fmt.Errorf("parse chat jid: %w", err)
	}
	senderJID, err := types.ParseJID(senderJIDStr)
	if err != nil {
		return fmt.Errorf("parse sender jid: %w", err)
	}
	patch := appstate.BuildStar(chatJID, senderJID, messageID, fromMe, starred)
	return c.SendAppState(ctx, patch)
}

// SendPin mengirim AppState patch untuk pin/unpin chat. Sync ke semua device
// (HP + WA Web official).
func (m *Manager) SendPin(ctx context.Context, jidStr string, pin bool) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	patch := appstate.BuildPin(jid, pin)
	return c.SendAppState(ctx, patch)
}

// SendMute mengirim AppState patch untuk mute/unmute chat sampai timestamp
// tertentu. until=nil berarti UNMUTE. Forever = waktu jauh di masa depan
// (mis. tahun 2099); kita biarkan caller yang tentukan.
func (m *Manager) SendMute(ctx context.Context, jidStr string, until *time.Time) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	if until == nil {
		patch := appstate.BuildMute(jid, false, 0)
		return c.SendAppState(ctx, patch)
	}
	// Whatsmeow BuildMuteAbs accepts unix-millis pointer; convert.
	ms := until.UnixMilli()
	patch := appstate.BuildMuteAbs(jid, true, &ms)
	return c.SendAppState(ctx, patch)
}

// SendArchive mengirim AppState patch untuk archive/unarchive chat. Butuh
// referensi pesan terakhir di chat. Kalau tidak ada (chat baru/empty),
// pass lastMessageTs = time.Time{} dan lastMessageKey = nil.
func (m *Manager) SendArchive(
	ctx context.Context,
	jidStr string,
	archive bool,
	lastMessageTs time.Time,
	lastMessageID string,
	lastMessageFromMe bool,
) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	patch := appstate.BuildArchive(jid, archive, lastMessageTs, buildMessageKey(jid, lastMessageID, lastMessageFromMe))
	return c.SendAppState(ctx, patch)
}

// SendMarkChatAsRead set marker baca pada chat (mempropagasi read state ke
// device lain via app state). Setara dengan tap "Mark as read" di WA HP.
func (m *Manager) SendMarkChatAsRead(
	ctx context.Context,
	jidStr string,
	read bool,
	lastMessageTs time.Time,
	lastMessageID string,
	lastMessageFromMe bool,
) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	patch := appstate.BuildMarkChatAsRead(jid, read, lastMessageTs, buildMessageKey(jid, lastMessageID, lastMessageFromMe))
	return c.SendAppState(ctx, patch)
}

// buildMessageKey membuat *waCommon.MessageKey untuk app-state patches yang
// butuh referensi pesan terakhir (BuildArchive, BuildMarkChatAsRead). Kalau
// id="" return nil (skip — whatsmeow tetap terima patch tanpa key untuk chat
// kosong).
func buildMessageKey(chat types.JID, id string, fromMe bool) *waCommon.MessageKey {
	if id == "" {
		return nil
	}
	remote := chat.String()
	idCopy := id
	fromMeCopy := fromMe
	return &waCommon.MessageKey{
		RemoteJID: &remote,
		FromMe:    &fromMeCopy,
		ID:        &idCopy,
	}
}

// JoinGroupWithLink ikut group via invite code (tanpa prefix "https://chat.whatsapp.com/").
// Return JID group yang baru dimasuki.
func (m *Manager) JoinGroupWithLink(ctx context.Context, code string) (string, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return "", err
	}
	// Strip prefix umum kalau user copy full URL.
	const prefix = "https://chat.whatsapp.com/"
	if len(code) > len(prefix) && code[:len(prefix)] == prefix {
		code = code[len(prefix):]
	}
	jid, err := c.JoinGroupWithLink(ctx, code)
	if err != nil {
		return "", err
	}
	return jid.String(), nil
}

// =====================================================================
// Newsletter / Channel wrappers
// =====================================================================

// GetSubscribedNewsletters mengembalikan semua channel yang di-follow user.
// Dipakai saat post-login untuk sync ke tabel contacts.
func (m *Manager) GetSubscribedNewsletters(ctx context.Context) ([]*types.NewsletterMetadata, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	return c.GetSubscribedNewsletters(ctx)
}

// GetNewsletterInfo fetch metadata channel berdasarkan JID.
func (m *Manager) GetNewsletterInfo(ctx context.Context, jidStr string) (*types.NewsletterMetadata, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return nil, fmt.Errorf("parse jid: %w", err)
	}
	return c.GetNewsletterInfo(ctx, jid)
}

// GetNewsletterInfoWithInvite fetch metadata channel via invite code (tanpa
// follow). Pakai untuk preview sebelum FollowNewsletter.
func (m *Manager) GetNewsletterInfoWithInvite(ctx context.Context, code string) (*types.NewsletterMetadata, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	const prefix = "https://whatsapp.com/channel/"
	if len(code) > len(prefix) && code[:len(prefix)] == prefix {
		code = code[len(prefix):]
	}
	return c.GetNewsletterInfoWithInvite(ctx, code)
}

// FollowNewsletter subscribe ke channel by JID.
func (m *Manager) FollowNewsletter(ctx context.Context, jidStr string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.FollowNewsletter(ctx, jid)
}

// UnfollowNewsletter unsubscribe dari channel.
func (m *Manager) UnfollowNewsletter(ctx context.Context, jidStr string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return fmt.Errorf("parse jid: %w", err)
	}
	return c.UnfollowNewsletter(ctx, jid)
}

// GetBusinessProfile fetch profil business account WhatsApp (alamat, email,
// kategori, jam operasional). Return nil + nil error kalau bukan business
// account.
func (m *Manager) GetBusinessProfile(ctx context.Context, jidStr string) (*types.BusinessProfile, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return nil, fmt.Errorf("parse jid: %w", err)
	}
	return c.GetBusinessProfile(ctx, jid)
}

// SubscribeNewsletterLiveUpdates mendaftarkan klien untuk menerima event
// NewsletterLiveUpdate dari channel ini. Return durasi validitas subscription
// — caller harus re-subscribe sebelum durasi habis.
func (m *Manager) SubscribeNewsletterLiveUpdates(ctx context.Context, jidStr string) (time.Duration, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return 0, err
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return 0, fmt.Errorf("parse jid: %w", err)
	}
	return c.NewsletterSubscribeLiveUpdates(ctx, jid)
}

// NumberCheck adalah hasil pengecekan satu nomor ke server WhatsApp.
type NumberCheck struct {
	Query string // nomor yang ditanyakan (digit saja)
	JID   string // JID terdaftar (kosong kalau tidak terdaftar)
	IsIn  bool   // true kalau nomor punya akun WhatsApp
}

// CheckNumbers menanyakan ke server WhatsApp apakah nomor-nomor berikut
// terdaftar. Input digit saja dengan kode negara (mis. "62812...").
func (m *Manager) CheckNumbers(ctx context.Context, phones []string) ([]NumberCheck, error) {
	c, err := m.requireConnectedClient()
	if err != nil {
		return nil, err
	}
	queries := make([]string, len(phones))
	for i, p := range phones {
		queries[i] = "+" + p
	}
	resp, err := c.IsOnWhatsApp(ctx, queries)
	if err != nil {
		return nil, fmt.Errorf("is on whatsapp: %w", err)
	}
	out := make([]NumberCheck, 0, len(resp))
	for _, r := range resp {
		nc := NumberCheck{Query: strings.TrimPrefix(r.Query, "+"), IsIn: r.IsIn}
		if r.IsIn && !r.JID.IsEmpty() {
			nc.JID = r.JID.ToNonAD().String()
		}
		out = append(out, nc)
	}
	return out, nil
}

// MarkMessagesRead mengirim tanda baca (centang biru) untuk pesan-pesan
// tertentu di satu chat. sender wajib untuk grup (JID pengirim pesan).
func (m *Manager) MarkMessagesRead(ctx context.Context, chatJID, senderJID string, ids []string) error {
	c, err := m.requireConnectedClient()
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return fmt.Errorf("parse chat jid: %w", err)
	}
	sender := chat
	if senderJID != "" {
		if sender, err = types.ParseJID(senderJID); err != nil {
			return fmt.Errorf("parse sender jid: %w", err)
		}
	}
	msgIDs := make([]types.MessageID, len(ids))
	for i, id := range ids {
		msgIDs[i] = types.MessageID(id)
	}
	return c.MarkRead(ctx, msgIDs, time.Now(), chat, sender)
}

// HasClient true bila klien whatsmeow masih ada (tersambung atau sedang
// menyambung ulang). Dipakai lapisan WAHA untuk membedakan STARTING dan STOPPED.
func (m *Manager) HasClient() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client != nil
}
