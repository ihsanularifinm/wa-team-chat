package domain

import (
	"time"

	"github.com/google/uuid"
)

// Role agen
const (
	RoleAgent = "agent"
	RoleAdmin = "admin"
)

// User merepresentasikan akun agen support.
// PasswordHash tidak pernah di-serialize ke JSON (json:"-").
type User struct {
	ID           uuid.UUID `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	Role         string    `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
