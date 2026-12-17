package ws

import (
	"testing"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

func newTestClient(h *Hub, role string) *Client {
	c := &Client{UserID: uuid.New(), Username: role, Role: role, hub: h, send: make(chan []byte, 4)}
	h.Register(c)
	return c
}

func got(c *Client) bool {
	select {
	case <-c.send:
		return true
	default:
		return false
	}
}

func TestBroadcastFiltersChatsByRole(t *testing.T) {
	h := NewHub()
	l1 := newTestClient(h, "agent_l1")
	other := newTestClient(h, "agent_l1")
	l2 := newTestClient(h, "agent_l2")

	owner := l1.UserID
	mine := &domain.Contact{ID: uuid.New(), AssignedAgentID: &owner}
	h.Notify("message_in", map[string]any{"contact": mine})
	if !got(l1) || got(other) || !got(l2) {
		t.Fatal("chat milik L1 hanya untuk pemiliknya dan peran yang boleh lihat semua")
	}

	queue := &domain.Contact{ID: uuid.New()}
	h.Notify("message_in", map[string]any{"contact": queue})
	if !got(l1) || !got(other) || !got(l2) {
		t.Fatal("chat antrean untuk semua agen")
	}

	h.Notify("wa_connected", nil)
	if !got(l1) || !got(other) || !got(l2) {
		t.Fatal("event non-chat untuk semua")
	}
}
