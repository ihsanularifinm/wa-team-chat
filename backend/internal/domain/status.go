package domain

import (
	"time"

	"github.com/google/uuid"
)

// Status merepresentasikan satu WhatsApp Status (story 24 jam).
//
// Status dikirim ke JID khusus `status@broadcast` — semua kontak yang saling
// kenal (di address book) bisa melihatnya. Di app kita simpan semua status
// masuk/keluar untuk history, dengan `expires_at` sebagai filter "aktif".
type Status struct {
	ID              uuid.UUID `json:"id"`
	WAMessageID     *string   `json:"wa_message_id,omitempty"`
	SenderJID       string    `json:"sender_jid"`
	SenderName      *string   `json:"sender_name,omitempty"`
	IsFromMe        bool      `json:"is_from_me"`
	MessageType     string    `json:"message_type"` // text/image/video/audio
	Content         *string   `json:"content,omitempty"`
	MediaURL        *string   `json:"media_url,omitempty"`
	MediaMime       *string   `json:"media_mime,omitempty"`
	BackgroundColor *string   `json:"background_color,omitempty"`
	FontStyle       *string   `json:"font_style,omitempty"`
	PostedAt        time.Time `json:"posted_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	ViewedBy        []string  `json:"viewed_by"`
	CreatedAt       time.Time `json:"created_at"`
}
