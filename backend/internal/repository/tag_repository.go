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

// ErrTagNotFound dikembalikan saat tag tidak ditemukan.
var ErrTagNotFound = errors.New("tag not found")

// ErrTagDuplicate dikembalikan saat membuat tag dengan nama yang sudah ada.
var ErrTagDuplicate = errors.New("tag dengan nama tersebut sudah ada")

// TagRepository adalah kontrak akses data tag.
type TagRepository interface {
	Create(ctx context.Context, name, color string) (*domain.Tag, error)
	List(ctx context.Context) ([]*domain.Tag, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Tag, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// Junction operations
	AttachToContact(ctx context.Context, contactID, tagID uuid.UUID) error
	DetachFromContact(ctx context.Context, contactID, tagID uuid.UUID) error
	ListForContact(ctx context.Context, contactID uuid.UUID) ([]domain.Tag, error)
	// ResolveByNames mengubah daftar nama ke daftar tag IDs (case-insensitive).
	// Nama yang tidak match diabaikan.
	ResolveByNames(ctx context.Context, names []string) ([]uuid.UUID, error)
}

type tagRepo struct {
	pool *pgxpool.Pool
}

// NewTagRepository membuat instance.
func NewTagRepository(pool *pgxpool.Pool) TagRepository {
	return &tagRepo{pool: pool}
}

// Create menambah tag baru. Nama duplicate -> ErrTagDuplicate.
func (r *tagRepo) Create(ctx context.Context, name, color string) (*domain.Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("nama tag wajib diisi")
	}
	if color == "" {
		color = "#9CA3AF"
	}

	const q = `
		INSERT INTO tags (name, color)
		VALUES ($1, $2)
		RETURNING id, name, color, created_at`

	var t domain.Tag
	err := r.pool.QueryRow(ctx, q, name, color).Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrTagDuplicate
		}
		return nil, fmt.Errorf("create tag: %w", err)
	}
	return &t, nil
}

// List mengembalikan semua tag (urut alfabetis).
func (r *tagRepo) List(ctx context.Context) ([]*domain.Tag, error) {
	const q = `SELECT id, name, color, created_at FROM tags ORDER BY name ASC`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.Tag, 0, 16)
	for rows.Next() {
		var t domain.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

func (r *tagRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Tag, error) {
	const q = `SELECT id, name, color, created_at FROM tags WHERE id = $1`
	var t domain.Tag
	err := r.pool.QueryRow(ctx, q, id).Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrTagNotFound
		}
		return nil, err
	}
	return &t, nil
}

// Delete menghapus tag (cascade ke contact_tags).
func (r *tagRepo) Delete(ctx context.Context, id uuid.UUID) error {
	ct, err := r.pool.Exec(ctx, `DELETE FROM tags WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete tag: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrTagNotFound
	}
	return nil
}

// AttachToContact memasang tag ke contact. Idempotent (no-op kalau sudah ada).
func (r *tagRepo) AttachToContact(ctx context.Context, contactID, tagID uuid.UUID) error {
	const q = `
		INSERT INTO contact_tags (contact_id, tag_id)
		VALUES ($1, $2)
		ON CONFLICT (contact_id, tag_id) DO NOTHING`
	_, err := r.pool.Exec(ctx, q, contactID, tagID)
	if err != nil {
		return fmt.Errorf("attach tag: %w", err)
	}
	return nil
}

// DetachFromContact menghapus tag dari contact. Tidak error kalau tidak ada.
func (r *tagRepo) DetachFromContact(ctx context.Context, contactID, tagID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM contact_tags WHERE contact_id = $1 AND tag_id = $2`,
		contactID, tagID,
	)
	if err != nil {
		return fmt.Errorf("detach tag: %w", err)
	}
	return nil
}

// ListForContact mengembalikan semua tag yang attached ke 1 contact.
func (r *tagRepo) ListForContact(ctx context.Context, contactID uuid.UUID) ([]domain.Tag, error) {
	const q = `
		SELECT t.id, t.name, t.color, t.created_at
		FROM contact_tags ct
		JOIN tags t ON t.id = ct.tag_id
		WHERE ct.contact_id = $1
		ORDER BY t.name ASC`
	rows, err := r.pool.Query(ctx, q, contactID)
	if err != nil {
		return nil, fmt.Errorf("list tags for contact: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Tag, 0, 4)
	for rows.Next() {
		var t domain.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ResolveByNames lookup tag IDs by name (case-insensitive, exact match).
func (r *tagRepo) ResolveByNames(ctx context.Context, names []string) ([]uuid.UUID, error) {
	if len(names) == 0 {
		return nil, nil
	}
	lowered := make([]string, len(names))
	for i, n := range names {
		lowered[i] = strings.ToLower(strings.TrimSpace(n))
	}
	const q = `SELECT id FROM tags WHERE LOWER(name) = ANY($1)`
	rows, err := r.pool.Query(ctx, q, lowered)
	if err != nil {
		return nil, fmt.Errorf("resolve tags: %w", err)
	}
	defer rows.Close()
	out := make([]uuid.UUID, 0, len(names))
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// isUniqueViolation cek apakah error pgx adalah unique constraint violation.
func isUniqueViolation(err error) bool {
	return strings.Contains(err.Error(), "23505") ||
		strings.Contains(err.Error(), "duplicate key")
}
