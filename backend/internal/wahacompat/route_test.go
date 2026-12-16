package wahacompat

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/routing"
)

const grupUji = "120363000000000001@g.us"

type sentCall struct{ jid, text string }

type recSender struct {
	mu    sync.Mutex
	calls []sentCall
	got   chan struct{}
}

func (s *recSender) SendTextToJID(_ context.Context, jid, text, _ string) (*domain.Message, *domain.Contact, error) {
	s.mu.Lock()
	s.calls = append(s.calls, sentCall{jid, text})
	s.mu.Unlock()
	s.got <- struct{}{}
	c := &domain.Contact{ID: uuid.New(), JID: jid}
	return &domain.Message{ContactID: c.ID, WAMessageID: strp("3EB0R"), IsFromMe: true, MessageType: domain.MsgTypeText,
		Content: strp(text), Timestamp: time.Unix(1765843200, 0)}, c, nil
}

func (s *recSender) SendMediaToJID(context.Context, string, string, []byte, string, string, string, string) (*domain.Message, *domain.Contact, error) {
	panic("tidak dipakai")
}

type fakeRouter struct {
	rules []routing.Rule
	mu    sync.Mutex
	logs  []*domain.RouteLog
}

func (f *fakeRouter) Plan(_ context.Context, jid, text string) routing.Plan {
	user, _, _ := strings.Cut(jid, "@")
	return routing.Decide(f.rules, user, text)
}

func (f *fakeRouter) Log(_ context.Context, l *domain.RouteLog) {
	f.mu.Lock()
	f.logs = append(f.logs, l)
	f.mu.Unlock()
}

func newRouteHandler(t *testing.T, rules []routing.Rule) (http.Handler, *recSender, *fakeRouter) {
	t.Helper()
	store, _ := NewConfigStore(filepath.Join(t.TempDir(), "w.json"))
	s := &recSender{got: make(chan struct{}, 10)}
	fr := &fakeRouter{rules: rules}
	h := NewHandler(Options{APIKey: NewAPIKey(testKey), WA: connectedWA(), Sender: s, Store: store, Router: fr})
	return h.Routes(), s, fr
}

func waitCalls(t *testing.T, s *recSender, n int) []sentCall {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-s.got:
		case <-time.After(3 * time.Second):
			t.Fatalf("hanya %d dari %d kiriman", i, n)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentCall(nil), s.calls...)
}

func TestSendTextRedirectToGroup(t *testing.T) {
	h, s, fr := newRouteHandler(t, []routing.Rule{{
		ID: uuid.New(), Name: "Grup wali 7A", Kind: routing.KindRedirect, MatchPhone: "6280000000077",
		TargetJID: grupUji, MaskPersonal: true, Active: true,
	}})
	rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{
		"chatId": "6280000000077@c.us", "text": "Absen Budi\nNISN: 0012345678",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	calls := waitCalls(t, s, 1)
	if calls[0].jid != grupUji || strings.Contains(calls[0].text, "0012345678") {
		t.Fatalf("kiriman = %+v", calls[0])
	}
	// Klien tetap melihat kiriman ke nomor yang ia minta.
	if m := decodeMap(t, rec); m["to"] != "6280000000077@c.us" {
		t.Fatalf("respons to = %v", m["to"])
	}
	if len(fr.logs) != 1 || fr.logs[0].Action != "redirect" || fr.logs[0].Status != "sent" || !fr.logs[0].Masked {
		t.Fatalf("log = %+v", fr.logs)
	}
}

func TestSendTextCopyToGroup(t *testing.T) {
	h, s, fr := newRouteHandler(t, []routing.Rule{{
		ID: uuid.New(), Name: "Pantau SP", Kind: routing.KindCopy, MatchText: "surat peringatan",
		TargetJID: grupUji, Active: true,
	}})
	rec := do(t, h, http.MethodPost, "/api/sendText", map[string]any{
		"chatId": "6280000000002@c.us", "text": "Surat Peringatan 1 untuk ananda",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	calls := waitCalls(t, s, 2)
	if calls[0].jid != "6280000000002@s.whatsapp.net" || calls[1].jid != grupUji {
		t.Fatalf("urutan kiriman = %+v", calls)
	}
	time.Sleep(50 * time.Millisecond) // log salinan ditulis setelah kirim
	fr.mu.Lock()
	defer fr.mu.Unlock()
	if len(fr.logs) != 1 || fr.logs[0].Action != "copy" {
		t.Fatalf("log = %+v", fr.logs)
	}
}

func TestSendTextNoRuleUnchanged(t *testing.T) {
	h, s, fr := newRouteHandler(t, nil)
	do(t, h, http.MethodPost, "/api/sendText", map[string]any{"chatId": "6280000000002@c.us", "text": "halo"})
	calls := waitCalls(t, s, 1)
	if calls[0].jid != "6280000000002@s.whatsapp.net" || len(fr.logs) != 0 {
		t.Fatalf("calls %+v logs %+v", calls, fr.logs)
	}
}
