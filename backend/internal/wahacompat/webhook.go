package wahacompat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// Nama event WAHA yang dikirim lapisan ini.
const (
	EventMessage       = "message"     // pesan masuk (bukan dari kita)
	EventMessageAny    = "message.any" // semua pesan, termasuk kiriman kita
	EventMessageAck    = "message.ack"
	EventSessionStatus = "session.status"
)

// AckResolver mencari chat JID untuk satu wa_message_id (dipakai event
// message.ack, karena receipt dari Manager hanya membawa ID pesan).
type AckResolver func(ctx context.Context, waID string) (chatJID string, ok bool)

// WebhookOptions mengatur Dispatcher.
type WebhookOptions struct {
	Session  string          // nama sesi yang dilaporkan (mis. "default")
	Global   []WebhookConfig // dari env WHATSAPP_HOOK_*
	Store    *ConfigStore    // webhooks per sesi dari POST/PUT /api/sessions
	MeFn     func() *Me
	StatusFn func() string
	AckFn    AckResolver
	Client   *http.Client
	Workers  int
	Queue    int
}

// Dispatcher meneruskan event inbox ke webhook gaya WAHA. Ia memenuhi
// whatsapp.Notifier, jadi dipasang berdampingan dengan hub WebSocket.
// Notify tidak pernah memblokir: event masuk antrean dan dikirim worker.
type Dispatcher struct {
	opt   WebhookOptions
	queue chan job

	mu         sync.Mutex
	lastStatus string

	sleep func(ctx context.Context, d time.Duration) error
}

type job struct {
	target WebhookConfig
	event  string
	body   []byte
}

// NewDispatcher membuat dispatcher; panggil Start untuk menjalankan worker.
func NewDispatcher(opt WebhookOptions) *Dispatcher {
	if opt.Client == nil {
		opt.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if opt.Workers <= 0 {
		opt.Workers = 2
	}
	if opt.Queue <= 0 {
		opt.Queue = 1000
	}
	return &Dispatcher{opt: opt, queue: make(chan job, opt.Queue), sleep: sleepCtx}
}

// Start menjalankan worker sampai ctx selesai.
func (d *Dispatcher) Start(ctx context.Context) {
	for range d.opt.Workers {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-d.queue:
					d.deliver(ctx, j)
				}
			}
		}()
	}
}

// Notify menerima event internal (nama event WebSocket hub) dan
// menerjemahkannya ke event WAHA.
func (d *Dispatcher) Notify(eventType string, data any) {
	switch eventType {
	case "message_in", "message_out":
		m, ok := data.(map[string]any)
		if !ok {
			return
		}
		msg, _ := m["message"].(*domain.Message)
		contact, _ := m["contact"].(*domain.Contact)
		source, _ := m["source"].(string)
		if msg == nil || contact == nil || msg.WAMessageID == nil {
			return
		}
		if msg.MessageType == domain.MsgTypeCall || contact.IsNewsletter {
			return
		}
		payload := d.messagePayload(msg, contact, source)
		if !msg.IsFromMe {
			d.emit(EventMessage, payload)
		}
		d.emit(EventMessageAny, payload)
	case "delivery_status":
		if !d.wanted(EventMessageAck) {
			return
		}
		m, ok := data.(map[string]any)
		if !ok {
			return
		}
		ids, _ := m["message_ids"].([]string)
		status, _ := m["status"].(string)
		ack, name := ackFor(status)
		// ackPayload melakukan lookup DB; jangan blokir handler whatsmeow.
		go func() {
			for _, id := range ids {
				d.emit(EventMessageAck, d.ackPayload(id, ack, name))
			}
		}()
	case "qr", "wa_connected", "wa_disconnected", "wa_logged_out":
		if d.opt.StatusFn == nil {
			return
		}
		st := d.opt.StatusFn()
		if eventType == "qr" {
			st = StatusScanQR
		}
		d.mu.Lock()
		changed := st != d.lastStatus
		d.lastStatus = st
		d.mu.Unlock()
		if changed {
			d.emit(EventSessionStatus, map[string]any{"name": d.opt.Session, "status": st})
		}
	}
}

