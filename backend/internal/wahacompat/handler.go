package wahacompat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/routing"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// maxMediaBytes membatasi ukuran file yang diterima/diunduh untuk dikirim.
const maxMediaBytes = 64 << 20

// WhatsApp adalah bagian Manager yang dipakai lapisan ini.
type WhatsApp interface {
	Status() whatsapp.Status
	HasClient() bool
	Connect(ctx context.Context) error
	Disconnect()
	Logout(ctx context.Context) error
	CheckNumbers(ctx context.Context, phones []string) ([]whatsapp.NumberCheck, error)
	MarkMessagesRead(ctx context.Context, chatJID, senderJID string, ids []string) error
	SendTyping(ctx context.Context, jid string, composing bool) error
}

// Sender mengirim pesan dan mencatatnya di inbox (ChatUseCase).
type Sender interface {
	SendTextToJID(ctx context.Context, jid, text, replyToWAID string) (*domain.Message, *domain.Contact, error)
	SendMediaToJID(ctx context.Context, jid, kind string, data []byte, mime, filename, caption, replyToWAID string) (*domain.Message, *domain.Contact, error)
}

// Options untuk Handler.
type Options struct {
	Session string // satu-satunya nama sesi yang dilayani (default "default")
	APIKey  APIKey
	WA      WhatsApp
	Sender  Sender
	Limiter *SendLimiter
	// GroupLimiter dipakai untuk kiriman yang dialihkan/disalin ke grup
	// (biasanya lebih lambat). nil = pakai Limiter.
	GroupLimiter *SendLimiter
	Router       Router // nil = tanpa aturan rute
	Store        *ConfigStore
	HTTPClient   *http.Client // untuk mengunduh file.url
	StartedAt    time.Time
}

// Handler melayani endpoint gaya WAHA.
type Handler struct {
	opt Options
}

// NewHandler membuat handler.
func NewHandler(opt Options) *Handler {
	if opt.Session == "" {
		opt.Session = "default"
	}
	if opt.HTTPClient == nil {
		opt.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if opt.StartedAt.IsZero() {
		opt.StartedAt = time.Now()
	}
	return &Handler{opt: opt}
}

// Routes merangkai router lengkap (dipasang di listener tersendiri).
func (h *Handler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	// Kiriman bisa antre di SendLimiter; beri waktu lebih dari API dashboard.
	r.Use(middleware.Timeout(90 * time.Second))

	r.Get("/ping", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"message": "pong"})
	})
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "info": map[string]any{}, "error": map[string]any{}, "details": map[string]any{}})
	})

	r.Group(func(p chi.Router) {
		p.Use(h.opt.APIKey.Middleware)

		p.Get("/api/server/version", h.version)
		p.Get("/api/version", h.version)
		p.Get("/api/server/status", h.serverStatus)

		p.Get("/api/sessions", h.listSessions)
		p.Post("/api/sessions", h.createSession)
		// Bentuk lama (deprecated) yang masih dipakai sebagian klien.
		p.Post("/api/sessions/start", h.legacyStart)
		p.Post("/api/sessions/stop", h.legacyStop)
		p.Post("/api/sessions/logout", h.legacyLogout)

		p.Get("/api/sessions/{session}", h.getSession)
		p.Put("/api/sessions/{session}", h.updateSession)
		p.Delete("/api/sessions/{session}", h.deleteSession)
		p.Get("/api/sessions/{session}/me", h.getMe)
		p.Post("/api/sessions/{session}/start", h.startSession)
		p.Post("/api/sessions/{session}/stop", h.stopSession)
		p.Post("/api/sessions/{session}/restart", h.restartSession)
		p.Post("/api/sessions/{session}/logout", h.logoutSession)

		p.Get("/api/{session}/auth/qr", h.qr)
		p.Post("/api/{session}/auth/request-code", h.requestCode)
		p.Get("/api/screenshot", h.screenshot)

		p.Post("/api/sendText", h.sendText)
		p.Get("/api/sendText", h.sendTextQuery)
		p.Post("/api/sendImage", h.sendMedia("image"))
		p.Post("/api/sendFile", h.sendMedia("document"))
		p.Post("/api/sendVideo", h.sendMedia("video"))
		p.Post("/api/sendVoice", h.sendMedia("audio"))
		p.Post("/api/sendSeen", h.sendSeen)
		p.Post("/api/startTyping", h.typing(true))
		p.Post("/api/stopTyping", h.typing(false))
		p.Post("/api/{session}/presence", h.presence)

		p.Get("/api/contacts/check-exists", h.checkExists)
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("Cannot %s %s", r.Method, r.URL.Path))
	})
	return r
}

