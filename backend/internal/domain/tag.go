package domain

import (
	"time"

	"github.com/google/uuid"
)

// Tag adalah label global yang bisa di-attach ke banyak Contact (M:N).
// Color diharapkan dalam format hex CSS (`#RRGGBB`) atau nama Tailwind class.
type Tag struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}
