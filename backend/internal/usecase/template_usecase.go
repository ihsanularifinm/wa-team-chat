package usecase

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
)

// TemplateUseCase mengelola CRUD template pesan.
//
// Policy:
//   - Agent: hanya boleh CRUD template personal (owner_id = agent.id).
//   - Admin/superadmin: boleh CRUD semua, termasuk template team-wide
//     (owner_id = NULL).
type TemplateUseCase struct {
	repo repository.TemplateRepository
}

func NewTemplateUseCase(r repository.TemplateRepository) *TemplateUseCase {
	return &TemplateUseCase{repo: r}
}

// CreateInput payload create (body dari HTTP handler).
type CreateTemplateInput struct {
	Shortcut string
	Title    string
	Body     string
	TeamWide bool // hanya efektif untuk admin
}

// Create template baru. agentID & role dari JWT claims.
func (u *TemplateUseCase) Create(ctx context.Context, agentID uuid.UUID, role string, in CreateTemplateInput) (*domain.MessageTemplate, error) {
	in.Shortcut = normalizeShortcut(in.Shortcut)
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if in.Shortcut == "" || in.Title == "" || in.Body == "" {
		return nil, errors.New("shortcut, title, body wajib diisi")
	}
	var ownerID *uuid.UUID
	if in.TeamWide {
		if !domain.IsAdminOrAbove(role) {
			return nil, errors.New("hanya admin yang bisa buat template team-wide")
		}
		ownerID = nil
	} else {
		a := agentID
		ownerID = &a
	}
	return u.repo.Create(ctx, &domain.MessageTemplate{
		OwnerID:  ownerID,
		Shortcut: in.Shortcut,
		Title:    in.Title,
		Body:     in.Body,
	})
}

// Update existing template (id harus milik agent atau admin yg edit team-wide).
func (u *TemplateUseCase) Update(ctx context.Context, agentID uuid.UUID, role string, id uuid.UUID, in CreateTemplateInput) (*domain.MessageTemplate, error) {
	existing, err := u.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	// Authorization check.
	if existing.OwnerID == nil {
		if !domain.IsAdminOrAbove(role) {
			return nil, errors.New("hanya admin yang bisa edit template team-wide")
		}
	} else {
		if *existing.OwnerID != agentID && !domain.IsAdminOrAbove(role) {
			return nil, errors.New("template bukan milik kamu")
		}
	}
	in.Shortcut = normalizeShortcut(in.Shortcut)
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if in.Shortcut == "" || in.Title == "" || in.Body == "" {
		return nil, errors.New("shortcut, title, body wajib diisi")
	}
	return u.repo.Update(ctx, id, in.Shortcut, in.Title, in.Body)
}

func (u *TemplateUseCase) Delete(ctx context.Context, agentID uuid.UUID, role string, id uuid.UUID) error {
	existing, err := u.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.OwnerID == nil {
		if !domain.IsAdminOrAbove(role) {
			return errors.New("hanya admin yang bisa hapus template team-wide")
		}
	} else if *existing.OwnerID != agentID && !domain.IsAdminOrAbove(role) {
		return errors.New("template bukan milik kamu")
	}
	return u.repo.Delete(ctx, id)
}

// List template yang bisa dipakai oleh agent (personal + team-wide).
func (u *TemplateUseCase) ListForAgent(ctx context.Context, agentID uuid.UUID) ([]*domain.MessageTemplate, error) {
	return u.repo.ListForAgent(ctx, agentID)
}

// normalizeShortcut: lowercase + strip leading "/".
func normalizeShortcut(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "/")
	s = strings.ToLower(s)
	return s
}
