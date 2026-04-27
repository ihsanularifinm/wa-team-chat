package domain

import (
	"time"

	"github.com/google/uuid"
)

// Contact merepresentasikan klien WhatsApp yang pernah berinteraksi.
type Contact struct {
	ID         uuid.UUID  `json:"id"`
	JID        string     `json:"jid"`
	Phone      *string    `json:"phone,omitempty"`
	Name       *string    `json:"name,omitempty"`
	PushName   *string    `json:"push_name,omitempty"`
	AvatarURL  *string    `json:"avatar_url,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
