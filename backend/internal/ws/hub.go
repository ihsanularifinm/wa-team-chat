package ws

import (
	"encoding/json"
	"log"
	"sync"
)

// Hub mengelola koneksi WebSocket aktif & melakukan broadcast event ke semua client.
//
// Untuk Task 3: semua event dikirim ke semua agent yang sedang online.
// Per-agent filtering (mis. unread badge) bisa ditambah di Task lanjutan.
type Hub struct {
	mu      sync.RWMutex
	clients map[*Client]struct{}
}

// NewHub membuat hub kosong.
func NewHub() *Hub {
	return &Hub{clients: make(map[*Client]struct{})}
}

// Register menambah client (dipanggil oleh Client.Run setelah upgrade berhasil).
func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	count := len(h.clients)
	h.mu.Unlock()
	log.Printf("[ws] register user=%s total=%d", c.Username, count)
}

// Unregister menghapus client & menutup channel send.
func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	count := len(h.clients)
	h.mu.Unlock()
	log.Printf("[ws] unregister user=%s total=%d", c.Username, count)
}

// Broadcast mengirim event ke semua client. Non-blocking: kalau buffer penuh,
// event di-drop untuk client itu (tidak menyumbat broadcast lain).
func (h *Hub) Broadcast(event Event) {
	payload, err := json.Marshal(event)
	if err != nil {
		log.Printf("[ws] marshal event %s: %v", event.Type, err)
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- payload:
		default:
			log.Printf("[ws] drop event %s to user=%s (buffer full)", event.Type, c.Username)
		}
	}
}

// Notify adalah adapter agar Hub satisfies interface whatsapp.Notifier
// (signature: Notify(eventType string, data interface{})).
func (h *Hub) Notify(eventType string, data interface{}) {
	h.Broadcast(Event{Type: eventType, Data: data})
}

// ClientCount mengembalikan jumlah client aktif (untuk logging/monitoring).
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
