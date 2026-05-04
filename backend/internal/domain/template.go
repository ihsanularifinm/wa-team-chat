package domain

import (
	"time"

	"github.com/google/uuid"
)

// MessageTemplate merepresentasikan template pesan yang bisa di-trigger via
// shortcut "/<shortcut>" di message input.
//
// OwnerID NULL = template team-wide (semua agent bisa pakai, hanya admin
// yang bisa CRUD).
type MessageTemplate struct {
	ID        uuid.UUID  `json:"id"`
	OwnerID   *uuid.UUID `json:"owner_id,omitempty"`
	Shortcut  string     `json:"shortcut"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}
