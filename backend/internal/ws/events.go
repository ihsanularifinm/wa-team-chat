package ws

// Event-type constants — kontrak antara backend (publisher) & frontend (subscriber).
const (
	EventQR             = "qr"              // QR code baru (state == "qr")
	EventWAConnected    = "wa_connected"    // sukses login (state == "connected")
	EventWADisconnected = "wa_disconnected" // koneksi terputus (state == "disconnected")
	EventWALoggedOut    = "wa_logged_out"   // logout / session terhapus
	EventMessageIn      = "message_in"      // pesan dari klien (incoming)
	EventMessageOut     = "message_out"     // pesan dari agen (outgoing)
	EventContactUpdate  = "contact_updated" // contact baru / berubah
)

// Event adalah envelope untuk semua broadcast WebSocket.
type Event struct {
	Type string      `json:"type"`
	Data interface{} `json:"data,omitempty"`
}
