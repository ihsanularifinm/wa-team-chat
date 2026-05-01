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
	EventHistorySynced  = "history_synced"  // batch history dari HP selesai diimport
	EventReadReceipt    = "read_receipt"    // agen membaca pesan(s) dari satu contact
	EventChatPresence   = "chat_presence"   // kontak sedang typing/paused
	EventPresence       = "presence"        // kontak online/offline (last seen)
	EventDeliveryStatus = "delivery_status" // delivery / read receipt untuk pesan outgoing
	EventContactAssign  = "contact_assigned"     // assignment agent berubah (claim/release/admin set)
	EventTagChanged     = "tag_changed"          // tag global di-create / delete
	EventContactTag     = "contact_tag_changed"  // tag di-attach / detach ke contact
)

// Event adalah envelope untuk semua broadcast WebSocket.
type Event struct {
	Type string      `json:"type"`
	Data interface{} `json:"data,omitempty"`
}
