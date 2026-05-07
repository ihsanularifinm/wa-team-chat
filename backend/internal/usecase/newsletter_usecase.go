package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// NewsletterUseCase mengelola subscription channel/newsletter:
//   - List: ambil channel yang di-follow (dari DB lokal).
//   - PreviewByInvite: fetch metadata via invite code (tanpa follow).
//   - Follow: subscribe channel by JID.
//   - Unfollow: unsubscribe channel by JID.
//
// Persist & live update di-handle di whatsapp.MessageHandler.OnNewsletter*.
type NewsletterUseCase struct {
	contacts repository.ContactRepository
	wa       *whatsapp.Manager
	notifier whatsapp.Notifier
}

// NewNewsletterUseCase membuat instance baru.
func NewNewsletterUseCase(
	c repository.ContactRepository,
	wa *whatsapp.Manager,
	notifier whatsapp.Notifier,
) *NewsletterUseCase {
	if notifier == nil {
		notifier = noopNotifier{}
	}
	return &NewsletterUseCase{contacts: c, wa: wa, notifier: notifier}
}

// List mengembalikan channel yang di-follow user (filter is_newsletter=true).
func (u *NewsletterUseCase) List(ctx context.Context, agentID uuid.UUID) ([]*domain.Contact, error) {
	out, _, err := u.contacts.List(ctx, repository.ContactListOpts{
		AgentID:     agentID,
		Newsletters: "only",
		Limit:       200,
		Offset:      0,
	})
	return out, err
}

// PreviewByInvite fetch metadata channel via invite code, tanpa follow.
// Hasilnya tidak disimpan ke DB.
func (u *NewsletterUseCase) PreviewByInvite(ctx context.Context, code string) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	meta, err := u.wa.GetNewsletterInfoWithInvite(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("get newsletter by invite: %w", err)
	}
	if meta == nil {
		return nil, errors.New("channel tidak ditemukan")
	}
	name := meta.ThreadMeta.Name.Text
	subs := meta.ThreadMeta.SubscriberCount
	invite := meta.ThreadMeta.InviteCode
	c := &domain.Contact{
		JID:                   meta.ID.String(),
		IsNewsletter:          true,
		NewsletterSubscribers: &subs,
	}
	if name != "" {
		c.Name = &name
	}
	if invite != "" {
		c.NewsletterInvite = &invite
	}
	return c, nil
}

// Follow subscribe ke channel. Setelah follow, OnNewsletterJoin akan upsert
// contact + subscribe live updates secara otomatis.
func (u *NewsletterUseCase) Follow(ctx context.Context, jid string) error {
	if u.wa == nil {
		return errors.New("whatsapp manager belum di-inject")
	}
	return u.wa.FollowNewsletter(ctx, jid)
}

// FollowByInvite kombinasi: fetch metadata via invite → follow by JID.
// Mengembalikan contact yang baru di-upsert.
func (u *NewsletterUseCase) FollowByInvite(ctx context.Context, code string) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	meta, err := u.wa.GetNewsletterInfoWithInvite(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("get newsletter by invite: %w", err)
	}
	if meta == nil {
		return nil, errors.New("channel tidak ditemukan")
	}
	if err := u.wa.FollowNewsletter(ctx, meta.ID.String()); err != nil {
		return nil, fmt.Errorf("follow newsletter: %w", err)
	}
	// OnNewsletterJoin akan upsert async; untuk balasan immediate kita
	// upsert sendiri di sini juga (idempoten).
	name := meta.ThreadMeta.Name.Text
	subs := meta.ThreadMeta.SubscriberCount
	invite := meta.ThreadMeta.InviteCode
	in := &domain.Contact{
		JID:                   meta.ID.String(),
		IsNewsletter:          true,
		NewsletterSubscribers: &subs,
	}
	if name != "" {
		in.Name = &name
	}
	if invite != "" {
		in.NewsletterInvite = &invite
	}
	return u.contacts.Upsert(ctx, in)
}

// Unfollow unsubscribe channel. Server akan emit NewsletterLeave; kita
// archive contact lokal di OnNewsletterLeave.
func (u *NewsletterUseCase) Unfollow(ctx context.Context, jid string) error {
	if u.wa == nil {
		return errors.New("whatsapp manager belum di-inject")
	}
	return u.wa.UnfollowNewsletter(ctx, jid)
}