func (d *Dispatcher) me() *Me {
	if d.opt.MeFn == nil {
		return nil
	}
	return d.opt.MeFn()
}

func (d *Dispatcher) messagePayload(msg *domain.Message, contact *domain.Contact, source string) map[string]any {
	own := ""
	if me := d.me(); me != nil {
		own = me.ID
	}
	return BuildMessagePayload(msg, contact, source, own)
}

// BuildMessagePayload membentuk objek pesan gaya WAHA (dipakai webhook dan
// respons kirim). own adalah chatId akun sendiri (628xx@c.us).
func BuildMessagePayload(msg *domain.Message, contact *domain.Contact, source, own string) map[string]any {
	chatID := FromJID(contact.JID)
	from, to := chatID, own
	if msg.IsFromMe {
		from, to = own, chatID
	}
	if contact.IsGroup {
		// WAHA: di grup, from = ID grup, participant = pengirim.
		from = chatID
	}
	if source == "" {
		source = "app"
	}
	body := ""
	if msg.Content != nil {
		body = *msg.Content
	}
	ack, ackName := ackFor(msg.DeliveryStatus)
	if !msg.IsFromMe {
		ack, ackName = 2, "DEVICE"
	}
	p := map[string]any{
		"id":        SerializeMessageID(msg.IsFromMe, chatID, *msg.WAMessageID),
		"timestamp": msg.Timestamp.Unix(),
		"from":      from,
		"fromMe":    msg.IsFromMe,
		"source":    source,
		"to":        to,
		"body":      body,
		"hasMedia":  isMedia(msg.MessageType),
		"ack":       ack,
		"ackName":   ackName,
		"vCards":    []string{},
	}
	if contact.IsGroup {
		participant := own
		if !msg.IsFromMe && msg.ParticipantJID != nil {
			participant = FromJID(*msg.ParticipantJID)
		}
		p["participant"] = participant
	}
	if isMedia(msg.MessageType) {
		mime := ""
		if msg.MediaMime != nil {
			mime = *msg.MediaMime
		}
		// URL media inbox butuh login dashboard, jadi tidak dibagikan.
		p["media"] = map[string]any{"url": nil, "mimetype": mime, "filename": nil, "error": nil}
	} else {
		p["media"] = nil
	}
	data := map[string]any{"type": msg.MessageType}
	if !msg.IsFromMe {
		name := msg.ParticipantPushName
		if name == nil {
			name = contact.PushName
		}
		if name != nil {
			data["notifyName"] = *name
		}
	}
	p["_data"] = data
	return p
}

func (d *Dispatcher) ackPayload(waID string, ack int, ackName string) map[string]any {
	p := map[string]any{"id": waID, "fromMe": true, "ack": ack, "ackName": ackName}
	if d.opt.AckFn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if chat, ok := d.opt.AckFn(ctx, waID); ok {
			chatID := FromJID(chat)
			p["id"] = SerializeMessageID(true, chatID, waID)
			p["from"] = chatID
			p["to"] = chatID
			p["participant"] = nil
		}
	}
	return p
}

func ackFor(status string) (int, string) {
	switch status {
	case domain.DeliveryFailed:
		return -1, "ERROR"
	case domain.DeliveryPending:
		return 0, "PENDING"
	case domain.DeliveryDelivered:
		return 2, "DEVICE"
	case domain.DeliveryRead:
		return 3, "READ"
	case domain.DeliveryPlayed:
		return 4, "PLAYED"
	}
	return 1, "SERVER"
}

func isMedia(t string) bool {
	switch t {
	case domain.MsgTypeImage, domain.MsgTypeAudio, domain.MsgTypeVideo, domain.MsgTypeDocument, domain.MsgTypeSticker:
		return true
	}
	return false
}

// targets mengembalikan semua webhook (global + per sesi).
func (d *Dispatcher) targets() []WebhookConfig {
	out := slices.Clone(d.opt.Global)
	if d.opt.Store != nil {
		out = append(out, d.opt.Store.Get(d.opt.Session).Webhooks...)
	}
	return out
}

func (d *Dispatcher) wanted(event string) bool {
	for _, t := range d.targets() {
		if subscribes(t, event) {
			return true
		}
	}
	return false
}

