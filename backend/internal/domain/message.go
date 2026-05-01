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
}
