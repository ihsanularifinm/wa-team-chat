package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// StatusUseCase menangani operasi terhadap WhatsApp Status (stories 24h):
// - read: list statuses aktif (incoming + my own).
// - write: post status teks.
type StatusUseCase struct {
	statuses repository.StatusRepository
	wa       *whatsapp.Manager
	notifier whatsapp.Notifier
}

func NewStatusUseCase(s repository.StatusRepository, wa *whatsapp.Manager, n whatsapp.Notifier) *StatusUseCase {
	if n == nil {
		n = noopNotifier{}
	}
	return &StatusUseCase{statuses: s, wa: wa, notifier: n}
}

// List mengembalikan semua status aktif, urut terbaru.
func (u *StatusUseCase) List(ctx context.Context, limit int) ([]*domain.Status, error) {
	return u.statuses.ListActive(ctx, limit)
}

// ListMine mengembalikan status kita sendiri (dari account WhatsApp yang login).
func (u *StatusUseCase) ListMine(ctx context.Context, limit int) ([]*domain.Status, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	ownJID := u.wa.OwnJID()
	if ownJID == "" {
		return []*domain.Status{}, nil
	}
	return u.statuses.ListBySender(ctx, ownJID, limit)
}

// PostText memposting status teks baru.
// backgroundARGB opsional: 0 = status teks biasa, != 0 = status background warna.
func (u *StatusUseCase) PostText(ctx context.Context, text string, backgroundARGB uint32) (*domain.Status, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("text status tidak boleh kosong")
	}
	waID, ts, err := u.wa.SendStatusText(ctx, text, backgroundARGB)
	if err != nil {
		return nil, fmt.Errorf("send status: %w", err)
	}
	ownJID := u.wa.OwnJID()
	st := &domain.Status{
		WAMessageID: &waID,
		SenderJID:   ownJID,
		IsFromMe:    true,
		MessageType: "text",
		Content:     &text,
		PostedAt:    ts,
		ExpiresAt:   ts.Add(24 * time.Hour),
	}
	if backgroundARGB != 0 {
		bg := fmt.Sprintf("#%08x", backgroundARGB)
		st.BackgroundColor = &bg
	}
	saved, err := u.statuses.Insert(ctx, st)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		saved = st
	}
	u.notifier.Notify("status_posted", map[string]any{"status": saved})
	return saved, nil
}
