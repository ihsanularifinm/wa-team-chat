package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// ErrNotGroup dikembalikan saat operasi group dipanggil pada kontak DM.
var ErrNotGroup = errors.New("contact bukan group")

// GroupUseCase berfokus pada operasi terhadap WhatsApp group: create, edit
// metadata, manage participants, invite link, dan join via link.
//
// Pattern resolve: caller pass UUID contact dari FE. Kita lookup ke DB untuk
// dapat JID, lalu delegasi ke whatsapp.Manager. Setelah berhasil, broadcast
// WS supaya UI agent lain ikut update.
type GroupUseCase struct {
	contacts repository.ContactRepository
	wa       *whatsapp.Manager
	notifier whatsapp.Notifier
}

// NewGroupUseCase membuat instance baru. notifier boleh nil (akan di-fallback
// ke noop). wa wajib (kalau nil, semua method return error pada call time).
func NewGroupUseCase(c repository.ContactRepository, wa *whatsapp.Manager, n whatsapp.Notifier) *GroupUseCase {
	if n == nil {
		n = noopNotifier{}
	}
	return &GroupUseCase{contacts: c, wa: wa, notifier: n}
}

// resolveGroup mengambil contact dari DB by ID dan validasi bahwa kontak
// adalah group. Mengembalikan contact + JID string siap pakai untuk Manager.
func (u *GroupUseCase) resolveGroup(ctx context.Context, contactID uuid.UUID) (*domain.Contact, error) {
	c, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if !c.IsGroup {
		return nil, ErrNotGroup
	}
	return c, nil
}

// phoneToJID mengubah nomor telepon (E.164 tanpa "+", mis. "62812...") ke
// JID full ("62812...@s.whatsapp.net").
func phoneToJID(phone string) string {
	phone = strings.TrimSpace(phone)
	phone = strings.TrimPrefix(phone, "+")
	if phone == "" {
		return ""
	}
	if strings.Contains(phone, "@") {
		return phone // sudah JID
	}
	return phone + "@s.whatsapp.net"
}

// CreateGroup membuat group baru dengan participants awal (selain kita).
// participantPhones berisi nomor E.164 (boleh dengan/tanpa +). Setelah berhasil
// di server, kita upsert sebagai contact lokal dan return contact tersebut.
func (u *GroupUseCase) CreateGroup(ctx context.Context, name string, participantPhones []string) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager unavailable")
	}
	jids := make([]string, 0, len(participantPhones))
	for _, p := range participantPhones {
		jid := phoneToJID(p)
		if jid == "" {
			continue
		}
		jids = append(jids, jid)
	}

	gi, err := u.wa.CreateGroup(ctx, name, jids)
	if err != nil {
		return nil, fmt.Errorf("create group: %w", err)
	}
	// Upsert ke DB. OnJoinedGroup juga akan dipanggil oleh dispatcher event,
	// tapi kita upsert eksplisit di sini untuk konsistensi response sinkron.
	contact, err := u.contacts.Upsert(ctx, &domain.Contact{
		JID:     gi.JID.String(),
		IsGroup: true,
		Name:    strPtrOr(gi.GroupName.Name),
	})
	if err != nil {
		return nil, fmt.Errorf("upsert group contact: %w", err)
	}
	u.notifier.Notify("group_created", map[string]any{"contact": contact})
	return contact, nil
}

// LeaveGroup keluar dari group. Setelah server confirm, kita TIDAK hapus row
// contact (history pesan tetap bisa dilihat); hanya broadcast event.
func (u *GroupUseCase) LeaveGroup(ctx context.Context, contactID uuid.UUID) error {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return err
	}
	if u.wa == nil {
		return errors.New("whatsapp manager unavailable")
	}
	if err := u.wa.LeaveGroup(ctx, c.JID); err != nil {
		return fmt.Errorf("leave group: %w", err)
	}
	u.notifier.Notify("group_left", map[string]any{"contact_id": c.ID, "jid": c.JID})
	return nil
}

// EditName ganti nama group.
func (u *GroupUseCase) EditName(ctx context.Context, contactID uuid.UUID, name string) error {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("nama group tidak boleh kosong")
	}
	if u.wa == nil {
		return errors.New("whatsapp manager unavailable")
	}
	if err := u.wa.SetGroupName(ctx, c.JID, name); err != nil {
		return fmt.Errorf("set group name: %w", err)
	}
	// Update lokal supaya UI langsung lihat perubahan tanpa tunggu event echo.
	if _, err := u.contacts.Upsert(ctx, &domain.Contact{
		JID:     c.JID,
		IsGroup: true,
		Name:    &name,
	}); err != nil {
		return fmt.Errorf("upsert local: %w", err)
	}
	u.notifier.Notify("group_info_changed", map[string]any{
		"jid":  c.JID,
		"name": name,
	})
	return nil
}

