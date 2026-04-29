package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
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

	const q = `
		WITH ins AS (
			INSERT INTO messages (
				id, contact_id, wa_message_id, sender_id, is_from_me, message_type,
				content, media_url, media_mime, quoted_id, read_by, timestamp
			)
			VALUES (
				COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
			)
			ON CONFLICT (wa_message_id) DO NOTHING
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
		m.IsFromMe,
		m.MessageType,
		m.Content,
		m.MediaURL,
		m.MediaMime,
		nullableUUIDPtr(m.QuotedID),
		m.ReadBy,
		m.Timestamp,
	).Scan(&m.ID, &m.CreatedAt, &inserted)
	if err != nil {
		return false, fmt.Errorf("insert message: %w", err)
	}
	return inserted, nil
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
			m.id, m.contact_id, m.wa_message_id, m.sender_id, m.is_from_me,
			m.message_type, m.content, m.media_url, m.media_mime, m.quoted_id,
			m.read_by, m.timestamp, m.created_at,
			u.full_name, u.username
		FROM messages m
		LEFT JOIN users u ON u.id = m.sender_id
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
			&m.ID, &m.ContactID, &m.WAMessageID, &m.SenderID, &m.IsFromMe,
			&m.MessageType, &m.Content, &m.MediaURL, &m.MediaMime, &m.QuotedID,
			&m.ReadBy, &m.Timestamp, &m.CreatedAt,
			&m.SenderName, &m.SenderUsername,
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

// nullableUUIDPtr untuk pointer UUID (nil-safe).
func nullableUUIDPtr(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return *id
}
