package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
)

// ChatUseCase menangani read-only operasi terhadap inbox shared (Task 2).
// Reply / send message akan ditambahkan di Task 3.
type ChatUseCase struct {
	contacts repository.ContactRepository
	messages repository.MessageRepository
}

// NewChatUseCase membuat instance baru.
func NewChatUseCase(c repository.ContactRepository, m repository.MessageRepository) *ChatUseCase {
	return &ChatUseCase{contacts: c, messages: m}
}

// ListContacts mengembalikan paginated contacts (urut last_seen).
func (u *ChatUseCase) ListContacts(ctx context.Context, limit, offset int) ([]*domain.Contact, int, error) {
	return u.contacts.List(ctx, limit, offset)
}

// GetContact mengembalikan detail satu contact.
func (u *ChatUseCase) GetContact(ctx context.Context, id uuid.UUID) (*domain.Contact, error) {
	return u.contacts.FindByID(ctx, id)
}

// ListMessages mengembalikan paginated messages dari satu contact (terbaru dulu).
func (u *ChatUseCase) ListMessages(ctx context.Context, contactID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	return u.messages.ListByContact(ctx, contactID, limit, offset)
}

// MarkAsRead menandai bahwa agen tertentu sudah membaca pesan ini.
func (u *ChatUseCase) MarkAsRead(ctx context.Context, messageID, agentID uuid.UUID) error {
	return u.messages.MarkRead(ctx, messageID, agentID)
}
