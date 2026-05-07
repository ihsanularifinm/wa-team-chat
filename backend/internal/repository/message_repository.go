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

// ErrMessageNotFound dikembalikan saat message tidak ditemukan.
var ErrMessageNotFound = errors.New("message not found")

// MessageRepository adalah kontrak akses data message.
type MessageRepository interface {
	// Insert menyimpan pesan secara idempotent: jika wa_message_id sudah ada,
	// pesan existing-nya yang dipakai (m.ID & m.CreatedAt diisi). inserted=true
	// hanya ketika row baru benar-benar dibuat.
	Insert(ctx context.Context, m *domain.Message) (inserted bool, err error)
	ListByContact(ctx context.Context, contactID uuid.UUID, limit, offset int) ([]*domain.Message, error)
	MarkRead(ctx context.Context, messageID, agentID uuid.UUID) error
	// MarkContactRead menandai semua incoming msg dari contact yang belum dibaca
	// agent ini sebagai "sudah dibaca". Mengembalikan ID pesan yang baru di-mark.
	MarkContactRead(ctx context.Context, contactID, agentID uuid.UUID) ([]uuid.UUID, error)
	// UpdateDeliveryStatus update kolom delivery_status (+ delivered_at / read_at)
	// untuk satu wa_message_id. Mengembalikan domain.Message hasil UPDATE
	// (atau ErrMessageNotFound jika tidak match).
	UpdateDeliveryStatus(ctx context.Context, waMsgID, status string, ts time.Time) (*domain.Message, error)
	// FindIDByWAID melookup UUID internal berdasarkan wa_message_id (digunakan
	// untuk resolve quoted_id saat memproses ContextInfo). Return uuid.Nil + nil
	// kalau tidak ditemukan (bukan error — quoted msg mungkin belum ter-import).
	FindIDByWAID(ctx context.Context, waMsgID string) (uuid.UUID, error)
	// FindByID mengambil satu pesan lengkap (untuk resolve quote saat send).
	FindByID(ctx context.Context, id uuid.UUID) (*domain.Message, error)
	// CountSince menghitung jumlah pesan dengan timestamp >= since.
	// Untuk dashboard "pesan hari ini" pass start-of-today.
	CountSince(ctx context.Context, since time.Time) (int, error)
	// SetStarred update flag starred untuk satu pesan.
	SetStarred(ctx context.Context, id uuid.UUID, starred bool) error
	// SetStarredByWAID update flag starred berdasarkan wa_message_id (utk
	// AppState event dari device lain).
	SetStarredByWAID(ctx context.Context, waMsgID string, starred bool) error
	// ListStarred mengembalikan pesan yang starred, terbaru dulu.
	ListStarred(ctx context.Context, limit int) ([]*domain.Message, error)
	// UpdateContentByWAID set kolom content untuk pesan tertentu. Dipakai
	// untuk update entry call saat menerima CallTerminate (state berubah
	// dari "ringing" → "missed"/"answered"/"rejected"/"ended").
	UpdateContentByWAID(ctx context.Context, waMsgID, content string) error
}

type messageRepo struct {
	pool *pgxpool.Pool
}

// NewMessageRepository membuat instance MessageRepository.
func NewMessageRepository(pool *pgxpool.Pool) MessageRepository {
	return &messageRepo{pool: pool}
}

