package domain

import (
	"time"

	"github.com/google/uuid"
)

// Role hierarki:
//
//	superadmin > admin > agent
//
// - agent      : akses inbox saja (chat).
// - admin      : akses inbox + admin panel (kelola user agent/admin lain,
//                 WhatsApp session, tags). Tidak bisa lihat / hapus superadmin.
// - superadmin : root access (kelola admin lain juga). Di-seed dari .env.
const (
	RoleAgent      = "agent_l1" // agen garis depan; peran lain ada di internal/rbac
	RoleAdmin      = "admin"
	RoleSuperAdmin = "superadmin"
)

// SuperAdminUsername adalah username default untuk akun superadmin.
// Username sengaja di-hardcode (bukan dari env) supaya tidak terjadi
// "superadmin baru" yang tidak sengaja kalau env diubah. Hanya password
// dan full name yang konfigurabel via SEED_SUPERADMIN_PASSWORD /
// SEED_SUPERADMIN_FULLNAME.
const SuperAdminUsername = "superadmin"

// IsAdminOrAbove mengembalikan true kalau role boleh akses /admin panel.
func IsAdminOrAbove(role string) bool {
	return role == RoleAdmin || role == RoleSuperAdmin
}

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
