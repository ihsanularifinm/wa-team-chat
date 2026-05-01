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
	tags     repository.TagRepository
	wa       *whatsapp.Manager
	media    *whatsapp.MediaDownloader // untuk save file outgoing ke disk lokal
	notifier whatsapp.Notifier
}

// NewChatUseCase membuat instance baru.
// wa, media & notifier boleh nil saat write tidak diperlukan (mis. unit test read-only).
// tags boleh nil; kalau nil, fungsi terkait tag akan return error.
func NewChatUseCase(
	c repository.ContactRepository,
	m repository.MessageRepository,
	tags repository.TagRepository,
	wa *whatsapp.Manager,
	media *whatsapp.MediaDownloader,
	notifier whatsapp.Notifier,
) *ChatUseCase {
	if notifier == nil {
		notifier = noopNotifier{}
	}
	return &ChatUseCase{contacts: c, messages: m, tags: tags, wa: wa, media: media, notifier: notifier}
}

// noopNotifier dipakai default kalau caller tidak pass notifier.
type noopNotifier struct{}

func (noopNotifier) Notify(string, interface{}) {}

// ListContacts mengembalikan paginated contacts (urut last_seen).
// Lihat repository.ContactListOpts untuk semua filter yang didukung.
// `tagNames` di-resolve ke tag IDs dulu (case-insensitive). Tag yang tidak
// ada dilewatkan; kalau semua nama tidak match, return empty (zero results).
func (u *ChatUseCase) ListContacts(
	ctx context.Context,
	agentID uuid.UUID,
	filter repository.ContactFilter,
	query string,
	tagNames []string,
	limit, offset int,
) ([]*domain.Contact, int, error) {
	opts := repository.ContactListOpts{
		AgentID: agentID,
		Filter:  filter,
		Query:   query,
		Limit:   limit,
		Offset:  offset,
	}
	if len(tagNames) > 0 && u.tags != nil {
		ids, err := u.tags.ResolveByNames(ctx, tagNames)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			// Tag filter dipasang tapi tidak ada nama yang match — hasil pasti kosong.
			return []*domain.Contact{}, 0, nil
		}
		opts.TagIDs = ids
	}
	return u.contacts.List(ctx, opts)
}

// GetContact mengembalikan detail satu contact (dengan unread_count_for_me
// dihitung untuk agentID yang dipass; Tags di-hydrate kalau tags repo tersedia).
func (u *ChatUseCase) GetContact(ctx context.Context, id, agentID uuid.UUID) (*domain.Contact, error) {
	c, err := u.contacts.FindByID(ctx, id, agentID)
	if err != nil {
		return nil, err
	}
	if u.tags != nil {
		if tags, terr := u.tags.ListForContact(ctx, c.ID); terr == nil {
			c.Tags = tags
		}
	}
	return c, nil
}

// AttachTag pasang tag ke kontak.
func (u *ChatUseCase) AttachTag(ctx context.Context, contactID, tagID uuid.UUID) error {
	if u.tags == nil {
		return errors.New("tag repository belum di-inject")
	}
	if err := u.tags.AttachToContact(ctx, contactID, tagID); err != nil {
		return err
	}
	u.notifier.Notify("contact_tag_changed", map[string]any{
		"contact_id": contactID,
		"tag_id":     tagID,
		"action":     "attach",
	})
	return nil
}

// DetachTag lepas tag dari kontak.
func (u *ChatUseCase) DetachTag(ctx context.Context, contactID, tagID uuid.UUID) error {
	if u.tags == nil {
		return errors.New("tag repository belum di-inject")
	}
	if err := u.tags.DetachFromContact(ctx, contactID, tagID); err != nil {
		return err
	}
	u.notifier.Notify("contact_tag_changed", map[string]any{
		"contact_id": contactID,
		"tag_id":     tagID,
		"action":     "detach",
	})
	return nil
}

