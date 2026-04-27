package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// ErrUserNotFound dikembalikan saat user tidak ditemukan.
var ErrUserNotFound = errors.New("user not found")

// UserRepository mendefinisikan kontrak akses data user.
type UserRepository interface {
	Create(ctx context.Context, u *domain.User) error
	FindByUsername(ctx context.Context, username string) (*domain.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	Count(ctx context.Context) (int, error)
}

// userRepo adalah implementasi pgx dari UserRepository.
type userRepo struct {
	pool *pgxpool.Pool
}

// NewUserRepository membuat instance UserRepository.
func NewUserRepository(pool *pgxpool.Pool) UserRepository {
	return &userRepo{pool: pool}
}

func (r *userRepo) Create(ctx context.Context, u *domain.User) error {
	const q = `
		INSERT INTO users (id, username, password_hash, full_name, role, is_active)
		VALUES (COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at`

	var id uuid.UUID
	if u.ID != uuid.Nil {
		id = u.ID
	}

	err := r.pool.QueryRow(ctx, q,
		nullableUUID(id),
		u.Username,
		u.PasswordHash,
		u.FullName,
		u.Role,
		u.IsActive,
	).Scan(&u.ID, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

func (r *userRepo) FindByUsername(ctx context.Context, username string) (*domain.User, error) {
	const q = `
		SELECT id, username, password_hash, full_name, role, is_active, created_at, updated_at
		FROM users
		WHERE username = $1
		LIMIT 1`
	return r.scanOne(r.pool.QueryRow(ctx, q, username))
}

func (r *userRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	const q = `
		SELECT id, username, password_hash, full_name, role, is_active, created_at, updated_at
		FROM users
		WHERE id = $1
		LIMIT 1`
	return r.scanOne(r.pool.QueryRow(ctx, q, id))
}

func (r *userRepo) Count(ctx context.Context) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *userRepo) scanOne(row pgx.Row) (*domain.User, error) {
	var u domain.User
	err := row.Scan(
		&u.ID,
		&u.Username,
		&u.PasswordHash,
		&u.FullName,
		&u.Role,
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return &u, nil
}

// nullableUUID mengembalikan nil bila id == uuid.Nil agar DEFAULT gen_random_uuid() bekerja.
func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
