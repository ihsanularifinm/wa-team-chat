package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// ErrContactNotFound dikembalikan saat contact tidak ditemukan.
var ErrContactNotFound = errors.New("contact not found")

// ContactRepository adalah kontrak akses data contact.
type ContactRepository interface {
	Upsert(ctx context.Context, c *domain.Contact) (*domain.Contact, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.Contact, error)
	FindByJID(ctx context.Context, jid string) (*domain.Contact, error)
	List(ctx context.Context, limit, offset int) ([]*domain.Contact, int, error)
	// UpdateAvatar set avatar_url. Pakai pointer agar bisa set ke NULL bila perlu.
	UpdateAvatar(ctx context.Context, id uuid.UUID, url *string) error
	// UpdateLastSeen update last_seen_at; dipanggil saat presence/contact event
	// dari WhatsApp menandakan user aktif.
	UpdateLastSeen(ctx context.Context, jid string, t time.Time) error
}

type contactRepo struct {
	pool *pgxpool.Pool
}

// NewContactRepository membuat instance ContactRepository.
func NewContactRepository(pool *pgxpool.Pool) ContactRepository {
	return &contactRepo{pool: pool}
}

// Upsert menambah/men-update contact berdasarkan JID. Field NULL/empty pada input
// tidak akan menimpa nilai yang sudah ada (COALESCE).
func (r *contactRepo) Upsert(ctx context.Context, c *domain.Contact) (*domain.Contact, error) {
	const q = `
		INSERT INTO contacts (id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at)
		VALUES (COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6, $7, COALESCE($8, NOW()))
		ON CONFLICT (jid) DO UPDATE SET
			is_group     = EXCLUDED.is_group OR contacts.is_group,
			phone        = COALESCE(EXCLUDED.phone, contacts.phone),
			name         = COALESCE(EXCLUDED.name, contacts.name),
			push_name    = COALESCE(EXCLUDED.push_name, contacts.push_name),
			avatar_url   = COALESCE(EXCLUDED.avatar_url, contacts.avatar_url),
			last_seen_at = COALESCE(EXCLUDED.last_seen_at, contacts.last_seen_at, NOW()),
			updated_at   = NOW()
		RETURNING id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at, created_at, updated_at`

	var out domain.Contact
	err := r.pool.QueryRow(ctx, q,
		nullableUUID(c.ID),
		c.JID,
		c.IsGroup,
		c.Phone,
		c.Name,
		c.PushName,
		c.AvatarURL,
		c.LastSeenAt,
	).Scan(
		&out.ID, &out.JID, &out.IsGroup, &out.Phone, &out.Name, &out.PushName,
		&out.AvatarURL, &out.LastSeenAt, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert contact: %w", err)
	}
	return &out, nil
}

// UpdateAvatar mengganti avatar_url contact (hanya kolom itu).
func (r *contactRepo) UpdateAvatar(ctx context.Context, id uuid.UUID, url *string) error {
	const q = `UPDATE contacts SET avatar_url = $2, updated_at = NOW() WHERE id = $1`
	ct, err := r.pool.Exec(ctx, q, id, url)
	if err != nil {
		return fmt.Errorf("update avatar: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrContactNotFound
	}
	return nil
}

// UpdateLastSeen update last_seen_at by JID. Hanya mengupdate kalau t > existing
// (anti-downgrade) supaya event presence "unavailable" yang kadang bawa
// timestamp lama tidak menggeser nilai yang lebih baru.
func (r *contactRepo) UpdateLastSeen(ctx context.Context, jid string, t time.Time) error {
	const q = `
		UPDATE contacts
		SET last_seen_at = $2, updated_at = NOW()
		WHERE jid = $1
		  AND (last_seen_at IS NULL OR last_seen_at < $2)`
	_, err := r.pool.Exec(ctx, q, jid, t)
	if err != nil {
		return fmt.Errorf("update last seen: %w", err)
	}
	return nil
}

func (r *contactRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Contact, error) {
	const q = `
		SELECT id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at, created_at, updated_at
		FROM contacts WHERE id = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, id))
}

func (r *contactRepo) FindByJID(ctx context.Context, jid string) (*domain.Contact, error) {
	const q = `
		SELECT id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at, created_at, updated_at
		FROM contacts WHERE jid = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, jid))
}

// List mengembalikan contacts diurut paling baru aktif. Memberi total count untuk pagination.
func (r *contactRepo) List(ctx context.Context, limit, offset int) ([]*domain.Contact, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM contacts`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count contacts: %w", err)
	}

	const q = `
		SELECT id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at, created_at, updated_at
		FROM contacts
		ORDER BY last_seen_at DESC NULLS LAST, updated_at DESC
		LIMIT $1 OFFSET $2`
	rows, err := r.pool.Query(ctx, q, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("query contacts: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.Contact, 0, limit)
	for rows.Next() {
		var c domain.Contact
		if err := rows.Scan(
			&c.ID, &c.JID, &c.IsGroup, &c.Phone, &c.Name, &c.PushName,
			&c.AvatarURL, &c.LastSeenAt, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *contactRepo) scanOne(row pgx.Row) (*domain.Contact, error) {
	var c domain.Contact
	err := row.Scan(
		&c.ID, &c.JID, &c.IsGroup, &c.Phone, &c.Name, &c.PushName,
		&c.AvatarURL, &c.LastSeenAt, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrContactNotFound
		}
		return nil, err
	}
	return &c, nil
}