// Insert menyimpan satu pesan baru secara idempotent terhadap wa_message_id.
// Jika row dengan wa_message_id sama sudah ada, ID & CreatedAt diisi dari row
// existing dan inserted=false. Untuk row dengan wa_message_id NULL (mis. echo
// internal), insert selalu berhasil (inserted=true).
func (r *messageRepo) Insert(ctx context.Context, m *domain.Message) (bool, error) {
	if m.ReadBy == nil {
		m.ReadBy = []string{}
	}
	if m.DeliveryStatus == "" {
		if m.IsFromMe {
			m.DeliveryStatus = domain.DeliverySent
		} else {
			m.DeliveryStatus = domain.DeliveryDelivered
		}
	}

	// Index uq_messages_wa_id adalah PARTIAL unique (WHERE wa_message_id IS NOT
	// NULL). Postgres butuh predicate yang sama persis di ON CONFLICT supaya
	// arbiter index ter-infer. Tanpa ini: ERROR 42P10 "no unique or exclusion
	// constraint matching the ON CONFLICT specification".
	//
	// Kalau wa_message_id IS NULL (mis. echo internal), ON CONFLICT predicate
	// tidak match sehingga clause diabaikan dan INSERT lanjut normal — sub-query
	// kedua juga aman karena `wa_message_id = NULL` selalu false.
	const q = `
		WITH ins AS (
			INSERT INTO messages (
				id, contact_id, wa_message_id, sender_id, participant_jid, participant_pushname,
				is_from_me, message_type, content, media_url, media_mime, quoted_id, read_by,
				delivery_status, delivered_at, read_at, timestamp, mentions_me
			)
			VALUES (
				COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6,
				$7, $8, $9, $10, $11, $12, $13,
				$14, $15, $16, $17, $18
			)
			ON CONFLICT (wa_message_id) WHERE wa_message_id IS NOT NULL DO NOTHING
			RETURNING id, created_at
		)
		SELECT id, created_at, TRUE  AS inserted FROM ins
		UNION ALL
		SELECT id, created_at, FALSE AS inserted FROM messages
		WHERE wa_message_id = $3 AND NOT EXISTS (SELECT 1 FROM ins)
		LIMIT 1`

	var inserted bool
	err := r.pool.QueryRow(ctx, q,
		nullableUUID(m.ID),
		m.ContactID,
		m.WAMessageID,
		nullableUUIDPtr(m.SenderID),
		m.ParticipantJID,
		m.ParticipantPushName,
		m.IsFromMe,
		m.MessageType,
		m.Content,
		m.MediaURL,
		m.MediaMime,
		nullableUUIDPtr(m.QuotedID),
		m.ReadBy,
		m.DeliveryStatus,
		m.DeliveredAt,
		m.ReadAt,
		m.Timestamp,
		m.MentionsMe,
	).Scan(&m.ID, &m.CreatedAt, &inserted)
	if err != nil {
		return false, fmt.Errorf("insert message: %w", err)
	}
	return inserted, nil
}

// UpdateDeliveryStatus meng-update kolom delivery_status (+ delivered_at /
// read_at sesuai status) untuk satu pesan yang diidentifikasi via wa_message_id.
// Mengembalikan row hasil update; ErrMessageNotFound jika wa_id tidak ditemukan.
func (r *messageRepo) UpdateDeliveryStatus(ctx context.Context, waMsgID, status string, ts time.Time) (*domain.Message, error) {
	// Status priority: read > played > delivered > sent > pending.
	// Jangan downgrade (mis. dari read ke delivered).
	const q = `
		UPDATE messages m
		SET
			delivery_status = CASE
				WHEN m.delivery_status = 'read' AND $2 IN ('delivered','sent','played','pending') THEN m.delivery_status
				WHEN m.delivery_status = 'played' AND $2 IN ('delivered','sent','pending') THEN m.delivery_status
				WHEN m.delivery_status = 'delivered' AND $2 IN ('sent','pending') THEN m.delivery_status
				ELSE $2
			END,
			delivered_at = CASE
				WHEN $2 IN ('delivered','read','played') AND m.delivered_at IS NULL THEN $3
				ELSE m.delivered_at
			END,
			read_at = CASE
				WHEN $2 = 'read' AND m.read_at IS NULL THEN $3
				ELSE m.read_at
			END
		WHERE m.wa_message_id = $1
		RETURNING
			m.id, m.contact_id, m.wa_message_id, m.sender_id, m.participant_jid, m.participant_pushname,
			m.is_from_me, m.message_type, m.content, m.media_url, m.media_mime,
			m.quoted_id, m.read_by, m.delivery_status, m.delivered_at, m.read_at,
			m.timestamp, m.created_at, m.mentions_me, m.starred`

	row := r.pool.QueryRow(ctx, q, waMsgID, status, ts)
	var m domain.Message
	if err := row.Scan(
		&m.ID, &m.ContactID, &m.WAMessageID, &m.SenderID, &m.ParticipantJID, &m.ParticipantPushName,
		&m.IsFromMe, &m.MessageType, &m.Content, &m.MediaURL, &m.MediaMime,
		&m.QuotedID, &m.ReadBy, &m.DeliveryStatus, &m.DeliveredAt, &m.ReadAt,
		&m.Timestamp, &m.CreatedAt, &m.MentionsMe, &m.Starred,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMessageNotFound
		}
		return nil, fmt.Errorf("update delivery status: %w", err)
	}
	if m.ReadBy == nil {
		m.ReadBy = []string{}
	}
	return &m, nil
}

