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

// Notifier adalah interface kecil untuk emit event ke subscriber (mis. WebSocket hub).
// Manager & MessageHandler memakai ini agar tidak import package ws langsung
// (decoupled — package ws import package whatsapp, bukan sebaliknya).
type Notifier interface {
	Notify(eventType string, data interface{})
}

// noopNotifier dipakai default kalau belum di-SetNotifier.
type noopNotifier struct{}

func (noopNotifier) Notify(string, interface{}) {}

// Fanout meneruskan setiap event ke beberapa Notifier (mis. hub WebSocket
// dan webhook API kompatibel WAHA). Notifier anggota tidak boleh memblokir.
type Fanout []Notifier

// Notify memanggil semua anggota secara berurutan.
func (f Fanout) Notify(eventType string, data interface{}) {
	for _, n := range f {
		if n != nil {
			n.Notify(eventType, data)
		}
	}
}