// ---------- sesi ----------

// sessionOK memeriksa nama sesi; kosong berarti sesi default.
func (h *Handler) sessionOK(w http.ResponseWriter, name string) bool {
	if name == "" || name == h.opt.Session {
		return true
	}
	writeErr(w, http.StatusNotFound, fmt.Sprintf("Session '%s' not found", name))
	return false
}

func (h *Handler) status() string {
	return MapState(h.opt.WA.Status().State, h.opt.WA.HasClient())
}

// Me mengembalikan akun yang tersambung atau nil.
func (h *Handler) Me() *Me {
	st := h.opt.WA.Status()
	if st.Phone == "" {
		return nil
	}
	return &Me{ID: st.Phone + "@" + wahaUserServer, PushName: st.PushName}
}

// StatusString dipakai Dispatcher untuk event session.status.
func (h *Handler) StatusString() string { return h.status() }

func (h *Handler) session() Session {
	cfg := SessionConfig{}
	if h.opt.Store != nil {
		cfg = h.opt.Store.Get(h.opt.Session)
	}
	var me *Me
	if h.status() == StatusWorking {
		me = h.Me()
	}
	return Session{
		Name:   h.opt.Session,
		Status: h.status(),
		Config: &cfg,
		Me:     me,
		Engine: map[string]any{"engine": engineName},
	}
}

func (h *Handler) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": compatVersion, "engine": engineName, "tier": compatTier, "browser": nil,
	})
}

func (h *Handler) serverStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"startTimestamp": h.opt.StartedAt.UnixMilli(),
		"uptime":         time.Since(h.opt.StartedAt).Milliseconds(),
	})
}

func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	s := h.session()
	// Tanpa ?all=true WAHA tidak menampilkan sesi STOPPED.
	if s.Status == StatusStopped && r.URL.Query().Get("all") != "true" {
		writeJSON(w, http.StatusOK, []Session{})
		return
	}
	writeJSON(w, http.StatusOK, []Session{s})
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	writeJSON(w, http.StatusOK, h.session())
}

func (h *Handler) getMe(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	if h.status() != StatusWorking {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, h.Me())
}

type sessionBody struct {
	Name   string         `json:"name"`
	Config *SessionConfig `json:"config"`
	Start  *bool          `json:"start"`
	Logout bool           `json:"logout"`
}

func decode(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (h *Handler) saveConfig(w http.ResponseWriter, cfg *SessionConfig) bool {
	if cfg == nil || h.opt.Store == nil {
		return true
	}
	for _, wh := range cfg.Webhooks {
		if err := validWebhookURL(wh.URL); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return false
		}
	}
	if err := h.opt.Store.Set(h.opt.Session, *cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal menyimpan config sesi")
		log.Printf("[waha] simpan config: %v", err)
		return false
	}
	return true
}

func validWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("webhook url tidak valid: %q", raw)
	}
	return nil
}

func (h *Handler) connect() {
	// Connect memakai context sendiri: sesi harus tetap hidup setelah
	// permintaan HTTP selesai.
	if err := h.opt.WA.Connect(context.Background()); err != nil {
		log.Printf("[waha] start sesi: %v", err)
	}
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	var b sessionBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if !h.sessionOK(w, b.Name) || !h.saveConfig(w, b.Config) {
		return
	}
	if b.Start == nil || *b.Start {
		h.connect()
	}
	writeJSON(w, http.StatusCreated, h.session())
}

func (h *Handler) updateSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	var b sessionBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if b.Config == nil {
		b.Config = &SessionConfig{}
	}
	if !h.saveConfig(w, b.Config) {
		return
	}
	// Config yang dipakai di sini hanya webhook, jadi sesi WhatsApp tidak
	// perlu di-restart seperti di WAHA asli.
	writeJSON(w, http.StatusOK, h.session())
}