// FindIDByWAID resolve UUID internal dari wa_message_id (untuk quoted_id lookup).
func (r *messageRepo) FindIDByWAID(ctx context.Context, waMsgID string) (uuid.UUID, error) {
	if waMsgID == "" {
		return uuid.Nil, nil
	}
	const q = `SELECT id FROM messages WHERE wa_message_id = $1 LIMIT 1`
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, q, waMsgID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil // quoted message belum ada di DB — tidak fatal
		}
		return uuid.Nil, fmt.Errorf("find message by wa_id: %w", err)
	}
	return id, nil
}

// FindByID mengembalikan satu pesan dari DB.
func (r *messageRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Message, error) {
	const q = `
		SELECT
			id, contact_id, wa_message_id, sender_id, participant_jid, participant_pushname,
			is_from_me, message_type, content, media_url, media_mime, quoted_id, read_by,
			delivery_status, delivered_at, read_at, timestamp, created_at, mentions_me, starred
		FROM messages WHERE id = $1`
	var m domain.Message
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&m.ID, &m.ContactID, &m.WAMessageID, &m.SenderID, &m.ParticipantJID, &m.ParticipantPushName,
		&m.IsFromMe, &m.MessageType, &m.Content, &m.MediaURL, &m.MediaMime,
		&m.QuotedID, &m.ReadBy, &m.DeliveryStatus, &m.DeliveredAt, &m.ReadAt,
		&m.Timestamp, &m.CreatedAt, &m.MentionsMe, &m.Starred,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMessageNotFound
		}
		return nil, fmt.Errorf("find message: %w", err)
	}
	if m.ReadBy == nil {
		m.ReadBy = []string{}
	}
	return &m, nil
}

