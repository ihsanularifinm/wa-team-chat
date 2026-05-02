package usecase

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/pkg/hash"
)

// Error spesifik di user usecase. Handler memetakan ke HTTP status:
//   - ErrForbidden          -> 403
//   - ErrUserExists         -> 409
//   - ErrInvalidRole        -> 400
//   - ErrLastSuperadmin     -> 400 (tidak boleh hapus superadmin terakhir)
//   - ErrCannotSelfDelete   -> 400
var (
	ErrForbidden        = errors.New("akses ditolak")
	ErrUserExists       = errors.New("username sudah dipakai")
	ErrInvalidRole      = errors.New("role tidak valid")
	ErrLastSuperadmin   = errors.New("minimal harus ada 1 superadmin")
	ErrCannotSelfDelete = errors.New("tidak bisa menghapus akun sendiri")
)

// UserUseCase membungkus business logic CRUD user dengan policy berbasis
// role aktor (yang sedang login).
//
// Aturan utama:
//   - Hanya admin & superadmin yang boleh memanggil method di sini.
//   - Admin TIDAK BISA melihat / mengubah / menghapus akun ber-role superadmin.
//     Saat List, akun superadmin di-filter di repository (bukan cuma UI hide).
//   - Admin TIDAK BISA membuat akun ber-role superadmin.
//   - Superadmin BISA mengelola admin lain & superadmin lain, kecuali
//     self-delete dan harus menyisakan minimal 1 superadmin.
type UserUseCase struct {
	users repository.UserRepository
}

// NewUserUseCase membuat instance UserUseCase.
func NewUserUseCase(users repository.UserRepository) *UserUseCase {
	return &UserUseCase{users: users}
}

// CreateUserInput payload untuk membuat user baru.
type CreateUserInput struct {
	Username string
	Password string
	FullName string
	Role     string // agent | admin | superadmin
}

// UpdateUserInput payload untuk update profile (full_name, role, is_active).
// Pointer = field tidak diubah jika nil.
type UpdateUserInput struct {
	FullName *string
	Role     *string
	IsActive *bool
}

// ListUsers mengembalikan daftar user yang boleh dilihat actor.
// - actor admin       : superadmin di-exclude dari hasil.
// - actor superadmin  : semua di-tampilkan.
// - actor agent       : ErrForbidden.
func (uc *UserUseCase) ListUsers(ctx context.Context, actorRole, query string, limit, offset int) ([]*domain.User, int, error) {
	if !domain.IsAdminOrAbove(actorRole) {
		return nil, 0, ErrForbidden
	}
	opts := repository.UserListOpts{
		Query:  query,
		Limit:  limit,
		Offset: offset,
	}
	if actorRole == domain.RoleAdmin {
		opts.ExcludeRole = []string{domain.RoleSuperAdmin}
	}
	return uc.users.List(ctx, opts)
}

// GetUser ambil satu user. Sama seperti List, admin tidak boleh lihat
// detail akun superadmin (pura-pura tidak ada).
func (uc *UserUseCase) GetUser(ctx context.Context, actorRole string, id uuid.UUID) (*domain.User, error) {
	if !domain.IsAdminOrAbove(actorRole) {
		return nil, ErrForbidden
	}
	u, err := uc.users.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if actorRole == domain.RoleAdmin && u.Role == domain.RoleSuperAdmin {
		// Sembunyikan keberadaan superadmin dari admin biasa.
		return nil, repository.ErrUserNotFound
	}
	return u, nil
}