func (h *Handler) deleteSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	if h.status() == StatusWorking {
		if err := h.opt.WA.Logout(r.Context()); err != nil {
			log.Printf("[waha] logout saat delete: %v", err)
		}
	}
	h.opt.WA.Disconnect()
	if h.opt.Store != nil {
		_ = h.opt.Store.Delete(h.opt.Session)
	}
	writeJSON(w, http.StatusOK, h.session())
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	h.connect()
	writeJSON(w, http.StatusCreated, h.session())
}

func (h *Handler) stopSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	h.opt.WA.Disconnect()
	writeJSON(w, http.StatusCreated, h.session())
}

func (h *Handler) restartSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	h.opt.WA.Disconnect()
	h.connect()
	writeJSON(w, http.StatusCreated, h.session())
}

func (h *Handler) logoutSession(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	h.logoutAndRestart(r.Context())
	writeJSON(w, http.StatusCreated, h.session())
}

// logoutAndRestart keluar dari akun lalu memulai sesi baru (QR baru),
// sama seperti WAHA yang membiarkan sesi tetap berjalan setelah logout.
func (h *Handler) logoutAndRestart(ctx context.Context) {
	if err := h.opt.WA.Logout(ctx); err != nil {
		log.Printf("[waha] logout: %v", err)
	}
	h.connect()
}

func (h *Handler) legacyStart(w http.ResponseWriter, r *http.Request) {
	h.createSession(w, r)
}

func (h *Handler) legacyStop(w http.ResponseWriter, r *http.Request) {
	var b sessionBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if !h.sessionOK(w, b.Name) {
		return
	}
	if b.Logout {
		if err := h.opt.WA.Logout(r.Context()); err != nil {
			log.Printf("[waha] logout: %v", err)
		}
	}
	h.opt.WA.Disconnect()
	writeJSON(w, http.StatusCreated, h.session())
}

func (h *Handler) legacyLogout(w http.ResponseWriter, r *http.Request) {
	var b sessionBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if !h.sessionOK(w, b.Name) {
		return
	}
	h.logoutAndRestart(r.Context())
	writeJSON(w, http.StatusCreated, h.session())
}

// ---------- QR ----------

func (h *Handler) qr(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	h.writeQR(w, r)
}

func (h *Handler) screenshot(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, r.URL.Query().Get("session")) {
		return
	}
	h.writeQR(w, r)
}

func (h *Handler) writeQR(w http.ResponseWriter, r *http.Request) {
	st := h.opt.WA.Status()
	if st.QR == "" || h.status() != StatusScanQR {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("Session status is not as expected. Try again later or restart the session. Session status: %s, expected: [SCAN_QR_CODE]", h.status()))
		return
	}
	if r.URL.Query().Get("format") == "raw" {
		writeJSON(w, http.StatusOK, map[string]string{"value": st.QR})
		return
	}
	png, err := qrcode.Encode(st.QR, qrcode.Medium, 512)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat gambar QR")
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		writeJSON(w, http.StatusOK, map[string]string{
			"mimetype": "image/png",
			"data":     base64.StdEncoding.EncodeToString(png),
		})
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (h *Handler) requestCode(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOK(w, chi.URLParam(r, "session")) {
		return
	}
	writeErr(w, http.StatusNotImplemented, "Login dengan kode belum didukung; pindai QR dari /api/{session}/auth/qr")
}

// ---------- kirim ----------

type sendBody struct {
	Session string    `json:"session"`
	ChatID  string    `json:"chatId"`
	Text    string    `json:"text"`
	Caption string    `json:"caption"`
	ReplyTo string    `json:"reply_to"`
	File    *fileBody `json:"file"`
}