// CountSince menghitung jumlah message dengan timestamp >= since.
// Dipakai untuk metric "pesan hari ini" di dashboard admin.
func (r *messageRepo) CountSince(ctx context.Context, since time.Time) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM messages WHERE timestamp >= $1`, since).Scan(&n); err != nil {
		return 0, fmt.Errorf("count messages since: %w", err)
	}
	return n, nil
}

// MarkContactRead menandai semua pesan incoming dari contact (yang belum dibaca
// agent ini) sebagai sudah dibaca. Mengembalikan list ID message yang ter-update.
func (r *messageRepo) MarkContactRead(ctx context.Context, contactID, agentID uuid.UUID) ([]uuid.UUID, error) {
	const q = `
		UPDATE messages
		SET read_by = array_append(read_by, $2::TEXT)
		WHERE contact_id = $1
		  AND is_from_me = FALSE
		  AND NOT (read_by @> ARRAY[$2::TEXT])
		RETURNING id`

	rows, err := r.pool.Query(ctx, q, contactID, agentID.String())
	if err != nil {
		return nil, fmt.Errorf("mark contact read: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListByContact mengembalikan pesan untuk satu contact, terbaru dulu.
// Join dengan users untuk denormalize sender_name & sender_username.
func (r *messageRepo) ListByContact(ctx context.Context, contactID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	const q = `
		SELECT
			m.id, m.contact_id, m.wa_message_id, m.sender_id, m.participant_jid, m.participant_pushname,
			m.is_from_me, m.message_type, m.content, m.media_url, m.media_mime,
			m.quoted_id, m.read_by, m.delivery_status, m.delivered_at, m.read_at,
			m.timestamp, m.created_at, m.mentions_me, m.starred,
			u.full_name, u.username,
			q.content, q.message_type, q.is_from_me
		FROM messages m
		LEFT JOIN users u ON u.id = m.sender_id
		LEFT JOIN messages q ON q.id = m.quoted_id
		WHERE m.contact_id = $1
		ORDER BY m.timestamp DESC
		LIMIT $2 OFFSET $3`

	rows, err := r.pool.Query(ctx, q, contactID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.Message, 0, limit)
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(
			&m.ID, &m.ContactID, &m.WAMessageID, &m.SenderID, &m.ParticipantJID, &m.ParticipantPushName,
			&m.IsFromMe, &m.MessageType, &m.Content, &m.MediaURL, &m.MediaMime,
			&m.QuotedID, &m.ReadBy, &m.DeliveryStatus, &m.DeliveredAt, &m.ReadAt,
			&m.Timestamp, &m.CreatedAt, &m.MentionsMe, &m.Starred,
			&m.SenderName, &m.SenderUsername,
			&m.QuotedContent, &m.QuotedMessageType, &m.QuotedIsFromMe,
		); err != nil {
			return nil, err
		}
		if m.ReadBy == nil {
			m.ReadBy = []string{}
		}
		out = append(out, &m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkRead menambahkan agentID ke array read_by message ini (idempotent: tidak duplicate).
func (r *messageRepo) MarkRead(ctx context.Context, messageID, agentID uuid.UUID) error {
	const q = `
		UPDATE messages
		SET read_by = array_append(read_by, $2::TEXT)
		WHERE id = $1 AND NOT (read_by @> ARRAY[$2::TEXT])`

	cmd, err := r.pool.Exec(ctx, q, messageID, agentID.String())
	if err != nil {
		return fmt.Errorf("mark read: %w", err)
	}

	if cmd.RowsAffected() == 0 {
		// Cek apakah message memang ada
		var exists bool
		const checkQ = `SELECT EXISTS(SELECT 1 FROM messages WHERE id = $1)`
		if e := r.pool.QueryRow(ctx, checkQ, messageID).Scan(&exists); e != nil {
			return e
		}
		if !exists {
			return ErrMessageNotFound
		}
		// Sudah read — no-op
	}
	return nil
}

// SetStarred toggle starred flag untuk pesan.
func (r *messageRepo) SetStarred(ctx context.Context, id uuid.UUID, starred bool) error {
	const q = `UPDATE messages SET starred = $2 WHERE id = $1`
	ct, err := r.pool.Exec(ctx, q, id, starred)
	if err != nil {
		return fmt.Errorf("set starred: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrMessageNotFound
	}
	return nil
}

// SetStarredByWAID sama tapi berdasarkan wa_message_id (utk AppState event).
func (r *messageRepo) SetStarredByWAID(ctx context.Context, waMsgID string, starred bool) error {
	const q = `UPDATE messages SET starred = $2 WHERE wa_message_id = $1`
	_, err := r.pool.Exec(ctx, q, waMsgID, starred)
	if err != nil {
		return fmt.Errorf("set starred by wa id: %w", err)
	}
	return nil
}

// UpdateContentByWAID hanya men-set kolom content. Dipakai oleh handler call
// untuk menulis state final ("missed", "answered", dll) saat CallTerminate
// tiba. Tidak menggeser timestamp / delivery status.
func (r *messageRepo) UpdateContentByWAID(ctx context.Context, waMsgID, content string) error {
	if waMsgID == "" {
		return nil
	}
	const q = `UPDATE messages SET content = $2 WHERE wa_message_id = $1`
	_, err := r.pool.Exec(ctx, q, waMsgID, content)
	if err != nil {
		return fmt.Errorf("update content by wa id: %w", err)
	}
	return nil
}

// ListStarred mengembalikan pesan yang starred, terbaru dulu.
func (r *messageRepo) ListStarred(ctx context.Context, limit int) ([]*domain.Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	const q = `
		SELECT
			m.id, m.contact_id, m.wa_message_id, m.sender_id, m.participant_jid, m.participant_pushname,
			m.is_from_me, m.message_type, m.content, m.media_url, m.media_mime,
			m.quoted_id, m.read_by, m.delivery_status, m.delivered_at, m.read_at,
			m.timestamp, m.created_at, m.mentions_me, m.starred,
			u.full_name, u.username,
			q.content, q.message_type, q.is_from_me
		FROM messages m
		LEFT JOIN users u ON u.id = m.sender_id
		LEFT JOIN messages q ON q.id = m.quoted_id
		WHERE m.starred = TRUE
		ORDER BY m.timestamp DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("list starred: %w", err)
	}
	defer rows.Close()
	out := []*domain.Message{}
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(
			&m.ID, &m.ContactID, &m.WAMessageID, &m.SenderID, &m.ParticipantJID, &m.ParticipantPushName,
			&m.IsFromMe, &m.MessageType, &m.Content, &m.MediaURL, &m.MediaMime,
			&m.QuotedID, &m.ReadBy, &m.DeliveryStatus, &m.DeliveredAt, &m.ReadAt,
			&m.Timestamp, &m.CreatedAt, &m.MentionsMe, &m.Starred,
			&m.SenderName, &m.SenderUsername,
			&m.QuotedContent, &m.QuotedMessageType, &m.QuotedIsFromMe,
		); err != nil {
			return nil, err
		}
		if m.ReadBy == nil {
			m.ReadBy = []string{}
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// nullableUUIDPtr untuk pointer UUID (nil-safe).
func nullableUUIDPtr(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return *id
}
