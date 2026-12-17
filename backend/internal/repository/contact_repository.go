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

// ContactListOpts agregat parameter untuk List supaya signature stabil saat
// future filter ditambahkan.
type ContactListOpts struct {
	AgentID uuid.UUID     // hitung unread_count_for_me; uuid.Nil = skip
	Filter  ContactFilter // assignment filter
	// VisibleTo != Nil membatasi hasil ke chat di antrean atau milik agen ini
	// (peran tanpa izin lihat semua chat, mis. L1).
	VisibleTo uuid.UUID
	Query   string        // search query (case-insensitive substring di name/push_name/phone/jid)
	TagIDs  []uuid.UUID   // intersect: kontak harus punya SEMUA tag IDs ini
	// Newsletters menentukan apakah hasil hanya newsletter / hanya non-newsletter.
	// "" / "exclude" = default: hanya DM + group (newsletter di-filter keluar).
	// "only" = hanya channel/newsletter.
	Newsletters string
	Limit       int
	Offset  int
}

// ContactRepository adalah kontrak akses data contact.
//
// Query read (List/FindByID/FindByJID) menerima `agentID` untuk menghitung
// `unread_count_for_me` (jumlah pesan incoming yang belum dibaca oleh agent
// tersebut). Pass uuid.Nil jika tidak butuh — counter akan 0.
//
// Tags TIDAK di-load otomatis di List (terlalu mahal). Caller yang butuh
// daftar tag detail per contact harus hydrate via TagRepository.ListForContact.
// FindByID/FindByJID akan hydrate Tags otomatis.
type ContactRepository interface {
	Upsert(ctx context.Context, c *domain.Contact) (*domain.Contact, error)
	FindByID(ctx context.Context, id, agentID uuid.UUID) (*domain.Contact, error)
	FindByJID(ctx context.Context, jid string, agentID uuid.UUID) (*domain.Contact, error)
	List(ctx context.Context, opts ContactListOpts) ([]*domain.Contact, int, error)
	// UpdateAvatar set avatar_url. Pakai pointer agar bisa set ke NULL bila perlu.
	UpdateAvatar(ctx context.Context, id uuid.UUID, url *string) error
	// UpdateLastSeen update last_seen_at; dipanggil saat presence/contact event
	// dari WhatsApp menandakan user aktif.
	UpdateLastSeen(ctx context.Context, jid string, t time.Time) error
	// UpdateAssignment set assigned_agent_id (NULL = unassign).
	// assigned_at di-set NOW() saat agentID != nil, di-NULL-kan saat unassign.
	UpdateAssignment(ctx context.Context, id uuid.UUID, agentID *uuid.UUID) (*domain.Contact, error)
	// Count mengembalikan total contact (untuk dashboard admin).
	Count(ctx context.Context) (int, error)
	// UpdatePinned / UpdateArchived / UpdateMuteUntil: synced dari AppState
	// event whatsmeow. Menerima JID string (bukan UUID) karena event-nya
	// datang dari WhatsApp, kita find by JID lalu update.
	UpdatePinned(ctx context.Context, jid string, pinned bool) error
	UpdateArchived(ctx context.Context, jid string, archived bool) error
	UpdateMuteUntil(ctx context.Context, jid string, until *time.Time) error
	// UpdateName update kolom name (saved contact dari address book phone).
	UpdateName(ctx context.Context, jid string, name *string) error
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
		INSERT INTO contacts (
			id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at,
			is_newsletter, newsletter_invite, newsletter_subscribers, newsletter_verified
		)
		VALUES (
			COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6, $7, COALESCE($8, NOW()),
			$9, $10, $11, $12
		)
		ON CONFLICT (jid) DO UPDATE SET
			is_group     = EXCLUDED.is_group OR contacts.is_group,
			phone        = COALESCE(EXCLUDED.phone, contacts.phone),
			name         = COALESCE(EXCLUDED.name, contacts.name),
			push_name    = COALESCE(EXCLUDED.push_name, contacts.push_name),
			avatar_url   = COALESCE(EXCLUDED.avatar_url, contacts.avatar_url),
			last_seen_at = COALESCE(EXCLUDED.last_seen_at, contacts.last_seen_at, NOW()),
			is_newsletter           = EXCLUDED.is_newsletter OR contacts.is_newsletter,
			newsletter_invite       = COALESCE(EXCLUDED.newsletter_invite, contacts.newsletter_invite),
			newsletter_subscribers  = COALESCE(EXCLUDED.newsletter_subscribers, contacts.newsletter_subscribers),
			newsletter_verified     = EXCLUDED.newsletter_verified OR contacts.newsletter_verified,
			updated_at   = NOW()
		RETURNING id, jid, is_group, phone, name, push_name, avatar_url, last_seen_at,
				  assigned_agent_id, assigned_at,
				  is_pinned, is_archived, mute_until,
				  is_newsletter, newsletter_invite, newsletter_subscribers, newsletter_verified,
				  created_at, updated_at`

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
		c.IsNewsletter,
		c.NewsletterInvite,
		c.NewsletterSubscribers,
		c.NewsletterVerified,
	).Scan(
		&out.ID, &out.JID, &out.IsGroup, &out.Phone, &out.Name, &out.PushName,
		&out.AvatarURL, &out.LastSeenAt,
		&out.AssignedAgentID, &out.AssignedAt,
		&out.IsPinned, &out.IsArchived, &out.MuteUntil,
		&out.IsNewsletter, &out.NewsletterInvite, &out.NewsletterSubscribers, &out.NewsletterVerified,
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
				  assigned_agent_id, assigned_at,
				  is_pinned, is_archived, mute_until,
				  is_newsletter, newsletter_invite, newsletter_subscribers, newsletter_verified,
				  created_at, updated_at`

	var out domain.Contact
	err := r.pool.QueryRow(ctx, q, id, agentID).Scan(
		&out.ID, &out.JID, &out.IsGroup, &out.Phone, &out.Name, &out.PushName,
		&out.AvatarURL, &out.LastSeenAt,
		&out.AssignedAgentID, &out.AssignedAt,
		&out.IsPinned, &out.IsArchived, &out.MuteUntil,
		&out.IsNewsletter, &out.NewsletterInvite, &out.NewsletterSubscribers, &out.NewsletterVerified,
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

// UpdatePinned pin/unpin contact by JID.
func (r *contactRepo) UpdatePinned(ctx context.Context, jid string, pinned bool) error {
	const q = `UPDATE contacts SET is_pinned = $2, updated_at = NOW() WHERE jid = $1`
	_, err := r.pool.Exec(ctx, q, jid, pinned)
	if err != nil {
		return fmt.Errorf("update pinned: %w", err)
	}
	return nil
}

// UpdateArchived archive/unarchive contact by JID.
func (r *contactRepo) UpdateArchived(ctx context.Context, jid string, archived bool) error {
	const q = `UPDATE contacts SET is_archived = $2, updated_at = NOW() WHERE jid = $1`
	_, err := r.pool.Exec(ctx, q, jid, archived)
	if err != nil {
		return fmt.Errorf("update archived: %w", err)
	}
	return nil
}

// UpdateMuteUntil set mute_until (nil = unmute).
func (r *contactRepo) UpdateMuteUntil(ctx context.Context, jid string, until *time.Time) error {
	const q = `UPDATE contacts SET mute_until = $2, updated_at = NOW() WHERE jid = $1`
	_, err := r.pool.Exec(ctx, q, jid, until)
	if err != nil {
		return fmt.Errorf("update mute_until: %w", err)
	}
	return nil
}

// UpdateName set saved contact name (dari address book phone).
func (r *contactRepo) UpdateName(ctx context.Context, jid string, name *string) error {
	const q = `UPDATE contacts SET name = $2, updated_at = NOW() WHERE jid = $1`
	_, err := r.pool.Exec(ctx, q, jid, name)
	if err != nil {
		return fmt.Errorf("update name: %w", err)
	}
	return nil
}

// Count mengembalikan total contact (untuk metric dashboard admin).
func (r *contactRepo) Count(ctx context.Context) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM contacts`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count contacts: %w", err)
	}
	return n, nil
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
	CASE WHEN $AGENT$::text = '' THEN 0
	     ELSE COALESCE((
	         SELECT COUNT(*) FROM messages m
	         WHERE m.contact_id = c.id
	           AND m.is_from_me = FALSE
	           AND m.mentions_me = TRUE
	           AND NOT (m.read_by @> ARRAY[$AGENT$::text])
	     ), 0)
	END AS mention_unread_count_for_me,
	c.is_pinned, c.is_archived, c.mute_until,
	c.is_newsletter, c.newsletter_invite, c.newsletter_subscribers, c.newsletter_verified,
	c.created_at, c.updated_at,
	lm.content AS last_message_preview,
	lm.message_type AS last_message_type,
	lm.is_from_me AS last_message_from_me,
	lm.timestamp AS last_message_at,
	lm.sender_name AS last_message_sender_name`

// agentIDStr returns string form of agentID atau empty string kalau Nil
// (artinya: tidak hitung unread, biar SQL hemat).
func agentIDStr(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

// lateralLastMessage adalah LATERAL join ke pesan terakhir per contact,
// dipakai untuk denormalize last-message preview di sidebar. Kita ambil
// content, type, from_me, timestamp, dan sender_name (full name agent
// kalau outgoing). Untuk incoming group, sender_name diisi dari push_name
// atau participant_jid supaya FE bisa tampilkan "[Nama]: pesan".
const lateralLastMessage = `
	LEFT JOIN LATERAL (
		SELECT m.content, m.message_type, m.is_from_me, m.timestamp,
			CASE
				WHEN m.is_from_me THEN u.full_name
				WHEN c.is_group THEN COALESCE(m.participant_pushname, NULLIF(split_part(m.participant_jid, '@', 1), ''))
				ELSE NULL
			END AS sender_name
		FROM messages m
		LEFT JOIN users u ON u.id = m.sender_id
		WHERE m.contact_id = c.id
		ORDER BY m.timestamp DESC
		LIMIT 1
	) lm ON TRUE`

func (r *contactRepo) FindByID(ctx context.Context, id, agentID uuid.UUID) (*domain.Contact, error) {
	q := `SELECT ` + replaceAgentParam(selectContactCols, "$2") + ` FROM contacts c ` + lateralLastMessage + ` WHERE c.id = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, id, agentIDStr(agentID)))
}

func (r *contactRepo) FindByJID(ctx context.Context, jid string, agentID uuid.UUID) (*domain.Contact, error) {
	q := `SELECT ` + replaceAgentParam(selectContactCols, "$2") + ` FROM contacts c ` + lateralLastMessage + ` WHERE c.jid = $1`
	return r.scanOne(r.pool.QueryRow(ctx, q, jid, agentIDStr(agentID)))
}

// List mengembalikan contacts diurut paling baru aktif. Memberi total count untuk pagination.
// Lihat ContactListOpts untuk dokumentasi setiap field.
func (r *contactRepo) List(ctx context.Context, opts ContactListOpts) ([]*domain.Contact, int, error) {
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 50
	}
	if opts.Offset < 0 {
		opts.Offset = 0
	}

	// Bangun WHERE secara dinamis. Kita pakai positional args dengan counter
	// supaya nomor $N selalu konsisten antara count query dan main query.
	var (
		whereParts []string
		commonArgs []any // args yang dipakai di countQ DAN mainQ
		paramN     = 0
		next       = func() string { paramN++; return fmt.Sprintf("$%d", paramN) }
	)

	switch opts.Filter {
	case ContactFilterMine:
		if opts.AgentID == uuid.Nil {
			return nil, 0, errors.New("filter=mine butuh agent context")
		}
		whereParts = append(whereParts, "c.assigned_agent_id = "+next())
		commonArgs = append(commonArgs, opts.AgentID)
	case ContactFilterUnassigned:
		whereParts = append(whereParts, "c.assigned_agent_id IS NULL")
	}
	if opts.VisibleTo != uuid.Nil {
		whereParts = append(whereParts, "(c.assigned_agent_id IS NULL OR c.assigned_agent_id = "+next()+")")
		commonArgs = append(commonArgs, opts.VisibleTo)
	}

	// Newsletter filter — default exclude supaya tab DM/Group/Mine tidak
	// tercampur channel feed.
	switch opts.Newsletters {
	case "only":
		whereParts = append(whereParts, "c.is_newsletter = TRUE")
	case "include":
		// no extra filter
	default:
		whereParts = append(whereParts, "c.is_newsletter = FALSE")
	}

	if q := strings.TrimSpace(opts.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		p := next()
		whereParts = append(whereParts,
			`(LOWER(c.name) LIKE `+p+
				` OR LOWER(c.push_name) LIKE `+p+
				` OR LOWER(c.phone) LIKE `+p+
				` OR LOWER(c.jid) LIKE `+p+`)`,
		)
		commonArgs = append(commonArgs, like)
	}

	if len(opts.TagIDs) > 0 {
		p := next()
		whereParts = append(whereParts,
			`c.id IN (
				SELECT contact_id FROM contact_tags
				WHERE tag_id = ANY(`+p+`)
				GROUP BY contact_id
				HAVING COUNT(DISTINCT tag_id) = `+fmt.Sprint(len(opts.TagIDs))+`
			)`,
		)
		commonArgs = append(commonArgs, opts.TagIDs)
	}

	where := ""
	if len(whereParts) > 0 {
		where = "WHERE " + strings.Join(whereParts, " AND ")
	}

	// Count query — reuse commonArgs apa adanya.
	countQ := `SELECT COUNT(*) FROM contacts c ` + where
	var total int
	if err := r.pool.QueryRow(ctx, countQ, commonArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count contacts: %w", err)
	}

	// Main query: tambah agentID, limit, offset di belakang.
	agentRef := next()
	limitRef := next()
	offsetRef := next()
	mainArgs := append(commonArgs, agentIDStr(opts.AgentID), opts.Limit, opts.Offset)

	q := `SELECT ` + replaceAgentParam(selectContactCols, agentRef) + `
		FROM contacts c
		` + lateralLastMessage + `
		` + where + `
		ORDER BY c.is_pinned DESC, COALESCE(lm.timestamp, c.updated_at) DESC
		LIMIT ` + limitRef + ` OFFSET ` + offsetRef

	rows, err := r.pool.Query(ctx, q, mainArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("query contacts: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.Contact, 0, opts.Limit)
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
		&c.MentionUnreadCountForMe,
		&c.IsPinned, &c.IsArchived, &c.MuteUntil,
		&c.IsNewsletter, &c.NewsletterInvite, &c.NewsletterSubscribers, &c.NewsletterVerified,
		&c.CreatedAt, &c.UpdatedAt,
		&c.LastMessagePreview, &c.LastMessageType, &c.LastMessageFromMe,
		&c.LastMessageAt, &c.LastMessageSenderName,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrContactNotFound
		}
		return nil, err
	}
	// Selalu init slice supaya JSON keluar `[]` bukan `null`. Caller boleh
	// hydrate via TagRepository.ListForContact tanpa khawatir nil deref.
	c.Tags = []domain.Tag{}
	return &c, nil
}

func (r *contactRepo) scanOneRows(rows pgx.Rows) (*domain.Contact, error) {
	var c domain.Contact
	err := rows.Scan(
		&c.ID, &c.JID, &c.IsGroup, &c.Phone, &c.Name, &c.PushName,
		&c.AvatarURL, &c.LastSeenAt,
		&c.AssignedAgentID, &c.AssignedAt,
		&c.UnreadCountForMe,
		&c.MentionUnreadCountForMe,
		&c.IsPinned, &c.IsArchived, &c.MuteUntil,
		&c.IsNewsletter, &c.NewsletterInvite, &c.NewsletterSubscribers, &c.NewsletterVerified,
		&c.CreatedAt, &c.UpdatedAt,
		&c.LastMessagePreview, &c.LastMessageType, &c.LastMessageFromMe,
		&c.LastMessageAt, &c.LastMessageSenderName,
	)
	if err != nil {
		return nil, err
	}
	c.Tags = []domain.Tag{}
	return &c, nil
}