// CreateUser membuat user baru.
// - Admin tidak boleh set role=superadmin (otomatis tolak ErrForbidden).
// - Username harus unik (cek lebih awal supaya pesan error rapi).
func (uc *UserUseCase) CreateUser(ctx context.Context, actorRole string, in CreateUserInput) (*domain.User, error) {
	if !domain.IsAdminOrAbove(actorRole) {
		return nil, ErrForbidden
	}

	username := strings.ToLower(strings.TrimSpace(in.Username))
	password := in.Password
	fullName := strings.TrimSpace(in.FullName)
	role := strings.TrimSpace(in.Role)

	if username == "" || password == "" || fullName == "" {
		return nil, ErrInvalidPayload
	}
	if !isValidRole(role) {
		return nil, ErrInvalidRole
	}
	if actorRole == domain.RoleAdmin && role == domain.RoleSuperAdmin {
		return nil, ErrForbidden
	}

	// Cek konflik username dulu (hindari error generik dari Postgres).
	if existing, err := uc.users.FindByUsername(ctx, username); err == nil && existing != nil {
		return nil, ErrUserExists
	} else if err != nil && !errors.Is(err, repository.ErrUserNotFound) {
		return nil, err
	}

	hashed, err := hash.Hash(password)
	if err != nil {
		return nil, err
	}

	u := &domain.User{
		Username:     username,
		PasswordHash: hashed,
		FullName:     fullName,
		Role:         role,
		IsActive:     true,
	}
	if err := uc.users.Create(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

// UpdateUser ubah profile (full_name, role, is_active). Username & password
// punya endpoint terpisah supaya bisa di-audit lebih jelas.
func (uc *UserUseCase) UpdateUser(ctx context.Context, actorRole string, actorID, targetID uuid.UUID, in UpdateUserInput) (*domain.User, error) {
	if !domain.IsAdminOrAbove(actorRole) {
		return nil, ErrForbidden
	}

	target, err := uc.users.FindByID(ctx, targetID)
	if err != nil {
		return nil, err
	}

	// Admin tidak boleh menyentuh akun superadmin.
	if actorRole == domain.RoleAdmin && target.Role == domain.RoleSuperAdmin {
		return nil, repository.ErrUserNotFound
	}

	// Validasi promotion: admin tidak boleh promote ke superadmin.
	if in.Role != nil {
		newRole := strings.TrimSpace(*in.Role)
		if !isValidRole(newRole) {
			return nil, ErrInvalidRole
		}
		if actorRole == domain.RoleAdmin && newRole == domain.RoleSuperAdmin {
			return nil, ErrForbidden
		}
		// Cegah demote superadmin terakhir.
		if target.Role == domain.RoleSuperAdmin && newRole != domain.RoleSuperAdmin {
			count, cerr := uc.users.CountByRole(ctx, domain.RoleSuperAdmin)
			if cerr != nil {
				return nil, cerr
			}
			if count <= 1 {
				return nil, ErrLastSuperadmin
			}
		}
	}

	// Cegah deactivate diri sendiri (lock-out trap).
	if in.IsActive != nil && !*in.IsActive && actorID == targetID {
		return nil, ErrCannotSelfDelete
	}

	fields := repository.UserUpdateFields{
		FullName: trimPtr(in.FullName),
		Role:     trimPtr(in.Role),
		IsActive: in.IsActive,
	}
	return uc.users.Update(ctx, targetID, fields)
}

// ResetPassword set password baru untuk target. Sama dengan UpdateUser,
// admin tidak boleh reset password superadmin.
func (uc *UserUseCase) ResetPassword(ctx context.Context, actorRole string, targetID uuid.UUID, newPassword string) error {
	if !domain.IsAdminOrAbove(actorRole) {
		return ErrForbidden
	}
	if strings.TrimSpace(newPassword) == "" {
		return ErrInvalidPayload
	}

	target, err := uc.users.FindByID(ctx, targetID)
	if err != nil {
		return err
	}
	if actorRole == domain.RoleAdmin && target.Role == domain.RoleSuperAdmin {
		return repository.ErrUserNotFound
	}

	hashed, err := hash.Hash(newPassword)
	if err != nil {
		return err
	}
	return uc.users.UpdatePassword(ctx, targetID, hashed)
}

// DeleteUser menghapus user.
//   - Admin tidak boleh menghapus akun superadmin.
//   - Tidak boleh self-delete (cegah lock-out).
//   - Saat target adalah superadmin terakhir -> ErrLastSuperadmin.
func (uc *UserUseCase) DeleteUser(ctx context.Context, actorRole string, actorID, targetID uuid.UUID) error {
	if !domain.IsAdminOrAbove(actorRole) {
		return ErrForbidden
	}
	if actorID == targetID {
		return ErrCannotSelfDelete
	}

	target, err := uc.users.FindByID(ctx, targetID)
	if err != nil {
		return err
	}
	if actorRole == domain.RoleAdmin && target.Role == domain.RoleSuperAdmin {
		return repository.ErrUserNotFound
	}
	if target.Role == domain.RoleSuperAdmin {
		count, cerr := uc.users.CountByRole(ctx, domain.RoleSuperAdmin)
		if cerr != nil {
			return cerr
		}
		if count <= 1 {
			return ErrLastSuperadmin
		}
	}
	return uc.users.Delete(ctx, targetID)
}

// isValidRole cek apakah string termasuk role yang diizinkan.
func isValidRole(r string) bool {
	switch r {
	case domain.RoleAgent, domain.RoleAdmin, domain.RoleSuperAdmin:
		return true
	}
	return false
}

// trimPtr lower-trim string pointer kalau tidak nil. Dipakai untuk Role.
// Tidak mengubah pointer asli.
func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}
