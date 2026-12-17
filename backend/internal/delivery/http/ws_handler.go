package http

import (
	"log"
	"net/http"

	"github.com/gorilla/websocket"

	"github.com/zs/wa-team-chat/backend/internal/ws"
	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

// WSHandler menangani upgrade ke WebSocket di GET /api/ws.
//
// Auth: token JWT diberikan via query param (`?token=<jwt>`) karena browser
// WebSocket API tidak support custom Authorization header.
type WSHandler struct {
	hub      *ws.Hub
	jwtMgr   *jwt.Manager
	upgrader websocket.Upgrader
}

// NewWSHandler membuat handler dengan CORS-aware origin check.
func NewWSHandler(hub *ws.Hub, jwtMgr *jwt.Manager, allowedOrigins []string) *WSHandler {
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		originSet[o] = struct{}{}
	}

	return &WSHandler{
		hub:    hub,
		jwtMgr: jwtMgr,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					// non-browser client (curl, mobile native) — allow
					return true
				}
				_, ok := originSet[origin]
				return ok
			},
		},
	}
}

// Upgrade: GET /api/ws?token=<jwt>
func (h *WSHandler) Upgrade(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing token query parameter")
		return
	}

	claims, err := h.jwtMgr.Parse(token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[ws] upgrade failed: %v", err)
		// upgrader sudah tulis HTTP error response.
		return
	}

	client := ws.NewClient(h.hub, conn, claims.UserID, claims.Username, claims.Role)
	go client.Run()
}
