package whatsapp

import "time"

// State menggambarkan kondisi koneksi WhatsApp.
type State string

const (
	StateDisconnected State = "disconnected"
	StateQR           State = "qr"
	StateConnecting   State = "connecting"
	StateConnected    State = "connected"
	StateLoggedOut    State = "logged_out"
)

// Status adalah snapshot kondisi WhatsApp client (untuk endpoint /status & /qr).
type Status struct {
	State       State     `json:"state"`
	JID         string    `json:"jid,omitempty"`
	Phone       string    `json:"phone,omitempty"`
	PushName    string    `json:"push_name,omitempty"`
	QR          string    `json:"qr,omitempty"`     // raw QR string (server-generated)
	LastEventAt time.Time `json:"last_event_at"`
}
