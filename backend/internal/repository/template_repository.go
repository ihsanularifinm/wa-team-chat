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

var ErrTemplateNotFound = errors.New("template not found")

// TemplateRepository mengelola CRUD template pesan.
type TemplateRepository interface {
	Create(ctx context.Context, t *domain.MessageTemplate) (*domain.MessageTemplate, error)
	Update(ctx context.Context, id uuid.UUID, shortcut, title, body string) (*domain.MessageTemplate, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// ListForAgent: template personal agent (owner_id=agentID) + template team-wide (owner_id NULL).
	// Urut: team-wide dulu, lalu personal. Sortir secondary by shortcut asc.
	ListForAgent(ctx context.Context, agentID uuid.UUID) ([]*domain.MessageTemplate, error)
	// ListAll (admin): tampilkan semua.
	ListAll(ctx context.Context) ([]*domain.MessageTemplate, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.MessageTemplate, error)
}

type templateRepo struct {
	pool *pgxpool.Pool
}

func NewTemplateRepository(pool *pgxpool.Pool) TemplateRepository {
	return &templateRepo{pool: pool}
}

const templateCols = `id, owner_id, shortcut, title, body, created_at, updated_at`

func (r *templateRepo) Create(ctx context.Context, t *domain.MessageTemplate) (*domain.MessageTemplate, error) {
	const q = `
		INSERT INTO message_templates (id, owner_id, shortcut, title, body)
		VALUES (COALESCE($1, gen_random_uuid()), $2, $3, $4, $5)
		RETURNING ` + templateCols
	var out domain.MessageTemplate
	err := r.pool.QueryRow(ctx, q, nullableUUID(t.ID), nullableUUIDPtr(t.OwnerID), t.Shortcut, t.Title, t.Body).Scan(
		&out.ID, &out.OwnerID, &out.Shortcut, &out.Title, &out.Body, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create template: %w", err)
	}
	return &out, nil
}

func (r *templateRepo) Update(ctx context.Context, id uuid.UUID, shortcut, title, body string) (*domain.MessageTemplate, error) {
	const q = `
		UPDATE message_templates
		SET shortcut = $2, title = $3, body = $4, updated_at = NOW()
		WHERE id = $1
		RETURNING ` + templateCols
	var out domain.MessageTemplate
	err := r.pool.QueryRow(ctx, q, id, shortcut, title, body).Scan(
		&out.ID, &out.OwnerID, &out.Shortcut, &out.Title, &out.Body, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrTemplateNotFound
		}
		return nil, fmt.Errorf("update template: %w", err)
	}
	return &out, nil
}

func (r *templateRepo) Delete(ctx context.Context, id uuid.UUID) error {
	ct, err := r.pool.Exec(ctx, `DELETE FROM message_templates WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete template: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrTemplateNotFound
	}
	return nil
}

func (r *templateRepo) ListForAgent(ctx context.Context, agentID uuid.UUID) ([]*domain.MessageTemplate, error) {
	q := `SELECT ` + templateCols + `
		FROM message_templates
		WHERE owner_id IS NULL OR owner_id = $1
		ORDER BY (owner_id IS NULL) DESC, shortcut ASC`
	rows, err := r.pool.Query(ctx, q, agentID)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()
	return scanTemplateRows(rows)
}

func (r *templateRepo) ListAll(ctx context.Context) ([]*domain.MessageTemplate, error) {
	q := `SELECT ` + templateCols + `
		FROM message_templates
		ORDER BY (owner_id IS NULL) DESC, shortcut ASC`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list all templates: %w", err)
	}
	defer rows.Close()
	return scanTemplateRows(rows)
}

func (r *templateRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.MessageTemplate, error) {
	q := `SELECT ` + templateCols + ` FROM message_templates WHERE id = $1`
	var out domain.MessageTemplate
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&out.ID, &out.OwnerID, &out.Shortcut, &out.Title, &out.Body, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrTemplateNotFound
		}
		return nil, err
	}
	return &out, nil
}

func scanTemplateRows(rows pgx.Rows) ([]*domain.MessageTemplate, error) {
	out := []*domain.MessageTemplate{}
	for rows.Next() {
		var t domain.MessageTemplate
		if err := rows.Scan(&t.ID, &t.OwnerID, &t.Shortcut, &t.Title, &t.Body, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}
