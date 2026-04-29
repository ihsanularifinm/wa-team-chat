package domain

import (
	"time"

	"github.com/google/uuid"
)

// Contact merepresentasikan klien WhatsApp yang pernah berinteraksi.
// Untuk DM (1-on-1) JID berformat `<phone>@s.whatsapp.net`. Untuk group,
// JID berformat `<id>@g.us` dan `IsGroup=true`.
type Contact struct {
	ID         uuid.UUID  `json:"id"`
	JID        string     `json:"jid"`
	IsGroup    bool       `json:"is_group"`
	Phone      *string    `json:"phone,omitempty"`
	Name       *string    `json:"name,omitempty"`
	PushName   *string    `json:"push_name,omitempty"`
	AvatarURL  *string    `json:"avatar_url,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