type fileBody struct {
	Mimetype string `json:"mimetype"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Data     string `json:"data"`
}

// readyToSend memeriksa sesi, status, dan chatId; mengembalikan JID.
func (h *Handler) readyToSend(w http.ResponseWriter, session, chatID string) (string, bool) {
	if !h.sessionOK(w, session) {
		return "", false
	}
	if st := h.status(); st != StatusWorking {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("Session status is not as expected. Try again later or restart the session. Session status: %s, expected: [WORKING]", st))
		return "", false
	}
	jid, err := ToJID(chatID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return jid, true
}

func (h *Handler) waitTurn(w http.ResponseWriter, r *http.Request) bool {
	if h.opt.Limiter == nil {
		return true
	}
	if err := h.opt.Limiter.Wait(r.Context()); err != nil {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, ErrRateLimited.Error())
		return false
	}
	return true
}

func (h *Handler) sendText(w http.ResponseWriter, r *http.Request) {
	var b sendBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	h.doSendText(w, r, b)
}

// sendTextQuery: GET /api/sendText?phone=&text=&session= (bentuk lama).
func (h *Handler) sendTextQuery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	chatID := q.Get("chatId")
	if chatID == "" {
		chatID = q.Get("phone")
	}
	h.doSendText(w, r, sendBody{Session: q.Get("session"), ChatID: chatID, Text: q.Get("text")})
}

func (h *Handler) doSendText(w http.ResponseWriter, r *http.Request, b sendBody) {
	if strings.TrimSpace(b.Text) == "" {
		writeErr(w, http.StatusBadRequest, "text wajib diisi")
		return
	}
	jid, ok := h.readyToSend(w, b.Session, b.ChatID)
	if !ok {
		return
	}
	plan := h.plan(r.Context(), jid, b.Text)
	sendJID, text, replyTo, lim := jid, b.Text, ParseMessageID(b.ReplyTo), h.opt.Limiter
	if rd := plan.Redirect; rd != nil {
		// Nomor alias: kirim ke grup. Klien tetap melihat kiriman ke nomor
		// yang ia minta; balasan (reply_to) tidak berlaku di grup tujuan.
		sendJID, text, replyTo, lim = rd.TargetJID, textFor(rd, b.Text), "", h.groupLimiter()
	}
	if !waitWith(w, r, lim) {
		return
	}
	msg, contact, err := h.opt.Sender.SendTextToJID(r.Context(), sendJID, text, replyTo)
	if plan.Redirect != nil {
		h.logRoute(r.Context(), plan.Redirect, routing.KindRedirect, jid, msg, err)
	}
	if err != nil {
		log.Printf("[waha] sendText ke %s: %v", sendJID, err)
		writeErr(w, http.StatusInternalServerError, "gagal mengirim pesan: "+err.Error())
		return
	}
	if plan.Redirect != nil {
		contact = &domain.Contact{ID: contact.ID, JID: jid}
	}
	h.sendCopies(plan.Copies, jid, b.Text)
	writeJSON(w, http.StatusCreated, h.sentPayload(msg, contact))
}

func (h *Handler) sendMedia(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b sendBody
		if err := decodeLarge(io.LimitReader(r.Body, maxMediaBytes*2), &b); err != nil {
			writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
			return
		}
		if b.File == nil {
			writeErr(w, http.StatusBadRequest, "file wajib diisi (url atau data)")
			return
		}
		jid, ok := h.readyToSend(w, b.Session, b.ChatID)
		if !ok {
			return
		}
		data, mime, err := h.loadFile(r.Context(), b.File)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		filename := b.File.Filename
		if filename == "" && kind == "document" {
			filename = "file"
		}
		if !h.waitTurn(w, r) {
			return
		}
		caption := b.Caption
		if caption == "" {
			caption = b.Text
		}
		msg, contact, err := h.opt.Sender.SendMediaToJID(r.Context(), jid, kind, data, mime, filename, caption, ParseMessageID(b.ReplyTo))
		if err != nil {
			log.Printf("[waha] send %s ke %s: %v", kind, jid, err)
			writeErr(w, http.StatusInternalServerError, "gagal mengirim file: "+err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, h.sentPayload(msg, contact))
	}
}

// decode versi body media (lebih besar dari batas 1 MiB JSON biasa).
func decodeLarge(body io.Reader, v any) error {
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (h *Handler) loadFile(ctx context.Context, f *fileBody) ([]byte, string, error) {
	mime := f.Mimetype
	switch {
	case f.Data != "":
		raw := f.Data
		if strings.HasPrefix(raw, "data:") {
			// data:image/png;base64,....
			if head, rest, ok := strings.Cut(raw, ","); ok {
				if mime == "" {
					mime = strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64")
				}
				raw = rest
			}
		}
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, "", errors.New("file.data bukan base64 yang valid")
		}
		if len(b) > maxMediaBytes {
			return nil, "", errors.New("file terlalu besar")
		}
		if mime == "" {
			mime = http.DetectContentType(b)
		}
		return b, mime, nil
	case f.URL != "":
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, "", errors.New("file.url harus http atau https")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
		if err != nil {
			return nil, "", err
		}
		resp, err := h.opt.HTTPClient.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("gagal mengunduh file.url: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("gagal mengunduh file.url: status %d", resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaBytes+1))
		if err != nil {
			return nil, "", fmt.Errorf("gagal mengunduh file.url: %v", err)
		}
		if len(b) > maxMediaBytes {
			return nil, "", errors.New("file terlalu besar")
		}
		if mime == "" {
			mime = resp.Header.Get("Content-Type")
		}
		if mime == "" {
			mime = http.DetectContentType(b)
		}
		return b, mime, nil
	}
	return nil, "", errors.New("file wajib berisi url atau data")
}

// sentPayload membentuk respons kirim. WAHA tidak mendokumentasikan bentuk
// respons sendText; kita kembalikan objek pesan yang sama dengan payload
// webhook, ditambah "key" gaya engine NOWEB/GOWS.
func (h *Handler) sentPayload(msg *domain.Message, contact *domain.Contact) map[string]any {
	own := ""
	if me := h.Me(); me != nil {
		own = me.ID
	}
	p := BuildMessagePayload(msg, contact, "api", own)
	waID := ""
	if msg.WAMessageID != nil {
		waID = *msg.WAMessageID
	}
	p["key"] = map[string]any{"remoteJid": contact.JID, "fromMe": true, "id": waID}
	return p
}

// ---------- lain-lain ----------

func (h *Handler) sendSeen(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Session     string   `json:"session"`
		ChatID      string   `json:"chatId"`
		MessageID   string   `json:"messageId"`
		MessageIDs  []string `json:"messageIds"`
		Participant string   `json:"participant"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	jid, ok := h.readyToSend(w, b.Session, b.ChatID)
	if !ok {
		return
	}
	ids := make([]string, 0, len(b.MessageIDs)+1)
	if b.MessageID != "" {
		ids = append(ids, ParseMessageID(b.MessageID))
	}
	for _, id := range b.MessageIDs {
		ids = append(ids, ParseMessageID(id))
	}
	sender := ""
	if b.Participant != "" {
		var err error
		if sender, err = ToJID(b.Participant); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := h.opt.WA.MarkMessagesRead(r.Context(), jid, sender, ids); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{})
}

