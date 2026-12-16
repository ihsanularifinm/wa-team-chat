package wahacompat

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// testKey dibuat acak setiap tes berjalan supaya tidak ada nilai mirip
// kunci API yang tertulis di repo.
var testKey = randomTestKey()

func randomTestKey() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

type fakeWA struct {
	st        whatsapp.Status
	alive     bool
	connects  int
	logouts   int
	typingJID string
	checked   []string
}

func (f *fakeWA) Status() whatsapp.Status { return f.st }
func (f *fakeWA) HasClient() bool         { return f.alive }
func (f *fakeWA) Connect(context.Context) error {
	f.connects++
	return nil
}
func (f *fakeWA) Disconnect() { f.alive = false; f.st.State = whatsapp.StateDisconnected }
func (f *fakeWA) Logout(context.Context) error {
	f.logouts++
	return nil
}
func (f *fakeWA) CheckNumbers(_ context.Context, phones []string) ([]whatsapp.NumberCheck, error) {
	f.checked = phones
	if phones[0] == "6280000000002" {
		return []whatsapp.NumberCheck{{Query: phones[0], JID: phones[0] + "@s.whatsapp.net", IsIn: true}}, nil
	}
	return []whatsapp.NumberCheck{{Query: phones[0]}}, nil
}
func (f *fakeWA) MarkMessagesRead(context.Context, string, string, []string) error { return nil }
func (f *fakeWA) SendTyping(_ context.Context, jid string, _ bool) error {
	f.typingJID = jid
	return nil
}

type fakeSender struct {
	jid, text, reply, kind, mime, filename string
	data                                   []byte
}

func (s *fakeSender) result(jid string) (*domain.Message, *domain.Contact) {
	c := &domain.Contact{ID: uuid.New(), JID: jid}
	return &domain.Message{
		ContactID: c.ID, WAMessageID: strp("3EB0SENT"), IsFromMe: true,
		MessageType: domain.MsgTypeText, Content: strp(s.text), DeliveryStatus: domain.DeliverySent,
		Timestamp: time.Unix(1765843200, 0),
	}, c
}

func (s *fakeSender) SendTextToJID(_ context.Context, jid, text, reply string) (*domain.Message, *domain.Contact, error) {
	s.jid, s.text, s.reply = jid, text, reply
	m, c := s.result(jid)
	return m, c, nil
}

func (s *fakeSender) SendMediaToJID(_ context.Context, jid, kind string, data []byte, mime, filename, caption, reply string) (*domain.Message, *domain.Contact, error) {
	s.jid, s.kind, s.data, s.mime, s.filename, s.text = jid, kind, data, mime, filename, caption
	m, c := s.result(jid)
	m.MessageType = kind
	return m, c, nil
}

func connectedWA() *fakeWA {
	return &fakeWA{alive: true, st: whatsapp.Status{State: whatsapp.StateConnected, Phone: "6280000000001", PushName: "Sekolah"}}
}

