package domain

import (
	"time"

	"github.com/google/uuid"
)

// Contact merepresentasikan klien WhatsApp yang pernah berinteraksi.
// Untuk DM (1-on-1) JID berformat `<phone>@s.whatsapp.net`. Untuk group,
// JID berformat `<id>@g.us` dan `IsGroup=true`.
//
// AssignedAgentID = NULL berarti kontak ada di inbox umum (belum di-claim).
// UnreadCountForMe diisi oleh repository pada query list/find — bernilai
// jumlah pesan incoming yang belum dibaca oleh agent yang sedang request
// (NOT read_by @> ARRAY[agent_id]).
type Contact struct {
	ID               uuid.UUID  `json:"id"`
	JID              string     `json:"jid"`
	IsGroup          bool       `json:"is_group"`
	Phone            *string    `json:"phone,omitempty"`
	Name             *string    `json:"name,omitempty"`
	PushName         *string    `json:"push_name,omitempty"`
	AvatarURL        *string    `json:"avatar_url,omitempty"`
	LastSeenAt       *time.Time `json:"last_seen_at,omitempty"`
	AssignedAgentID  *uuid.UUID `json:"assigned_agent_id,omitempty"`
	AssignedAt       *time.Time `json:"assigned_at,omitempty"`
	UnreadCountForMe        int        `json:"unread_count_for_me"`
	MentionUnreadCountForMe int        `json:"mention_unread_count_for_me"`
	IsPinned                bool       `json:"is_pinned"`
	IsArchived              bool       `json:"is_archived"`
	MuteUntil               *time.Time `json:"mute_until,omitempty"`
	Tags                    []Tag      `json:"tags"`
	CreatedAt               time.Time  `json:"created_at"`
	UpdatedAt               time.Time  `json:"updated_at"`

	// Newsletter / Channel fields. Aktif kalau IsNewsletter=true. JID
	// channel berformat `<id>@newsletter`. Channel bersifat read-only:
	// pesan keluar (is_from_me) tidak pernah ada karena kita hanya follower.
	IsNewsletter          bool    `json:"is_newsletter"`
	NewsletterInvite      *string `json:"newsletter_invite,omitempty"`
	NewsletterSubscribers *int    `json:"newsletter_subscribers,omitempty"`
	NewsletterVerified    bool    `json:"newsletter_verified"`

	// Denormalized last-message preview untuk sidebar (dihitung lewat
	// LATERAL subquery di List / FindBy*). Nil artinya belum ada pesan.
	LastMessagePreview    *string    `json:"last_message_preview,omitempty"`
	LastMessageType       *string    `json:"last_message_type,omitempty"`
	LastMessageFromMe     *bool      `json:"last_message_from_me,omitempty"`
	LastMessageAt         *time.Time `json:"last_message_at,omitempty"`
	LastMessageSenderName *string    `json:"last_message_sender_name,omitempty"`
}

// AssignedTo mengembalikan pemegang chat (nil = di antrean). Dipakai hub
// WebSocket untuk menyaring event per peran.
func (c *Contact) AssignedTo() *uuid.UUID {
	if c == nil {
		return nil
	}
	return c.AssignedAgentID
}
