package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zs/wa-team-chat/backend/internal/domain"
)

// AuditListOpts menyaring daftar audit log.
type AuditListOpts struct {
	Action     string // awalan, mis. "chat." atau "auth.login"
	ActorID    uuid.UUID
	EntityType string
	EntityID   string
	Since      time.Time
	Until      time.Time
	Limit      int
	Offset     int
}

// AuditRepository menyimpan dan membaca audit log.
type AuditRepository interface {
	Insert(ctx context.Context, l *domain.AuditLog) error
	List(ctx context.Context, opts AuditListOpts) ([]*domain.AuditLog, int, error)
}

type auditRepo struct{ pool *pgxpool.Pool }

func NewAuditRepository(pool *pgxpool.Pool) AuditRepository { return &auditRepo{pool: pool} }

func (r *auditRepo) Insert(ctx context.Context, l *domain.AuditLog) error {
	data := l.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_id, actor_name, actor_role, action, entity_type, entity_id, data, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		nullableUUIDPtr(l.ActorID), l.ActorName, l.ActorRole, l.Action, l.EntityType, l.EntityID, data, l.IP)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func (r *auditRepo) List(ctx context.Context, o AuditListOpts) ([]*domain.AuditLog, int, error) {
	if o.Limit <= 0 || o.Limit > 200 {
		o.Limit = 50
	}
	if o.Offset < 0 {
		o.Offset = 0
	}
	var (
		where []string
		args  []any
	)
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if o.Action != "" {
		add("action LIKE $%d", o.Action+"%")
	}
	if o.ActorID != uuid.Nil {
		add("actor_id = $%d", o.ActorID)
	}
	if o.EntityType != "" {
		add("entity_type = $%d", o.EntityType)
	}
	if o.EntityID != "" {
		add("entity_id = $%d", o.EntityID)
	}
	if !o.Since.IsZero() {
		add("created_at >= $%d", o.Since)
	}
	if !o.Until.IsZero() {
		add("created_at < $%d", o.Until)
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs`+w, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", err)
	}
	args = append(args, o.Limit, o.Offset)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, actor_id, actor_name, actor_role, action, entity_type, entity_id, data, ip, created_at
		FROM audit_logs%s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, w, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()
	out := []*domain.AuditLog{}
	for rows.Next() {
		var l domain.AuditLog
		if err := rows.Scan(&l.ID, &l.ActorID, &l.ActorName, &l.ActorRole, &l.Action, &l.EntityType,
			&l.EntityID, &l.Data, &l.IP, &l.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan audit log: %w", err)
		}
		out = append(out, &l)
	}
	return out, total, rows.Err()
}
