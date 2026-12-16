package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

var (
	ErrRouteNotFound      = errors.New("aturan rute tidak ditemukan")
	ErrRouteAliasConflict = errors.New("nomor alias sudah dipakai aturan alihkan lain")
)

// RouteRepository mengelola aturan rute, audit perubahannya, dan log kiriman.
type RouteRepository interface {
	List(ctx context.Context) ([]*domain.RouteRule, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.RouteRule, error)
	// Create/Update/SoftDelete juga menulis baris audit (route_rule_changes)
	// dalam transaksi yang sama.
	Create(ctx context.Context, r *domain.RouteRule, actor uuid.UUID) (*domain.RouteRule, error)
	Update(ctx context.Context, r *domain.RouteRule, actor uuid.UUID) (*domain.RouteRule, error)
	SoftDelete(ctx context.Context, id, actor uuid.UUID) error
	InsertLog(ctx context.Context, l *domain.RouteLog) error
	ListLogs(ctx context.Context, limit int) ([]*domain.RouteLog, error)
}

type routeRepo struct {
	pool *pgxpool.Pool
}

func NewRouteRepository(pool *pgxpool.Pool) RouteRepository {
	return &routeRepo{pool: pool}
}

const routeSelect = `
	SELECT r.id, r.name, r.kind, r.match_phone, r.match_text, r.target_jid,
	       COALESCE(c.name, c.push_name), r.mask_personal, r.is_active, r.note,
	       r.created_by, r.created_at, r.updated_at
	FROM route_rules r
	LEFT JOIN contacts c ON c.jid = r.target_jid`

func scanRoute(row pgx.Row) (*domain.RouteRule, error) {
	var r domain.RouteRule
	err := row.Scan(&r.ID, &r.Name, &r.Kind, &r.MatchPhone, &r.MatchText, &r.TargetJID,
		&r.TargetName, &r.MaskPersonal, &r.IsActive, &r.Note, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrRouteNotFound
		}
		return nil, err
	}
	return &r, nil
}

func (r *routeRepo) List(ctx context.Context) ([]*domain.RouteRule, error) {
	rows, err := r.pool.Query(ctx, routeSelect+` WHERE r.deleted_at IS NULL ORDER BY r.kind DESC, r.name`)
	if err != nil {
		return nil, fmt.Errorf("list route rules: %w", err)
	}
	defer rows.Close()
	var out []*domain.RouteRule
	for rows.Next() {
		rr, err := scanRoute(rows)
		if err != nil {
			return nil, fmt.Errorf("scan route rule: %w", err)
		}
		out = append(out, rr)
	}
	return out, rows.Err()
}

func (r *routeRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.RouteRule, error) {
	return scanRoute(r.pool.QueryRow(ctx, routeSelect+` WHERE r.id = $1 AND r.deleted_at IS NULL`, id))
}

func mapRouteErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrRouteAliasConflict
	}
	return err
}

func writeAudit(ctx context.Context, tx pgx.Tx, ruleID, actor uuid.UUID, action string, snapshot any) error {
	b, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO route_rule_changes (rule_id, actor_id, action, snapshot) VALUES ($1, $2, $3, $4)`,
		ruleID, nullableUUID(actor), action, b)
	return err
}

func (r *routeRepo) Create(ctx context.Context, in *domain.RouteRule, actor uuid.UUID) (*domain.RouteRule, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO route_rules (name, kind, match_phone, match_text, target_jid, mask_personal, is_active, note, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		in.Name, in.Kind, in.MatchPhone, in.MatchText, in.TargetJID, in.MaskPersonal, in.IsActive, in.Note, nullableUUID(actor),
	).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("create route rule: %w", mapRouteErr(err))
	}
	out, err := scanRoute(tx.QueryRow(ctx, routeSelect+` WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	if err := writeAudit(ctx, tx, id, actor, "create", out); err != nil {
		return nil, fmt.Errorf("audit route rule: %w", err)
	}
	return out, tx.Commit(ctx)
}

func (r *routeRepo) Update(ctx context.Context, in *domain.RouteRule, actor uuid.UUID) (*domain.RouteRule, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	ct, err := tx.Exec(ctx, `
		UPDATE route_rules SET name = $2, kind = $3, match_phone = $4, match_text = $5, target_jid = $6,
		       mask_personal = $7, is_active = $8, note = $9, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`,
		in.ID, in.Name, in.Kind, in.MatchPhone, in.MatchText, in.TargetJID, in.MaskPersonal, in.IsActive, in.Note)
	if err != nil {
		return nil, fmt.Errorf("update route rule: %w", mapRouteErr(err))
	}
	if ct.RowsAffected() == 0 {
		return nil, ErrRouteNotFound
	}
	out, err := scanRoute(tx.QueryRow(ctx, routeSelect+` WHERE r.id = $1`, in.ID))
	if err != nil {
		return nil, err
	}
	if err := writeAudit(ctx, tx, in.ID, actor, "update", out); err != nil {
		return nil, fmt.Errorf("audit route rule: %w", err)
	}
	return out, tx.Commit(ctx)
}

func (r *routeRepo) SoftDelete(ctx context.Context, id, actor uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	out, err := scanRoute(tx.QueryRow(ctx, routeSelect+` WHERE r.id = $1 AND r.deleted_at IS NULL`, id))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE route_rules SET deleted_at = NOW(), is_active = FALSE, updated_at = NOW() WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete route rule: %w", err)
	}
	if err := writeAudit(ctx, tx, id, actor, "delete", out); err != nil {
		return fmt.Errorf("audit route rule: %w", err)
	}
	return tx.Commit(ctx)
}

func (r *routeRepo) InsertLog(ctx context.Context, l *domain.RouteLog) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO route_logs (rule_id, rule_name, action, original_jid, target_jid, wa_message_id, status, error, masked)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		nullableUUIDPtr(l.RuleID), l.RuleName, l.Action, l.OriginalJID, l.TargetJID, l.WAMessageID, l.Status, l.Error, l.Masked)
	if err != nil {
		return fmt.Errorf("insert route log: %w", err)
	}
	return nil
}

func (r *routeRepo) ListLogs(ctx context.Context, limit int) ([]*domain.RouteLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, rule_id, rule_name, action, original_jid, target_jid, wa_message_id, status, error, masked, created_at
		FROM route_logs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list route logs: %w", err)
	}
	defer rows.Close()
	var out []*domain.RouteLog
	for rows.Next() {
		var l domain.RouteLog
		if err := rows.Scan(&l.ID, &l.RuleID, &l.RuleName, &l.Action, &l.OriginalJID, &l.TargetJID,
			&l.WAMessageID, &l.Status, &l.Error, &l.Masked, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan route log: %w", err)
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}
