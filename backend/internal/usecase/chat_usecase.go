package usecase

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// ChatUseCase menangani operasi terhadap inbox shared:
// - read: list contacts + messages
// - write: send text reply (kirim via whatsmeow + simpan ke DB + broadcast WS)
type ChatUseCase struct {
	contacts repository.ContactRepository
	messages repository.MessageRepository
	wa       *whatsapp.Manager
	media    *whatsapp.MediaDownloader // untuk save file outgoing ke disk lokal
	notifier whatsapp.Notifier
}

// NewChatUseCase membuat instance baru.
// wa, media & notifier boleh nil saat write tidak diperlukan (mis. unit test read-only).
func NewChatUseCase(
	c repository.ContactRepository,
	m repository.MessageRepository,
	wa *whatsapp.Manager,
	media *whatsapp.MediaDownloader,
	notifier whatsapp.Notifier,
) *ChatUseCase {
	if notifier == nil {
		notifier = noopNotifier{}
	}
	return &ChatUseCase{contacts: c, messages: m, wa: wa, media: media, notifier: notifier}
}

// noopNotifier dipakai default kalau caller tidak pass notifier.
type noopNotifier struct{}

func (noopNotifier) Notify(string, interface{}) {}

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

// MarkContactAsRead menandai SEMUA pesan incoming dari contact yang belum dibaca
// agent ini sebagai sudah dibaca. Cocok dipanggil saat agent membuka thread.
// Setelah update, broadcast event "read_receipt" agar agent lain refresh badge.
func (u *ChatUseCase) MarkContactAsRead(ctx context.Context, contactID, agentID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := u.messages.MarkContactRead(ctx, contactID, agentID)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		u.notifier.Notify("read_receipt", map[string]any{
			"contact_id":  contactID,
			"agent_id":    agentID,
			"message_ids": ids,
		})
	}
	return ids, nil
}

// SendTyping mengirim chat presence (typing/paused) ke kontak. Sekaligus
// subscribe ke presence updates kontak (online/offline) sebagai side-effect.
func (u *ChatUseCase) SendTyping(ctx context.Context, contactID uuid.UUID, composing bool) error {
	if u.wa == nil {
		return errors.New("whatsapp manager belum di-inject")
	}
	contact, err := u.contacts.FindByID(ctx, contactID)
	if err != nil {
		return err
	}
	if err := u.wa.SendTyping(ctx, contact.JID, composing); err != nil {
		return err
	}
	// Best-effort subscribe untuk dapat presence updates dari kontak ini.
	_ = u.wa.SubscribePresence(ctx, contact.JID)
	return nil
}

// SendText mengirim pesan teks ke kontak tertentu atas nama agen yang sedang login.
//
// Flow:
//  1. Lookup contact (cek ada + ambil JID)
//  2. Kirim via whatsmeow (Manager.SendText)
//  3. Simpan pesan ke DB sebagai is_from_me=true, sender_id=agentID
//  4. Broadcast "message_out" via notifier
func (u *ChatUseCase) SendText(ctx context.Context, agentID, contactID uuid.UUID, text string) (*domain.Message, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("text wajib diisi")
	}
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}

	contact, err := u.contacts.FindByID(ctx, contactID)
	if err != nil {
		return nil, err
	}

	waID, ts, err := u.wa.SendText(ctx, contact.JID, text)
	if err != nil {
		return nil, err
	}

	msg := &domain.Message{
		ContactID:   contact.ID,
		WAMessageID: ptrString(waID),
		SenderID:    &agentID,
		IsFromMe:    true,
		MessageType: domain.MsgTypeText,
		Content:     &text,
		ReadBy:      []string{agentID.String()}, // agen pengirim otomatis sudah "baca"
		Timestamp:   ts,
	}

	if _, err := u.messages.Insert(ctx, msg); err != nil {
		return nil, err
	}

	u.notifier.Notify("message_out", map[string]any{
		"message": msg,
		"contact": contact,
	})

	return msg, nil
}

// SendMedia mengirim media (image/audio/video/document) ke kontak.
//
// Flow:
//  1. Lookup contact + tentukan kind dari MIME (kalau kosong)
//  2. Upload + send via whatsmeow (Manager.SendMedia)
//  3. Save file ke disk lokal (best-effort — kalau gagal, pesan tetap tersimpan tanpa media_url)
//  4. Insert ke DB sebagai is_from_me=true, sender_id=agentID
//  5. Broadcast "message_out"
func (u *ChatUseCase) SendMedia(
	ctx context.Context,
	agentID, contactID uuid.UUID,
	data []byte,
	mime, filename, caption string,
) (*domain.Message, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	if len(data) == 0 {
		return nil, errors.New("file kosong")
	}

	contact, err := u.contacts.FindByID(ctx, contactID)
	if err != nil {
		return nil, err
	}

	kind := whatsapp.DetectMediaKind(mime)
	if kind == "" {
		return nil, fmt.Errorf("tipe media tidak dikenali: %q", mime)
	}

	waID, ts, err := u.wa.SendMedia(ctx, contact.JID, kind, data, mime, filename, caption)
	if err != nil {
		return nil, err
	}

	// Save lokal best-effort.
	var mediaURL string
	if u.media != nil {
		if url, serr := u.media.SaveBytes(data, mime, kind, waID); serr != nil {
			log.Printf("[chat] save outgoing media local failed: %v", serr)
		} else {
			mediaURL = url
		}
	}

	msg := &domain.Message{
		ContactID:   contact.ID,
		WAMessageID: ptrString(waID),
		SenderID:    &agentID,
		IsFromMe:    true,
		MessageType: kind,
		Content:     ptrIfNotEmpty(caption),
		MediaURL:    ptrIfNotEmpty(mediaURL),
		MediaMime:   ptrIfNotEmpty(mime),
		ReadBy:      []string{agentID.String()},
		Timestamp:   ts,
	}

	if _, err := u.messages.Insert(ctx, msg); err != nil {
		return nil, err
	}

	u.notifier.Notify("message_out", map[string]any{
		"message": msg,
		"contact": contact,
	})
	return msg, nil
}

func ptrIfNotEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func ptrString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