func (h *Handler) typing(composing bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Session string `json:"session"`
			ChatID  string `json:"chatId"`
		}
		if err := decode(r, &b); err != nil {
			writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
			return
		}
		h.doTyping(w, r, b.Session, b.ChatID, composing)
	}
}

func (h *Handler) presence(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ChatID   string `json:"chatId"`
		Presence string `json:"presence"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	switch b.Presence {
	case "typing", "recording":
		h.doTyping(w, r, chi.URLParam(r, "session"), b.ChatID, true)
	case "paused":
		h.doTyping(w, r, chi.URLParam(r, "session"), b.ChatID, false)
	default:
		// online/offline untuk akun sendiri: tidak diubah lewat API ini.
		if h.sessionOK(w, chi.URLParam(r, "session")) {
			writeJSON(w, http.StatusCreated, map[string]any{})
		}
	}
}

func (h *Handler) doTyping(w http.ResponseWriter, r *http.Request, session, chatID string, composing bool) {
	jid, ok := h.readyToSend(w, session, chatID)
	if !ok {
		return
	}
	if err := h.opt.WA.SendTyping(r.Context(), jid, composing); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{})
}

func (h *Handler) checkExists(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !h.sessionOK(w, q.Get("session")) {
		return
	}
	if st := h.status(); st != StatusWorking {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("Session status is not as expected. Try again later or restart the session. Session status: %s, expected: [WORKING]", st))
		return
	}
	raw := q.Get("phone")
	raw, _, _ = strings.Cut(raw, "@")
	phone, err := NormalizePhone(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "phone tidak valid: pakai kode negara, mis. 628123456789")
		return
	}
	res, err := h.opt.WA.CheckNumbers(r.Context(), []string{phone})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{"numberExists": false, "chatId": nil, "pn": nil}
	for _, c := range res {
		if c.IsIn && c.JID != "" {
			out["numberExists"] = true
			out["chatId"] = FromJID(c.JID)
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}
