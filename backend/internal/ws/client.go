package ws

import (
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 4 * 1024
	sendBufferSize = 256
)

// Client merepresentasikan satu agen yang terhubung via WebSocket.
type Client struct {
	UserID   uuid.UUID
	Username string
	Role     string

	hub  *Hub
	conn *websocket.Conn
	send chan []byte
}

// NewClient membungkus connection + identitas user.
func NewClient(hub *Hub, conn *websocket.Conn, userID uuid.UUID, username, role string) *Client {
	return &Client{
		UserID:   userID,
		Username: username,
		Role:     role,
		hub:      hub,
		conn:     conn,
		send:     make(chan []byte, sendBufferSize),
	}
}

// Run register-kan client lalu mulai read & write pump.
// Block sampai connection ditutup.
func (c *Client) Run() {
	c.hub.Register(c)
	go c.writePump()
	c.readPump() // blocks
}

// readPump membaca pesan dari client (untuk Task 3 di-ignore — server-only push).
// Tujuan utamanya: deteksi disconnect & handle pong.
func (c *Client) readPump() {
	defer func() {
		c.hub.Unregister(c)
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err,
				websocket.CloseGoingAway,
				websocket.CloseAbnormalClosure,
				websocket.CloseNormalClosure,
			) {
				log.Printf("[ws] read error user=%s: %v", c.Username, err)
			}
			break
		}
		// Pesan dari client di-ignore di Task 3 (server push only).
	}
}

// writePump kirim event dari channel send ke connection + ping berkala.
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub close-kan channel — kirim close frame.
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}

		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