func newTestHandler(t *testing.T, wa *fakeWA) (http.Handler, *fakeSender, *ConfigStore) {
	t.Helper()
	store, err := NewConfigStore(filepath.Join(t.TempDir(), "waha.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSender{}
	h := NewHandler(Options{APIKey: NewAPIKey(testKey), WA: wa, Sender: s, Store: store})
	return h.Routes(), s, store
}

func do(t *testing.T, h http.Handler, method, path string, body any, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("X-Api-Key", testKey)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body bukan JSON object: %q", rec.Body.String())
	}
	return m
}

func TestSessionWorking(t *testing.T) {
	h, _, _ := newTestHandler(t, connectedWA())
	rec := do(t, h, http.MethodGet, "/api/sessions/default", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	m := decodeMap(t, rec)
	if m["name"] != "default" || m["status"] != "WORKING" {
		t.Fatalf("sesi = %v", m)
	}
	me := m["me"].(map[string]any)
	if me["id"] != "6280000000001@c.us" || me["pushName"] != "Sekolah" {
		t.Fatalf("me = %v", me)
	}
	if m["engine"].(map[string]any)["engine"] != "GOWS" {
		t.Fatalf("engine = %v", m["engine"])
	}
}

func TestSessionUnknownName(t *testing.T) {
	h, _, _ := newTestHandler(t, connectedWA())
	rec := do(t, h, http.MethodGet, "/api/sessions/lain", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestSessionsListHidesStopped(t *testing.T) {
	wa := &fakeWA{st: whatsapp.Status{State: whatsapp.StateDisconnected}}
	h, _, _ := newTestHandler(t, wa)
	if body := do(t, h, http.MethodGet, "/api/sessions", nil).Body.String(); strings.TrimSpace(body) != "[]" {
		t.Fatalf("tanpa all: %s", body)
	}
	if body := do(t, h, http.MethodGet, "/api/sessions?all=true", nil).Body.String(); !strings.Contains(body, `"STOPPED"`) {
		t.Fatalf("dengan all: %s", body)
	}
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		s     whatsapp.State
		alive bool
		want  string
	}{
		{whatsapp.StateConnected, true, StatusWorking},
		{whatsapp.StateQR, true, StatusScanQR},
		{whatsapp.StateConnecting, true, StatusStarting},
		{whatsapp.StateDisconnected, true, StatusStarting},
		{whatsapp.StateDisconnected, false, StatusStopped},
		{whatsapp.StateLoggedOut, false, StatusStopped},
	}
	for _, c := range cases {
		if got := MapState(c.s, c.alive); got != c.want {
			t.Errorf("MapState(%s,%v) = %s, mau %s", c.s, c.alive, got, c.want)
		}
	}
}

func TestStartSessionWithWebhookConfig(t *testing.T) {
	wa := &fakeWA{st: whatsapp.Status{State: whatsapp.StateDisconnected}}
	h, _, store := newTestHandler(t, wa)
	body := map[string]any{
		"name": "default",
		"config": map[string]any{
			"webhooks": []map[string]any{{"url": "https://app.contoh.test/hook", "events": []string{"message"}}},
			"debug":    false,
		},
	}
	rec := do(t, h, http.MethodPost, "/api/sessions", body)
	if rec.Code != http.StatusCreated || wa.connects != 1 {
		t.Fatalf("status %d connects %d", rec.Code, wa.connects)
	}
	if got := store.Get("default").Webhooks; len(got) != 1 || got[0].URL != "https://app.contoh.test/hook" {
		t.Fatalf("webhook tersimpan = %v", got)
	}
	cfg := decodeMap(t, rec)["config"].(map[string]any)
	if _, ok := cfg["debug"]; !ok {
		t.Fatalf("field config lain hilang: %v", cfg)
	}

	bad := map[string]any{"config": map[string]any{"webhooks": []map[string]any{{"url": "ftp://x", "events": []string{"*"}}}}}
	if rec := do(t, h, http.MethodPut, "/api/sessions/default", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("webhook ftp diterima: %d", rec.Code)
	}
}

func TestQR(t *testing.T) {
	wa := &fakeWA{alive: true, st: whatsapp.Status{State: whatsapp.StateQR, QR: "2@abc,def"}}
	h, _, _ := newTestHandler(t, wa)

	raw := do(t, h, http.MethodGet, "/api/default/auth/qr?format=raw", nil)
	if decodeMap(t, raw)["value"] != "2@abc,def" {
		t.Fatalf("raw = %s", raw.Body.String())
	}
	img := do(t, h, http.MethodGet, "/api/default/auth/qr", nil)
	if img.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(img.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatal("bukan PNG")
	}
	js := decodeMap(t, do(t, h, http.MethodGet, "/api/default/auth/qr", nil, "Accept", "application/json"))
	if js["mimetype"] != "image/png" {
		t.Fatalf("json = %v", js)
	}
	if _, err := base64.StdEncoding.DecodeString(js["data"].(string)); err != nil {
		t.Fatal("data bukan base64")
	}

	h2, _, _ := newTestHandler(t, connectedWA())
	if rec := do(t, h2, http.MethodGet, "/api/default/auth/qr", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("QR saat WORKING: %d", rec.Code)
	}
}

func TestSendText(t *testing.T) {
	h, s, _ := newTestHandler(t, connectedWA())
	rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{
		"session": "default", "chatId": "6280000000002@c.us", "text": "Uji kirim", "reply_to": "false_6280000000002@c.us_3EB0OLD",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if s.jid != "6280000000002@s.whatsapp.net" || s.text != "Uji kirim" || s.reply != "3EB0OLD" {
		t.Fatalf("sender dapat %+v", s)
	}
	m := decodeMap(t, rec)
	if m["id"] != "true_6280000000002@c.us_3EB0SENT" || m["fromMe"] != true || m["to"] != "6280000000002@c.us" {
		t.Fatalf("respons = %v", m)
	}
}

func TestSendTextNotWorking(t *testing.T) {
	wa := &fakeWA{alive: true, st: whatsapp.Status{State: whatsapp.StateQR}}
	h, s, _ := newTestHandler(t, wa)
	rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{"chatId": "6280000000002@c.us", "text": "x"})
	if rec.Code != http.StatusUnprocessableEntity || s.jid != "" {
		t.Fatalf("status %d, terkirim=%q", rec.Code, s.jid)
	}
}

func TestSendTextValidation(t *testing.T) {
	h, _, _ := newTestHandler(t, connectedWA())
	if rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{"chatId": "0812@c.us", "text": "x"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("chatId tanpa kode negara: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{"chatId": "6280000000002@c.us", "text": "  "}); rec.Code != http.StatusBadRequest {
		t.Fatalf("text kosong: %d", rec.Code)
	}
}

func TestSendFileBase64(t *testing.T) {
	h, s, _ := newTestHandler(t, connectedWA())
	pdf := []byte("%PDF-1.4 contoh")
	rec := do(t, h, http.MethodPost, "/api/sendFile", map[string]any{
		"chatId":  "6280000000002@c.us",
		"caption": "Surat",
		"file":    map[string]any{"mimetype": "application/pdf", "filename": "surat.pdf", "data": base64.StdEncoding.EncodeToString(pdf)},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if s.kind != "document" || s.mime != "application/pdf" || s.filename != "surat.pdf" || !bytes.Equal(s.data, pdf) || s.text != "Surat" {
		t.Fatalf("sender dapat kind=%s mime=%s file=%s caption=%s", s.kind, s.mime, s.filename, s.text)
	}
}

func TestSendImageURL(t *testing.T) {
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("\xff\xd8\xffgambar"))
	}))
	defer img.Close()
	h, s, _ := newTestHandler(t, connectedWA())
	rec := do(t, h, http.MethodPost, "/api/sendImage", map[string]any{
		"chatId": "6280000000002@c.us", "file": map[string]any{"url": img.URL + "/a.jpg"},
	})
	if rec.Code != http.StatusCreated || s.kind != "image" || s.mime != "image/jpeg" {
		t.Fatalf("status %d kind %s mime %s", rec.Code, s.kind, s.mime)
	}
}

func TestCheckExists(t *testing.T) {
	h, _, _ := newTestHandler(t, connectedWA())
	m := decodeMap(t, do(t, h, http.MethodGet, "/api/contacts/check-exists?phone=6280000000002&session=default", nil))
	if m["numberExists"] != true || m["chatId"] != "6280000000002@c.us" {
		t.Fatalf("ada = %v", m)
	}
	m = decodeMap(t, do(t, h, http.MethodGet, "/api/contacts/check-exists?phone=6280000000009", nil))
	if m["numberExists"] != false || m["chatId"] != nil {
		t.Fatalf("tidak ada = %v", m)
	}
}

func TestTyping(t *testing.T) {
	wa := connectedWA()
	h, _, _ := newTestHandler(t, wa)
	if rec := do(t, h, http.MethodPost, "/api/startTyping", map[string]any{"chatId": "6280000000002@c.us"}); rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	if wa.typingJID != "6280000000002@s.whatsapp.net" {
		t.Fatalf("typing ke %q", wa.typingJID)
	}
}

func TestLogoutRestartsForNewQR(t *testing.T) {
	wa := connectedWA()
	h, _, _ := newTestHandler(t, wa)
	if rec := do(t, h, http.MethodPost, "/api/sessions/default/logout", nil); rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	if wa.logouts != 1 || wa.connects != 1 {
		t.Fatalf("logouts %d connects %d", wa.logouts, wa.connects)
	}
}

func TestPublicAndAuth(t *testing.T) {
	h, _, _ := newTestHandler(t, connectedWA())
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/ping %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/sendText", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sendText tanpa kunci %d", rec.Code)
	}
}
