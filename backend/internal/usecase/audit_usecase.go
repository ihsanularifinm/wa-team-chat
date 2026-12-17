package usecase

import (
	"context"
	"encoding/json"
	"log"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
)

// Actor adalah pengguna yang melakukan aksi (dari klaim JWT).
type Actor struct {
	ID   uuid.UUID
	Name string
	Role string
	IP   string
}

// Auditor menulis audit log. Kegagalan menulis tidak menggagalkan aksi
// utama, hanya dicatat di log server.
type Auditor struct {
	repo repository.AuditRepository
}

func NewAuditor(repo repository.AuditRepository) *Auditor { return &Auditor{repo: repo} }

// Record mencatat satu aksi. entityType/entityID boleh kosong; data boleh nil.
func (a *Auditor) Record(ctx context.Context, actor Actor, action, entityType, entityID string, data any) {
	if a == nil || a.repo == nil {
		return
	}
	l := &domain.AuditLog{Action: action}
	if actor.ID != uuid.Nil {
		id := actor.ID
		l.ActorID = &id
	}
	l.ActorName = strOrNil(actor.Name)
	l.ActorRole = strOrNil(actor.Role)
	l.IP = strOrNil(actor.IP)
	l.EntityType = strOrNil(entityType)
	l.EntityID = strOrNil(entityID)
	if data != nil {
		if b, err := json.Marshal(data); err == nil {
			l.Data = b
		}
	}
	if err := a.repo.Insert(ctx, l); err != nil {
		log.Printf("[audit] %s gagal dicatat: %v", action, err)
	}
}

// List membaca audit log.
func (a *Auditor) List(ctx context.Context, opts repository.AuditListOpts) ([]*domain.AuditLog, int, error) {
	return a.repo.List(ctx, opts)
}

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