// EditTopic ganti deskripsi (topic) group. Empty string = clear topic.
func (u *GroupUseCase) EditTopic(ctx context.Context, contactID uuid.UUID, topic string) error {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return err
	}
	if u.wa == nil {
		return errors.New("whatsapp manager unavailable")
	}
	if err := u.wa.SetGroupTopic(ctx, c.JID, topic); err != nil {
		return fmt.Errorf("set group topic: %w", err)
	}
	u.notifier.Notify("group_info_changed", map[string]any{"jid": c.JID, "topic": topic})
	return nil
}

// SetPhoto upload avatar baru. data nil = remove avatar.
func (u *GroupUseCase) SetPhoto(ctx context.Context, contactID uuid.UUID, data []byte) error {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return err
	}
	if u.wa == nil {
		return errors.New("whatsapp manager unavailable")
	}
	if _, err := u.wa.SetGroupPhoto(ctx, c.JID, data); err != nil {
		return fmt.Errorf("set group photo: %w", err)
	}
	// Avatar URL akan ke-update lewat OnPicture event handler.
	return nil
}

// UpdateParticipants menambah / kick / promote / demote member.
func (u *GroupUseCase) UpdateParticipants(
	ctx context.Context,
	contactID uuid.UUID,
	phones []string,
	action whatsapp.ParticipantAction,
) error {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return err
	}
	if u.wa == nil {
		return errors.New("whatsapp manager unavailable")
	}
	jids := make([]string, 0, len(phones))
	for _, p := range phones {
		jid := phoneToJID(p)
		if jid == "" {
			continue
		}
		jids = append(jids, jid)
	}
	if len(jids) == 0 {
		return errors.New("tidak ada participant valid")
	}
	if _, err := u.wa.UpdateGroupParticipants(ctx, c.JID, jids, action); err != nil {
		return fmt.Errorf("update participants: %w", err)
	}
	u.notifier.Notify("group_info_changed", map[string]any{
		"jid":    c.JID,
		"action": string(action),
	})
	return nil
}

// GetInviteLink mengembalikan link invite group. reset=true untuk revoke
// link lama dan generate baru.
func (u *GroupUseCase) GetInviteLink(ctx context.Context, contactID uuid.UUID, reset bool) (string, error) {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return "", err
	}
	if u.wa == nil {
		return "", errors.New("whatsapp manager unavailable")
	}
	link, err := u.wa.GetGroupInviteLink(ctx, c.JID, reset)
	if err != nil {
		return "", fmt.Errorf("get invite link: %w", err)
	}
	return link, nil
}

// JoinViaLink masuk group dari kode invite. Return contact baru yang sudah
// di-upsert ke DB.
func (u *GroupUseCase) JoinViaLink(ctx context.Context, code string) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager unavailable")
	}
	groupJID, err := u.wa.JoinGroupWithLink(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("join via link: %w", err)
	}
	// Refetch group info untuk dapat nama.
	gi, err := u.wa.GetGroupInfo(ctx, groupJID)
	if err != nil {
		// Tidak fatal — kontak tetap di-upsert tanpa nama, akan ke-update via event.
		gi = nil
	}
	contactRow := &domain.Contact{
		JID:     groupJID,
		IsGroup: true,
	}
	if gi != nil && gi.GroupName.Name != "" {
		n := gi.GroupName.Name
		contactRow.Name = &n
	}
	contact, err := u.contacts.Upsert(ctx, contactRow)
	if err != nil {
		return nil, fmt.Errorf("upsert joined group: %w", err)
	}
	u.notifier.Notify("group_joined", map[string]any{"contact": contact})
	return contact, nil
}

// FetchInfo refresh metadata group langsung dari WhatsApp (participants,
// admin status, dll). Return *types.GroupInfo apa adanya untuk FE render.
func (u *GroupUseCase) FetchInfo(ctx context.Context, contactID uuid.UUID) (any, error) {
	c, err := u.resolveGroup(ctx, contactID)
	if err != nil {
		return nil, err
	}
	if u.wa == nil {
		return nil, errors.New("whatsapp manager unavailable")
	}
	return u.wa.GetGroupInfo(ctx, c.JID)
}

// strPtrOr return pointer ke s kalau non-empty, else nil.
func strPtrOr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
