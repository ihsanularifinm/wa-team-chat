package domain

import (
	"time"

	"github.com/google/uuid"
)

// Tipe pesan
const (
	MsgTypeText     = "text"
	MsgTypeImage    = "image"
	MsgTypeAudio    = "audio"
	MsgTypeVideo    = "video"
	MsgTypeDocument = "document"
	MsgTypeSticker  = "sticker"
	// MsgTypeCall menandai entry "log panggilan" (audio/video). Content
	// berisi label state ringkas ("missed"/"answered"/"rejected"/"ended"),
	// FE menampilkan dengan ikon dedicated.
	MsgTypeCall = "call"
)

// DeliveryStatus menggambarkan progres pengiriman pesan outgoing.
const (
	DeliveryPending   = "pending"   // sebelum SendMessage selesai
	DeliverySent      = "sent"      // server WhatsApp ack (resp diterima)
	DeliveryDelivered = "delivered" // device penerima ack (Receipt type="")
	DeliveryRead      = "read"      // penerima buka chat (Receipt type="read")
	DeliveryPlayed    = "played"    // audio/view-once dibuka
	DeliveryFailed    = "failed"    // server-error atau gagal kirim
)

// Message merepresentasikan satu pesan WhatsApp (incoming maupun outgoing).
//
// Catatan penting (sesuai requirement Shared Inbox):
//   - SenderID  : UUID agen yang mengirim balasan (NULL kalau pesan dari klien).
//   - ReadBy    : daftar UUID agen (sebagai string) yang sudah membaca pesan ini.
//                 Frontend menampilkan badge "Unread" bila agen yang login
//                 BELUM ada di dalam array ini.
type Message struct {
	ID                  uuid.UUID  `json:"id"`
	ContactID           uuid.UUID  `json:"contact_id"`
	WAMessageID         *string    `json:"wa_message_id,omitempty"`
	SenderID            *uuid.UUID `json:"sender_id,omitempty"`
	ParticipantJID      *string    `json:"participant_jid,omitempty"`      // hanya untuk group
	ParticipantPushName *string    `json:"participant_pushname,omitempty"` // PushName WA participant (group)
	IsFromMe       bool       `json:"is_from_me"`
	MessageType    string     `json:"message_type"`
	Content        *string    `json:"content,omitempty"`
	MediaURL       *string    `json:"media_url,omitempty"`
	MediaMime      *string    `json:"media_mime,omitempty"`
	QuotedID       *uuid.UUID `json:"quoted_id,omitempty"`
	ReadBy         []string   `json:"read_by"`
	DeliveryStatus string     `json:"delivery_status"`
	DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
	Timestamp      time.Time  `json:"timestamp"`
	CreatedAt      time.Time  `json:"created_at"`

	// Field gabungan (denormalized) — diisi saat select join dengan users.
	// Dipakai frontend untuk render label "Dibalas oleh: [Nama Agen]".
	SenderName     *string `json:"sender_name,omitempty"`
	SenderUsername *string `json:"sender_username,omitempty"`

	// Field gabungan (denormalized) — diisi saat select join dengan messages
	// (untuk render preview "Replying to: ..."). Hanya terisi kalau QuotedID != nil.
	QuotedContent     *string `json:"quoted_content,omitempty"`
	QuotedMessageType *string `json:"quoted_message_type,omitempty"`
	QuotedIsFromMe    *bool   `json:"quoted_is_from_me,omitempty"`

	// MentionsMe TRUE bila pesan incoming meng-@-mention diri kita (own JID
	// ada di ContextInfo.MentionedJid) atau merupakan reply ke salah satu
	// pesan kita. Dipakai sidebar untuk render badge "@" di samping unread
	// count (mirip WA Web). Field ini selalu FALSE untuk pesan outgoing.
	MentionsMe bool `json:"mentions_me"`

	// Starred di-sync dari AppState (events.Star). Setiap device akan ikut
	// update saat user star/unstar pesan dari WA HP.
	Starred bool `json:"starred"`

	// Labels (hydrated via repository.MessageLabelRepo kalau caller request).
	Labels []MessageLabel `json:"labels,omitempty"`

	// Reactions di-hydrate on-demand oleh use case (bulk fetch per list).
	// Null/kosong berarti belum ada reaksi.
	Reactions []*MessageReaction `json:"reactions,omitempty"`
}

// MessageLabel merepresentasikan label per-message (mirip tag contact, tapi scope
// berbeda). Label dibuat admin, di-attach ke pesan oleh agent.
type MessageLabel struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}
