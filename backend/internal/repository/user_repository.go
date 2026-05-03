package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// ErrUserNotFound dikembalikan saat user tidak ditemukan.
var ErrUserNotFound = errors.New("user not found")

// UserListOpts adalah filter untuk List.
type UserListOpts struct {
	ExcludeRole []string // role yang TIDAK ingin di-include (mis. ["superadmin"] saat actor=admin)
	Query       string   // search di username/full_name
	Limit       int
	Offset      int
}

// UserUpdateFields untuk partial update via Update.
// Pointer = field tidak diubah kalau nil.
type UserUpdateFields struct {
	FullName *string
	Role     *string
	IsActive *bool
}

// UserRepository mendefinisikan kontrak akses data user.
type UserRepository interface {
	Create(ctx context.Context, u *domain.User) error
	FindByUsername(ctx context.Context, username string) (*domain.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	Count(ctx context.Context) (int, error)
	CountByRole(ctx context.Context, role string) (int, error)
	CountExcludingRole(ctx context.Context, role string) (int, error)
	List(ctx context.Context, opts UserListOpts) ([]*domain.User, int, error)
	Update(ctx context.Context, id uuid.UUID, fields UserUpdateFields) (*domain.User, error)
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
	Delete(ctx context.Context, id uuid.UUID) error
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

func (r *userRepo) CountByRole(ctx context.Context, role string) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE role = $1`, role).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CountExcludingRole mengembalikan total user yang role-nya BUKAN `role`.
// Dipakai dashboard admin untuk menyembunyikan superadmin dari count
// saat caller bukan superadmin.
func (r *userRepo) CountExcludingRole(ctx context.Context, role string) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE role <> $1`, role).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// List mengembalikan paginated users + total count.
// Total dihitung dengan filter yang sama (untuk pagination UI).
func (r *userRepo) List(ctx context.Context, opts UserListOpts) ([]*domain.User, int, error) {
	limit := opts.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if opts.Offset < 0 {
		opts.Offset = 0
	}

	// Build WHERE clause dinamis. $1, $2, ... untuk arg.
	clauses := []string{"1=1"}
	args := []any{}
	idx := 1

	if len(opts.ExcludeRole) > 0 {
		clauses = append(clauses, fmt.Sprintf("role <> ALL($%d::text[])", idx))
		args = append(args, opts.ExcludeRole)
		idx++
	}
	if q := strings.TrimSpace(opts.Query); q != "" {
		clauses = append(clauses, fmt.Sprintf("(LOWER(username) LIKE $%d OR LOWER(full_name) LIKE $%d)", idx, idx))
		args = append(args, "%"+strings.ToLower(q)+"%")
		idx++
	}

	where := strings.Join(clauses, " AND ")

	// Total count
	var total int
	countSQL := "SELECT COUNT(*) FROM users WHERE " + where
	if err := r.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	// Paginated rows
	listSQL := `
		SELECT id, username, password_hash, full_name, role, is_active, created_at, updated_at
		FROM users
		WHERE ` + where + `
		ORDER BY
			CASE role WHEN 'superadmin' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END,
			created_at ASC
		LIMIT $` + fmt.Sprint(idx) + ` OFFSET $` + fmt.Sprint(idx+1)
	args = append(args, limit, opts.Offset)

	rows, err := r.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.User, 0, limit)
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(
			&u.ID, &u.Username, &u.PasswordHash, &u.FullName,
			&u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, &u)
	}
	return out, total, rows.Err()
}

// Update melakukan partial update. Field bernilai nil dilewatkan.
func (r *userRepo) Update(ctx context.Context, id uuid.UUID, fields UserUpdateFields) (*domain.User, error) {
	sets := []string{}
	args := []any{}
	idx := 1

	if fields.FullName != nil {
		sets = append(sets, fmt.Sprintf("full_name = $%d", idx))
		args = append(args, *fields.FullName)
		idx++
	}
	if fields.Role != nil {
		sets = append(sets, fmt.Sprintf("role = $%d", idx))
		args = append(args, *fields.Role)
		idx++
	}
	if fields.IsActive != nil {
		sets = append(sets, fmt.Sprintf("is_active = $%d", idx))
		args = append(args, *fields.IsActive)
		idx++
	}

	if len(sets) == 0 {
		// Tidak ada yang berubah — cukup return state existing.
		return r.FindByID(ctx, id)
	}

	sets = append(sets, "updated_at = NOW()")
	args = append(args, id)

	q := `
		UPDATE users
		SET ` + strings.Join(sets, ", ") + `
		WHERE id = $` + fmt.Sprint(idx) + `
		RETURNING id, username, password_hash, full_name, role, is_active, created_at, updated_at`

	u, err := r.scanOne(r.pool.QueryRow(ctx, q, args...))
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("update user: %w", err)
	}
	return u, nil
}

func (r *userRepo) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, passwordHash, id)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (r *userRepo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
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