func subscribes(t WebhookConfig, event string) bool {
	return t.URL != "" && (slices.Contains(t.Events, "*") || slices.Contains(t.Events, event))
}

func (d *Dispatcher) emit(event string, payload any) {
	var body []byte
	for _, t := range d.targets() {
		if !subscribes(t, event) {
			continue
		}
		if body == nil {
			var err error
			body, err = json.Marshal(d.envelope(event, payload))
			if err != nil {
				log.Printf("[waha-webhook] marshal %s: %v", event, err)
				return
			}
		}
		select {
		case d.queue <- job{target: t, event: event, body: body}:
		default:
			log.Printf("[waha-webhook] antrean penuh, event %s ke %s dibuang", event, t.URL)
		}
	}
}

func (d *Dispatcher) envelope(event string, payload any) map[string]any {
	return map[string]any{
		"id":        "evt_" + newULIDish(),
		"timestamp": time.Now().UnixMilli(),
		"event":     event,
		"session":   d.opt.Session,
		"metadata":  map[string]any{},
		"me":        d.me(),
		"payload":   payload,
		"engine":    engineName,
		"environment": map[string]any{
			"version": compatVersion,
			"engine":  engineName,
			"tier":    compatTier,
			"browser": nil,
		},
	}
}

func (d *Dispatcher) deliver(ctx context.Context, j job) {
	attempts, delay, policy := 3, 2.0, "exponential"
	if r := j.target.Retries; r != nil {
		if r.Attempts > 0 {
			attempts = r.Attempts
		}
		if r.DelaySeconds > 0 {
			delay = r.DelaySeconds
		}
		if r.Policy != "" {
			policy = r.Policy
		}
	}
	reqID := "req_" + newULIDish()
	for i := 0; i < attempts; i++ {
		if i > 0 {
			if err := d.sleep(ctx, backoff(policy, delay, i)); err != nil {
				return
			}
		}
		err := d.post(ctx, j, reqID)
		if err == nil {
			return
		}
		log.Printf("[waha-webhook] %s ke %s gagal (percobaan %d/%d): %v", j.event, j.target.URL, i+1, attempts, err)
	}
}

func backoff(policy string, delay float64, attempt int) time.Duration {
	s := delay
	switch policy {
	case "constant":
	case "linear":
		s = delay * float64(attempt)
	default:
		s = delay * math.Pow(2, float64(attempt-1))
	}
	return time.Duration(s * float64(time.Second))
}

func (d *Dispatcher) post(ctx context.Context, j job, reqID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, j.target.URL, bytes.NewReader(j.body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Request-Id", reqID)
	req.Header.Set("X-Webhook-Timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	if j.target.HMAC != nil && j.target.HMAC.Key != "" {
		req.Header.Set("X-Webhook-Hmac", SignHMAC(j.target.HMAC.Key, j.body))
		req.Header.Set("X-Webhook-Hmac-Algorithm", "sha512")
	}
	for _, h := range j.target.CustomHeaders {
		if h.Name != "" {
			req.Header.Set(h.Name, h.Value)
		}
	}
	resp, err := d.opt.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// SignHMAC menghitung HMAC-SHA512 (hex) atas body mentah, sama dengan WAHA.
func SignHMAC(key string, body []byte) string {
	mac := hmac.New(sha512.New, []byte(key))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// newULIDish membuat ID acak 26 karakter huruf kecil (cukup unik untuk
// id event; tidak perlu urutan waktu ketat).
func newULIDish() string {
	const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	b := make([]byte, 26)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// ParseHookEvents memecah daftar event dari env (dipisah koma).
func ParseHookEvents(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ParseCustomHeaders membaca format WAHA "Nama:Nilai;Nama2:Nilai2".
func ParseCustomHeaders(s string) []Header {
	var out []Header
	for _, p := range strings.Split(s, ";") {
		name, value, ok := strings.Cut(p, ":")
		if name = strings.TrimSpace(name); ok && name != "" {
			out = append(out, Header{Name: name, Value: strings.TrimSpace(value)})
		}
	}
	return out
}
