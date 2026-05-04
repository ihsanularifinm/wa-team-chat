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

// nullableTime mengembalikan nil kalau t zero-value, supaya COALESCE DB default berfungsi.
func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

var ErrStatusNotFound = errors.New("status not found")

// StatusRepository mengelola penyimpanan WhatsApp statuses (stories).
type StatusRepository interface {
	// Insert idempotent via wa_message_id UNIQUE.
	Insert(ctx context.Context, s *domain.Status) (*domain.Status, error)
	// ListActive: status yang belum expired, diurut terbaru dulu.
	ListActive(ctx context.Context, limit int) ([]*domain.Status, error)
	// ListBySender ambil status aktif dari sender tertentu (my own: senderJID = own JID).
	ListBySender(ctx context.Context, senderJID string, limit int) ([]*domain.Status, error)
	// MarkViewedBy tambah viewerJID ke viewed_by kalau belum ada.
	MarkViewedBy(ctx context.Context, id uuid.UUID, viewerJID string) error
	// DeleteExpired hapus status yg expired > 1h lalu (cleanup cronjob).
	DeleteExpired(ctx context.Context) (int64, error)
}

type statusRepo struct {
	pool *pgxpool.Pool
}

func NewStatusRepository(pool *pgxpool.Pool) StatusRepository {
	return &statusRepo{pool: pool}
}

const statusCols = `id, wa_message_id, sender_jid, sender_name, is_from_me,
	message_type, content, media_url, media_mime, background_color, font_style,
	posted_at, expires_at, viewed_by, created_at`

func (r *statusRepo) Insert(ctx context.Context, s *domain.Status) (*domain.Status, error) {
	const q = `
		INSERT INTO statuses (
			id, wa_message_id, sender_jid, sender_name, is_from_me, message_type,
			content, media_url, media_mime, background_color, font_style,
			posted_at, expires_at
		) VALUES (
			COALESCE($1, gen_random_uuid()), $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			COALESCE($12, NOW()), COALESCE($13, NOW() + INTERVAL '24 hours')
		)
		ON CONFLICT (wa_message_id) DO NOTHING
		RETURNING ` + statusCols

	var out domain.Status
	err := r.pool.QueryRow(ctx, q,
		nullableUUID(s.ID),
		s.WAMessageID,
		s.SenderJID,
		s.SenderName,
		s.IsFromMe,
		s.MessageType,
		s.Content,
		s.MediaURL,
		s.MediaMime,
		s.BackgroundColor,
		s.FontStyle,
		nullableTime(s.PostedAt),
		nullableTime(s.ExpiresAt),
	).Scan(
		&out.ID, &out.WAMessageID, &out.SenderJID, &out.SenderName, &out.IsFromMe,
		&out.MessageType, &out.Content, &out.MediaURL, &out.MediaMime,
		&out.BackgroundColor, &out.FontStyle,
		&out.PostedAt, &out.ExpiresAt, &out.ViewedBy, &out.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil // duplicate (idempotent)
		}
		return nil, fmt.Errorf("insert status: %w", err)
	}
	return &out, nil
}

func (r *statusRepo) ListActive(ctx context.Context, limit int) ([]*domain.Status, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + statusCols + `
		FROM statuses
		WHERE expires_at > NOW()
		ORDER BY posted_at DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("list active statuses: %w", err)
	}
	defer rows.Close()
	return scanStatusList(rows)
}

func (r *statusRepo) ListBySender(ctx context.Context, senderJID string, limit int) ([]*domain.Status, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + statusCols + `
		FROM statuses
		WHERE sender_jid = $1 AND expires_at > NOW()
		ORDER BY posted_at DESC
		LIMIT $2`
	rows, err := r.pool.Query(ctx, q, senderJID, limit)
	if err != nil {
		return nil, fmt.Errorf("list statuses by sender: %w", err)
	}
	defer rows.Close()
	return scanStatusList(rows)
}

func (r *statusRepo) MarkViewedBy(ctx context.Context, id uuid.UUID, viewerJID string) error {
	const q = `
		UPDATE statuses
		SET viewed_by = (
			CASE WHEN NOT (viewed_by @> ARRAY[$2::text])
			     THEN array_append(viewed_by, $2::text)
			     ELSE viewed_by
			END
		)
		WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id, viewerJID)
	if err != nil {
		return fmt.Errorf("mark status viewed: %w", err)
	}
	return nil
}

func (r *statusRepo) DeleteExpired(ctx context.Context) (int64, error) {
	const q = `DELETE FROM statuses WHERE expires_at < NOW() - INTERVAL '1 hour'`
	ct, err := r.pool.Exec(ctx, q)
	if err != nil {
		return 0, fmt.Errorf("delete expired: %w", err)
	}
	return ct.RowsAffected(), nil
}

func scanStatusList(rows pgx.Rows) ([]*domain.Status, error) {
	out := []*domain.Status{}
	for rows.Next() {
		var s domain.Status
		err := rows.Scan(
			&s.ID, &s.WAMessageID, &s.SenderJID, &s.SenderName, &s.IsFromMe,
			&s.MessageType, &s.Content, &s.MediaURL, &s.MediaMime,
			&s.BackgroundColor, &s.FontStyle,
			&s.PostedAt, &s.ExpiresAt, &s.ViewedBy, &s.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}
