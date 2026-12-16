package wahacompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

type hookCapture struct {
	mu      sync.Mutex
	bodies  [][]byte
	headers []http.Header
	fails   int // jumlah respons 500 sebelum sukses
	got     chan struct{}
}

func (c *hookCapture) handler(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	if c.fails > 0 {
		c.fails--
		c.mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	c.bodies = append(c.bodies, b)
	c.headers = append(c.headers, r.Header.Clone())
	c.mu.Unlock()
	c.got <- struct{}{}
}

func waitHook(t *testing.T, c *hookCapture) {
	t.Helper()
	select {
	case <-c.got:
	case <-time.After(3 * time.Second):
		t.Fatal("webhook tidak diterima")
	}
}

func strp(s string) *string { return &s }

func newTestDispatcher(t *testing.T, cfg WebhookConfig) (*Dispatcher, *hookCapture) {
	t.Helper()
	cap := &hookCapture{got: make(chan struct{}, 10)}
	srv := httptest.NewServer(http.HandlerFunc(cap.handler))
	t.Cleanup(srv.Close)
	cfg.URL = srv.URL
	d := NewDispatcher(WebhookOptions{
		Session:  "default",
		Global:   []WebhookConfig{cfg},
		MeFn:     func() *Me { return &Me{ID: "6280000000001@c.us", PushName: "Sekolah"} },
		StatusFn: func() string { return StatusWorking },
	})
	d.sleep = func(context.Context, time.Duration) error { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d.Start(ctx)
	return d, cap
}

func incoming() (*domain.Message, *domain.Contact) {
	c := &domain.Contact{ID: uuid.New(), JID: "6280000000002@s.whatsapp.net", PushName: strp("Ortu Uji")}
	m := &domain.Message{
		ContactID:   c.ID,
		WAMessageID: strp("3EB0AAA"),
		MessageType: domain.MsgTypeText,
		Content:     strp("halo"),
		Timestamp:   time.Unix(1765843200, 0),
	}
	return m, c
}

func TestWebhookIncomingMessage(t *testing.T) {
	hmacKey := randomTestKey()
	d, cap := newTestDispatcher(t, WebhookConfig{Events: []string{EventMessage}, HMAC: &WebhookHMAC{Key: hmacKey}})
	m, c := incoming()
	d.Notify("message_in", map[string]any{"message": m, "contact": c})
	waitHook(t, cap)

	var env map[string]any
	if err := json.Unmarshal(cap.bodies[0], &env); err != nil {
		t.Fatal(err)
	}
	if env["event"] != "message" || env["session"] != "default" {
		t.Fatalf("envelope salah: %v", env)
	}
	p := env["payload"].(map[string]any)
	want := map[string]any{
		"id":     "false_6280000000002@c.us_3EB0AAA",
		"from":   "6280000000002@c.us",
		"to":     "6280000000001@c.us",
		"body":   "halo",
		"fromMe": false,
		"source": "app",
	}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("payload.%s = %v, mau %v", k, p[k], v)
		}
	}
	if p["timestamp"].(float64) != 1765843200 {
		t.Errorf("timestamp = %v", p["timestamp"])
	}
	h := cap.headers[0]
	if h.Get("X-Webhook-Hmac") != SignHMAC(hmacKey, cap.bodies[0]) || h.Get("X-Webhook-Hmac-Algorithm") != "sha512" {
		t.Error("header HMAC salah")
	}
	if h.Get("X-Webhook-Request-Id") == "" || h.Get("X-Webhook-Timestamp") == "" {
		t.Error("header request id/timestamp kosong")
	}
}

func TestWebhookOutgoingOnlyMessageAny(t *testing.T) {
	d, cap := newTestDispatcher(t, WebhookConfig{Events: []string{"*"}})
	m, c := incoming()
	m.IsFromMe = true
	d.Notify("message_out", map[string]any{"message": m, "contact": c, "source": "api"})
	waitHook(t, cap)
	select {
	case <-cap.got:
		t.Fatal("pesan keluar tidak boleh memicu event message")
	case <-time.After(200 * time.Millisecond):
	}
	var env map[string]any
	_ = json.Unmarshal(cap.bodies[0], &env)
	if env["event"] != "message.any" {
		t.Fatalf("event = %v", env["event"])
	}
	p := env["payload"].(map[string]any)
	if p["from"] != "6280000000001@c.us" || p["to"] != "6280000000002@c.us" || p["source"] != "api" {
		t.Fatalf("payload keluar salah: %v", p)
	}
}

func TestWebhookRetry(t *testing.T) {
	d, cap := newTestDispatcher(t, WebhookConfig{Events: []string{EventMessage}, Retries: &WebhookRetries{Attempts: 3}})
	cap.fails = 2
	m, c := incoming()
	d.Notify("message_in", map[string]any{"message": m, "contact": c})
	waitHook(t, cap) // sukses di percobaan ke-3
}

func TestWebhookSkipsCallsAndUnsubscribed(t *testing.T) {
	d, cap := newTestDispatcher(t, WebhookConfig{Events: []string{EventSessionStatus}})
	m, c := incoming()
	d.Notify("message_in", map[string]any{"message": m, "contact": c})
	m.MessageType = domain.MsgTypeCall
	d.Notify("message_in", map[string]any{"message": m, "contact": c})
	d.Notify("wa_connected", nil)
	waitHook(t, cap)
	var env map[string]any
	_ = json.Unmarshal(cap.bodies[0], &env)
	if env["event"] != "session.status" {
		t.Fatalf("event = %v", env["event"])
	}
	// Status yang sama tidak dikirim dua kali.
	d.Notify("wa_connected", nil)
	select {
	case <-cap.got:
		t.Fatal("session.status duplikat")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestBackoff(t *testing.T) {
	if got := backoff("exponential", 2, 3); got != 8*time.Second {
		t.Errorf("exponential = %v", got)
	}
	if got := backoff("linear", 2, 3); got != 6*time.Second {
		t.Errorf("linear = %v", got)
	}
	if got := backoff("constant", 2, 3); got != 2*time.Second {
		t.Errorf("constant = %v", got)
	}
}

func TestParseCustomHeaders(t *testing.T) {
	got := ParseCustomHeaders("X-A: 1; X-B:dua;rusak")
	if len(got) != 2 || got[0] != (Header{"X-A", "1"}) || got[1] != (Header{"X-B", "dua"}) {
		t.Fatalf("headers = %v", got)
	}
}
