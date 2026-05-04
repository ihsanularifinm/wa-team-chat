package domain

import (
	"time"

	"github.com/google/uuid"
)

// MessageReaction merepresentasikan satu reaksi emoji untuk sebuah pesan.
// ReactorJID = JID pelaku. Untuk group, participant JID. Untuk DM incoming,
// sama dengan contact.JID. Untuk outgoing (reaksi kita), own JID.
type MessageReaction struct {
	ID         uuid.UUID `json:"id"`
	MessageID  uuid.UUID `json:"message_id"`
	ReactorJID string    `json:"reactor_jid"`
	IsFromMe   bool      `json:"is_from_me"`
	Emoji      string    `json:"emoji"`
	ReactedAt  time.Time `json:"reacted_at"`
}
