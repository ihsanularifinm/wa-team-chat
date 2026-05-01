package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// TagUseCase wraps tag CRUD + cache invalidation lewat notifier.
type TagUseCase struct {
	tags     repository.TagRepository
	notifier whatsapp.Notifier
}

// NewTagUseCase membuat instance.
func NewTagUseCase(tags repository.TagRepository, notifier whatsapp.Notifier) *TagUseCase {
	if notifier == nil {
		notifier = noopNotifier{}
	}
	return &TagUseCase{tags: tags, notifier: notifier}
}

// Create tag baru. Nama duplicate -> ErrTagDuplicate dari repository.
func (u *TagUseCase) Create(ctx context.Context, name, color string) (*domain.Tag, error) {
	t, err := u.tags.Create(ctx, name, color)
	if err != nil {
		return nil, err
	}
	u.notifier.Notify("tag_changed", map[string]any{
		"action": "create",
		"tag":    t,
	})
	return t, nil
}

// List semua tag.
func (u *TagUseCase) List(ctx context.Context) ([]*domain.Tag, error) {
	return u.tags.List(ctx)
}

// Delete menghapus tag (cascade ke contact_tags).
func (u *TagUseCase) Delete(ctx context.Context, id uuid.UUID) error {
	if err := u.tags.Delete(ctx, id); err != nil {
		return err
	}
	u.notifier.Notify("tag_changed", map[string]any{
		"action": "delete",
		"tag_id": id,
	})
	return nil
}