// AssignContact set assigned_agent_id pada kontak.
//
// Authorization rules:
//   - Admin boleh assign ke siapa saja (atau unassign).
//   - Agent hanya boleh: claim untuk dirinya sendiri (targetAgentID == requesterID),
//     atau release kalau saat ini dia yang pegang.
//   - targetAgentID = nil  -> unassign.
//
// Setelah update, broadcast "contact_assigned" ke semua subscriber.
func (u *ChatUseCase) AssignContact(
	ctx context.Context,
	contactID, requesterID uuid.UUID,
	requesterRole string,
	targetAgentID *uuid.UUID,
) (*domain.Contact, error) {
	current, err := u.contacts.FindByID(ctx, contactID, requesterID)
	if err != nil {
		return nil, err
	}

	isAdmin := requesterRole == "admin"
	if !isAdmin {
		switch {
		case targetAgentID == nil:
			// Release: hanya boleh kalau current pegang adalah requester.
			if current.AssignedAgentID == nil || *current.AssignedAgentID != requesterID {
				return nil, errors.New("hanya admin atau pemegang saat ini yang boleh release")
			}
		case *targetAgentID == requesterID:
			// Claim self: ok kalau belum di-claim, atau yang pegang adalah requester (no-op).
			if current.AssignedAgentID != nil && *current.AssignedAgentID != requesterID {
				return nil, errors.New("kontak sedang dipegang agent lain; minta admin untuk reassign")
			}
		default:
			return nil, errors.New("agent tidak boleh assign ke agent lain")
		}
	}

	updated, err := u.contacts.UpdateAssignment(ctx, contactID, targetAgentID)
	if err != nil {
		return nil, err
	}

	u.notifier.Notify("contact_assigned", map[string]any{
		"contact_id":        updated.ID,
		"assigned_agent_id": updated.AssignedAgentID,
		"assigned_at":       updated.AssignedAt,
		"by":                requesterID,
	})
	return updated, nil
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
	contact, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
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
// agentName & agentUsername diisi caller (handler) dari JWT claims untuk
// di-denormalize ke msg.SenderName & SenderUsername — ini supaya frontend
// agent lain langsung tahu siapa yang reply tanpa extra lookup.
//
// Flow:
//  1. Lookup contact (cek ada + ambil JID)
//  2. Kirim via whatsmeow (Manager.SendText)
//  3. Simpan pesan ke DB sebagai is_from_me=true, sender_id=agentID
//  4. Broadcast "message_out" via notifier dengan sender_name terisi
func (u *ChatUseCase) SendText(ctx context.Context, agentID uuid.UUID, agentName, agentUsername string, contactID uuid.UUID, text string, quotedID *uuid.UUID) (*domain.Message, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("text wajib diisi")
	}
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}

	contact, err := u.contacts.FindByID(ctx, contactID, agentID)
	if err != nil {
		return nil, err
	}

	quoteRef, err := u.resolveQuote(ctx, contact, quotedID)
	if err != nil {
		return nil, err
	}

	waID, ts, err := u.wa.SendText(ctx, contact.JID, text, quoteRef)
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
		QuotedID:    quotedID,
		ReadBy:      []string{agentID.String()}, // agen pengirim otomatis sudah "baca"
		Timestamp:   ts,
	}

	if _, err := u.messages.Insert(ctx, msg); err != nil {
		return nil, err
	}

	// Hydrate denormalized fields supaya event WS langsung lengkap.
	msg.SenderName = ptrIfNotEmpty(agentName)
	msg.SenderUsername = ptrIfNotEmpty(agentUsername)

	u.notifier.Notify("message_out", map[string]any{
		"message": msg,
		"contact": contact,
	})

	return msg, nil
}

// resolveQuote membangun *whatsapp.QuoteRef dari quotedID. Mengembalikan nil
// jika quotedID nil atau pesannya tidak punya wa_message_id (mis. outgoing yang
// belum di-ack — tidak bisa di-quote).
func (u *ChatUseCase) resolveQuote(ctx context.Context, contact *domain.Contact, quotedID *uuid.UUID) (*whatsapp.QuoteRef, error) {
	if quotedID == nil {
		return nil, nil
	}
	quoted, err := u.messages.FindByID(ctx, *quotedID)
	if err != nil {
		return nil, fmt.Errorf("resolve quoted message: %w", err)
	}
	if quoted.WAMessageID == nil || *quoted.WAMessageID == "" {
		return nil, errors.New("pesan yang di-quote belum punya wa_message_id")
	}

	// Participant: untuk DM, kita pakai contact.JID (kalau quoted incoming) atau JID kita sendiri (kalau quoted outgoing).
	// Untuk group, pakai participant_jid kalau ada (incoming dari member), atau JID kita (outgoing).
	var participant string
	if quoted.IsFromMe {
		// kita yang kirim asli — participant = our own JID
		if u.wa != nil {
			if st := u.wa.Status(); st.JID != "" {
				participant = st.JID
			}
		}
	} else if contact.IsGroup && quoted.ParticipantJID != nil {
		participant = *quoted.ParticipantJID
	} else {
		participant = contact.JID
	}

	content := ""
	if quoted.Content != nil {
		content = *quoted.Content
	}

	return &whatsapp.QuoteRef{
		WAMessageID: *quoted.WAMessageID,
		Participant: participant,
		RemoteJID:   contact.JID,
		Content:     content,
		MessageType: quoted.MessageType,
	}, nil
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
	agentID uuid.UUID,
	agentName, agentUsername string,
	contactID uuid.UUID,
	data []byte,
	mime, filename, caption string,
	quotedID *uuid.UUID,
) (*domain.Message, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	if len(data) == 0 {
		return nil, errors.New("file kosong")
	}

	contact, err := u.contacts.FindByID(ctx, contactID, agentID)
	if err != nil {
		return nil, err
	}

	kind := whatsapp.DetectMediaKind(mime)
	if kind == "" {
		return nil, fmt.Errorf("tipe media tidak dikenali: %q", mime)
	}

	quoteRef, err := u.resolveQuote(ctx, contact, quotedID)
	if err != nil {
		return nil, err
	}

	waID, ts, err := u.wa.SendMedia(ctx, contact.JID, kind, data, mime, filename, caption, quoteRef)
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
		QuotedID:    quotedID,
		ReadBy:      []string{agentID.String()},
		Timestamp:   ts,
	}

	if _, err := u.messages.Insert(ctx, msg); err != nil {
		return nil, err
	}

	msg.SenderName = ptrIfNotEmpty(agentName)
	msg.SenderUsername = ptrIfNotEmpty(agentUsername)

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
