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

// Message merepresentasikan satu pesan WhatsApp (incoming maupun outgoing).
//
// Catatan penting (sesuai requirement Shared Inbox):
//   - SenderID  : UUID agen yang mengirim balasan (NULL kalau pesan dari klien).
//   - ReadBy    : daftar UUID agen (sebagai string) yang sudah membaca pesan ini.
//                 Frontend menampilkan badge "Unread" bila agen yang login
//                 BELUM ada di dalam array ini.
type Message struct {
	ID          uuid.UUID  `json:"id"`
	ContactID   uuid.UUID  `json:"contact_id"`
	WAMessageID *string    `json:"wa_message_id,omitempty"`
	SenderID    *uuid.UUID `json:"sender_id,omitempty"`
	IsFromMe    bool       `json:"is_from_me"`
	MessageType string     `json:"message_type"`
	Content     *string    `json:"content,omitempty"`
	MediaURL    *string    `json:"media_url,omitempty"`
	MediaMime   *string    `json:"media_mime,omitempty"`
	QuotedID    *uuid.UUID `json:"quoted_id,omitempty"`
	ReadBy      []string   `json:"read_by"`
	Timestamp   time.Time  `json:"timestamp"`
	CreatedAt   time.Time  `json:"created_at"`

	// Field gabungan (denormalized) — diisi saat select join dengan users.
	// Dipakai frontend untuk render label "Dibalas oleh: [Nama Agen]".
	SenderName     *string `json:"sender_name,omitempty"`
	SenderUsername *string `json:"sender_username,omitempty"`
}
