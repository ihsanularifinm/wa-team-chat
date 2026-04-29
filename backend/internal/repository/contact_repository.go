package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// ErrContactNotFound dikembalikan saat contact tidak ditemukan.
var ErrContactNotFound = errors.New("contact not found")

// ContactFilter membatasi query List berdasarkan assignment.
//
//	ContactFilterAll        = semua kontak (default; admin overview)
//	ContactFilterMine       = hanya kontak yang assigned_agent_id = agentID
//	ContactFilterUnassigned = hanya kontak dengan assigned_agent_id IS NULL
type ContactFilter string

const (
	ContactFilterAll        ContactFilter = "all"
	ContactFilterMine       ContactFilter = "mine"
	ContactFilterUnassigned ContactFilter = "unassigned"
)

// ContactRepository adalah kontrak akses data contact.
//
// Query read (List/FindByID/FindByJID) menerima `agentID` untuk menghitung
// `unread_count_for_me` (jumlah pesan incoming yang belum dibaca oleh agent
// tersebut). Pass uuid.Nil jika tidak butuh — counter akan 0.
type ContactRepository interface {
	Upsert(ctx context.Context, c *domain.Contact) (*domain.Contact, error)
	FindByID(ctx context.Context, id, agentID uuid.UUID) (*domain.Contact, error)
	FindByJID(ctx context.Context, jid string, agentID uuid.UUID) (*domain.Contact, error)
	List(ctx context.Context, agentID uuid.UUID, filter ContactFilter, limit, offset int) ([]*domain.Contact, int, error)
	// UpdateAvatar set avatar_url. Pakai pointer agar bisa set ke NULL bila perlu.
	UpdateAvatar(ctx context.Context, id uuid.UUID, url *string) error
	// UpdateLastSeen update last_seen_at; dipanggil saat presence/contact event
	// dari WhatsApp menandakan user aktif.
	UpdateLastSeen(ctx context.Context, jid string, t time.Time) error
	// UpdateAssignment set assigned_agent_id (NULL = unassign).
	// assigned_at di-set NOW() saat agentID != nil, di-NULL-kan saat unassign.
	UpdateAssignment(ctx context.Context, id uuid.UUID, agentID *uuid.UUID) (*domain.Contact, error)
}

type contactRepo struct {
	pool *pgxpool.Pool
}

// NewContactRepository membuat instance ContactRepository.
func NewContactRepository(pool *pgxpool.Pool) ContactRepository {
	return &contactRepo{pool: pool}
}

// Upsert menambah/men-update contact berdasarkan JID. Field NULL/empty pada input
// tidak akan menimpa nilai yang sudah ada (COALESCE). Assignment fields (assigned_*)
// TIDAK disentuh oleh upsert — kelola via UpdateAssignment terpisah.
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
		RETURNING id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at,
				  assigned_agent_id, assigned_at, created_at, updated_at`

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
		&out.AvatarURL, &out.LastSeenAt,
		&out.AssignedAgentID, &out.AssignedAt,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert contact: %w", err)
	}
	return &out, nil
}

// UpdateAssignment claim/unassign kontak. Pass agentID = nil untuk unassign.
// Returns full contact dengan unread_count_for_me = 0 (caller harus refetch
// kalau butuh).
func (r *contactRepo) UpdateAssignment(ctx context.Context, id uuid.UUID, agentID *uuid.UUID) (*domain.Contact, error) {
	const q = `
		UPDATE contacts
		SET assigned_agent_id = $2,
		    assigned_at       = CASE WHEN $2::uuid IS NULL THEN NULL ELSE NOW() END,
		    updated_at        = NOW()
		WHERE id = $1
		RETURNING id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at,
				  assigned_agent_id, assigned_at, created_at, updated_at`

	var out domain.Contact
	err := r.pool.QueryRow(ctx, q, id, agentID).Scan(
		&out.ID, &out.JID, &out.IsGroup, &out.Phone, &out.Name, &out.PushName,
		&out.AvatarURL, &out.LastSeenAt,
		&out.AssignedAgentID, &out.AssignedAt,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrContactNotFound
		}
		return nil, fmt.Errorf("update assignment: %w", err)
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

// selectContactCols adalah daftar kolom standar (urutan harus selaras
// dengan scanOne). Subquery `unread_count_for_me` menghitung pesan incoming
// yang BELUM dibaca agent (agent_id NOT in messages.read_by).
//
// Kalau caller pass agent='' (uuid.Nil), CASE WHEN langsung pulangkan 0 supaya
// subquery yang mahal di-skip planner.
const selectContactCols = `
	c.id, c.jid, c.is_group, c.phone, c.name, c.push_name, c.avatar_url, c.last_seen_at,
	c.assigned_agent_id, c.assigned_at,
	CASE WHEN $AGENT$::text = '' THEN 0
	     ELSE COALESCE((
	         SELECT COUNT(*) FROM messages m
	         WHERE m.contact_id = c.id
	           AND m.is_from_me = FALSE
	           AND NOT (m.read_by @> ARRAY[$AGENT$::text])
	     ), 0)
	END AS unread_count_for_me,
	c.created_at, c.updated_at`

// agentIDStr returns string form of agentID atau empty string kalau Nil
// (artinya: tidak hitung unread, biar SQL hemat).
func agentIDStr(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func (r *contactRepo) FindByID(ctx context.Context, id, agentID uuid.UUID) (*domain.Contact, error) {
	q := `SELECT ` + replaceAgentParam(selectContactCols, "$2") + ` FROM contacts c WHERE c.id = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, id, agentIDStr(agentID)))
}

