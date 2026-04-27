package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/pkg/hash"
	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

// Error standar pada layer use case (akan dipetakan ke HTTP code di handler).
var (
	ErrInvalidCredentials = errors.New("username atau password salah")
	ErrUserInactive       = errors.New("akun nonaktif")
	ErrInvalidPayload     = errors.New("payload tidak valid")
)

// LoginResult adalah hasil login yang diteruskan ke handler.
type LoginResult struct {
	Token     string       `json:"token"`
	ExpiresAt time.Time    `json:"expires_at"`
	User      *domain.User `json:"user"`
}

// AuthUseCase membungkus business logic autentikasi.
type AuthUseCase struct {
	users repository.UserRepository
	jwt   *jwt.Manager
}

// NewAuthUseCase membuat instance AuthUseCase.
func NewAuthUseCase(users repository.UserRepository, jwtMgr *jwt.Manager) *AuthUseCase {
	return &AuthUseCase{users: users, jwt: jwtMgr}
}

// Login memvalidasi credential dan mengembalikan JWT bila sukses.
func (uc *AuthUseCase) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	username = strings.TrimSpace(strings.ToLower(username))
	if username == "" || password == "" {
		return nil, ErrInvalidPayload
	}

	user, err := uc.users.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}

	if !user.IsActive {
		return nil, ErrUserInactive
	}

	if err := hash.Compare(user.PasswordHash, password); err != nil {
		return nil, ErrInvalidCredentials
	}

	token, exp, err := uc.jwt.Generate(user.ID, user.Username, user.FullName, user.Role)
	if err != nil {
		return nil, err
	}

	return &LoginResult{
		Token:     token,
		ExpiresAt: exp,
		User:      user,
	}, nil
}

// SeedAdminIfEmpty membuat akun admin awal jika tabel users masih kosong.
// Dipanggil di startup agar app langsung bisa di-login pertama kali.
func (uc *AuthUseCase) SeedAdminIfEmpty(ctx context.Context, username, password, fullName string) error {
	count, err := uc.users.Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	hashed, err := hash.Hash(password)
	if err != nil {
		return err
	}

	return uc.users.Create(ctx, &domain.User{
		Username:     strings.ToLower(strings.TrimSpace(username)),
		PasswordHash: hashed,
		FullName:     fullName,
		Role:         domain.RoleAdmin,
		IsActive:     true,
	})
}

// Me mengembalikan user saat ini berdasarkan ID di JWT (dipakai endpoint /auth/me).
func (uc *AuthUseCase) Me(ctx context.Context, claims *jwt.Claims) (*domain.User, error) {
	if claims == nil {
		return nil, ErrInvalidCredentials
	}
	return uc.users.FindByID(ctx, claims.UserID)
}
