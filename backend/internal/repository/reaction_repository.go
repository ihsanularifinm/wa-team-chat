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

// ReactionRepository mengelola reaksi emoji per pesan.
//
// Perilaku mengikuti WA:
//   - Setiap reactor_jid hanya boleh 1 reaksi per pesan. Emit reaksi baru =
//     ganti yang lama (upsert).
//   - Emoji kosong "" berarti reaksi dihapus (delete row).
type ReactionRepository interface {
	// Set reaksi (upsert). emoji kosong = delete.
	Set(ctx context.Context, r *domain.MessageReaction) (*domain.MessageReaction, bool, error)
	// ListByMessage mengembalikan semua reaksi untuk satu pesan.
	ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*domain.MessageReaction, error)
	// ListByMessages bulk fetch untuk hydrate list pesan. Return map[messageID]->[]reactions.
	ListByMessages(ctx context.Context, messageIDs []uuid.UUID) (map[uuid.UUID][]*domain.MessageReaction, error)
}

type reactionRepo struct {
	pool *pgxpool.Pool
}

func NewReactionRepository(pool *pgxpool.Pool) ReactionRepository {
	return &reactionRepo{pool: pool}
}

const reactionCols = `id, message_id, reactor_jid, is_from_me, emoji, reacted_at`

// Set meng-upsert reaksi. Return (row, deleted, err) — deleted=true kalau
// emoji kosong dan reaksi sebelumnya dihapus.
func (r *reactionRepo) Set(ctx context.Context, in *domain.MessageReaction) (*domain.MessageReaction, bool, error) {
	// Emoji kosong → delete reaksi existing (kalau ada).
	if in.Emoji == "" {
		ct, err := r.pool.Exec(ctx,
			`DELETE FROM message_reactions WHERE message_id = $1 AND reactor_jid = $2`,
			in.MessageID, in.ReactorJID)
		if err != nil {
			return nil, false, fmt.Errorf("delete reaction: %w", err)
		}
		return nil, ct.RowsAffected() > 0, nil
	}
	const q = `
		INSERT INTO message_reactions (message_id, reactor_jid, is_from_me, emoji, reacted_at)
		VALUES ($1, $2, $3, $4, COALESCE($5, NOW()))
		ON CONFLICT (message_id, reactor_jid) DO UPDATE SET
			emoji = EXCLUDED.emoji,
			is_from_me = EXCLUDED.is_from_me,
			reacted_at = EXCLUDED.reacted_at
		RETURNING ` + reactionCols
	var out domain.MessageReaction
	var reactedAt any
	if !in.ReactedAt.IsZero() {
		reactedAt = in.ReactedAt
	}
	err := r.pool.QueryRow(ctx, q, in.MessageID, in.ReactorJID, in.IsFromMe, in.Emoji, reactedAt).Scan(
		&out.ID, &out.MessageID, &out.ReactorJID, &out.IsFromMe, &out.Emoji, &out.ReactedAt,
	)
	if err != nil {
		return nil, false, fmt.Errorf("set reaction: %w", err)
	}
	return &out, false, nil
}

func (r *reactionRepo) ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*domain.MessageReaction, error) {
	q := `SELECT ` + reactionCols + ` FROM message_reactions WHERE message_id = $1 ORDER BY reacted_at ASC`
	rows, err := r.pool.Query(ctx, q, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReactions(rows)
}

func (r *reactionRepo) ListByMessages(ctx context.Context, messageIDs []uuid.UUID) (map[uuid.UUID][]*domain.MessageReaction, error) {
	out := make(map[uuid.UUID][]*domain.MessageReaction)
	if len(messageIDs) == 0 {
		return out, nil
	}
	q := `SELECT ` + reactionCols + ` FROM message_reactions WHERE message_id = ANY($1) ORDER BY reacted_at ASC`
	rows, err := r.pool.Query(ctx, q, messageIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rc domain.MessageReaction
		if err := rows.Scan(&rc.ID, &rc.MessageID, &rc.ReactorJID, &rc.IsFromMe, &rc.Emoji, &rc.ReactedAt); err != nil {
			return nil, err
		}
		out[rc.MessageID] = append(out[rc.MessageID], &rc)
	}
	return out, rows.Err()
}

func scanReactions(rows pgx.Rows) ([]*domain.MessageReaction, error) {
	out := []*domain.MessageReaction{}
	for rows.Next() {
		var rc domain.MessageReaction
		if err := rows.Scan(&rc.ID, &rc.MessageID, &rc.ReactorJID, &rc.IsFromMe, &rc.Emoji, &rc.ReactedAt); err != nil {
			return nil, err
		}
		out = append(out, &rc)
	}
	return out, rows.Err()
}

// ErrReactionNotFound (unused for now; kept for future API needs).
var ErrReactionNotFound = errors.New("reaction not found")