func (r *contactRepo) FindByJID(ctx context.Context, jid string, agentID uuid.UUID) (*domain.Contact, error) {
	q := `SELECT ` + replaceAgentParam(selectContactCols, "$2") + ` FROM contacts c WHERE c.jid = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, jid, agentIDStr(agentID)))
}

// List mengembalikan contacts diurut paling baru aktif. Memberi total count untuk pagination.
// `filter` membatasi result-set:
//   - ContactFilterAll        : semua kontak
//   - ContactFilterMine       : hanya assigned_agent_id = agentID (agentID != Nil)
//   - ContactFilterUnassigned : hanya assigned_agent_id IS NULL
func (r *contactRepo) List(ctx context.Context, agentID uuid.UUID, filter ContactFilter, limit, offset int) ([]*domain.Contact, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	where := ""
	args := []any{agentIDStr(agentID), limit, offset}
	switch filter {
	case ContactFilterMine:
		if agentID == uuid.Nil {
			return nil, 0, errors.New("filter=mine butuh agent context")
		}
		where = "WHERE c.assigned_agent_id = $4"
		args = append(args, agentID)
	case ContactFilterUnassigned:
		where = "WHERE c.assigned_agent_id IS NULL"
	default:
		// ContactFilterAll / kosong: no where clause
	}

	countQ := `SELECT COUNT(*) FROM contacts c ` + where
	var countArgs []any
	if filter == ContactFilterMine {
		countArgs = []any{agentID}
		// rewrite $4 -> $1 untuk count query
		countQ = `SELECT COUNT(*) FROM contacts c WHERE c.assigned_agent_id = $1`
	}
	var total int
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count contacts: %w", err)
	}

	q := `SELECT ` + replaceAgentParam(selectContactCols, "$1") + `
		FROM contacts c
		` + where + `
		ORDER BY c.last_seen_at DESC NULLS LAST, c.updated_at DESC
		LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query contacts: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.Contact, 0, limit)
	for rows.Next() {
		c, err := r.scanOneRows(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// replaceAgentParam mengganti placeholder "$AGENT$" di selectContactCols dengan
// nomor parameter $N yang sesuai pada query call site.
func replaceAgentParam(tpl, paramRef string) string {
	return strings.ReplaceAll(tpl, "$AGENT$", paramRef)
}

func (r *contactRepo) scanOne(row pgx.Row) (*domain.Contact, error) {
	var c domain.Contact
	err := row.Scan(
		&c.ID, &c.JID, &c.IsGroup, &c.Phone, &c.Name, &c.PushName,
		&c.AvatarURL, &c.LastSeenAt,
		&c.AssignedAgentID, &c.AssignedAt,
		&c.UnreadCountForMe,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrContactNotFound
		}
		return nil, err
	}
	return &c, nil
}

func (r *contactRepo) scanOneRows(rows pgx.Rows) (*domain.Contact, error) {
	var c domain.Contact
	err := rows.Scan(
		&c.ID, &c.JID, &c.IsGroup, &c.Phone, &c.Name, &c.PushName,
		&c.AvatarURL, &c.LastSeenAt,
		&c.AssignedAgentID, &c.AssignedAt,
		&c.UnreadCountForMe,
		&c.CreatedAt, &c.UpdatedAt,
	)
	return &c, err
}
