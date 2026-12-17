package usecase

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/types"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/rbac"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// ChatUseCase menangani operasi terhadap inbox shared:
// - read: list contacts + messages
// - write: send text reply (kirim via whatsmeow + simpan ke DB + broadcast WS)
type ChatUseCase struct {
	contacts  repository.ContactRepository
	messages  repository.MessageRepository
	tags      repository.TagRepository
	reactions repository.ReactionRepository // optional (nil = reaction API disabled)
	wa        *whatsapp.Manager
	media     *whatsapp.MediaDownloader // untuk save file outgoing ke disk lokal
	notifier  whatsapp.Notifier
}

// SetReactionRepo menyuntikkan reaction repository. Dipanggil saat wiring.
func (u *ChatUseCase) SetReactionRepo(r repository.ReactionRepository) {
	u.reactions = r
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
	role string,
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
	if !rbac.Can(role, rbac.ViewAllChats) {
		opts.VisibleTo = agentID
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

// BusinessProfile fetch profil business account WA (alamat, email, kategori,
// jam operasional). Return nil + nil error kalau kontak bukan business account
// atau belum punya profil.
//
// Tidak di-cache — caller idealnya fetch on-demand saat user buka info panel.
func (u *ChatUseCase) BusinessProfile(ctx context.Context, contactID uuid.UUID) (*types.BusinessProfile, error) {
	c, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	return u.wa.GetBusinessProfile(ctx, c.JID)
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

	if !rbac.CanAssign(requesterRole, uuidStr(current.AssignedAgentID), uuidStr(targetAgentID), requesterID.String()) {
		return nil, ErrForbidden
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
// Kalau reaction repo tersedia, hydrate reactions per message.
func (u *ChatUseCase) ListMessages(ctx context.Context, contactID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	list, err := u.messages.ListByContact(ctx, contactID, limit, offset)
	if err != nil {
		return nil, err
	}
	if u.reactions != nil && len(list) > 0 {
		ids := make([]uuid.UUID, 0, len(list))
		for _, m := range list {
			ids = append(ids, m.ID)
		}
		rx, rerr := u.reactions.ListByMessages(ctx, ids)
		if rerr != nil {
			// Non-fatal: log di caller (HTTP layer). Sisakan reaksi kosong.
			return list, nil
		}
		for _, m := range list {
			if rs, ok := rx[m.ID]; ok {
				m.Reactions = rs
			}
		}
	}
	return list, nil
}

// ListStarred mengembalikan semua starred messages (untuk dialog "Starred").
func (u *ChatUseCase) ListStarred(ctx context.Context, limit int) ([]*domain.Message, error) {
	return u.messages.ListStarred(ctx, limit)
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

// =====================================================================
// AppState actions: pin / mute / archive
//
// Setiap operasi: (1) panggil whatsmeow SendAppState supaya sync ke device
// lain, (2) update kolom lokal setelah berhasil, (3) broadcast WS. Kalau WA
// belum connected, return error supaya FE bisa tampilkan notifikasi.
// =====================================================================

// SetPin pin/unpin kontak dan sync ke semua device WA (HP + WA Web official).
func (u *ChatUseCase) SetPin(ctx context.Context, contactID uuid.UUID, pinned bool) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	c, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if err := u.wa.SendPin(ctx, c.JID, pinned); err != nil {
		return nil, fmt.Errorf("send pin: %w", err)
	}
	if err := u.contacts.UpdatePinned(ctx, c.JID, pinned); err != nil {
		return nil, err
	}
	c.IsPinned = pinned
	u.notifier.Notify("contact_state_changed", map[string]any{
		"id":        c.ID.String(),
		"jid":       c.JID,
		"is_pinned": pinned,
	})
	return c, nil
}

// SetMute mute contact sampai `until` (nil = unmute). Propagate via AppState.
func (u *ChatUseCase) SetMute(ctx context.Context, contactID uuid.UUID, until *time.Time) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	c, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if err := u.wa.SendMute(ctx, c.JID, until); err != nil {
		return nil, fmt.Errorf("send mute: %w", err)
	}
	if err := u.contacts.UpdateMuteUntil(ctx, c.JID, until); err != nil {
		return nil, err
	}
	c.MuteUntil = until
	u.notifier.Notify("contact_state_changed", map[string]any{
		"id":         c.ID.String(),
		"jid":        c.JID,
		"mute_until": until,
	})
	return c, nil
}

// SetReaction menambah / mengganti / menghapus reaksi emoji dari agent ke
// sebuah pesan, lalu kirim ke WA dan sync lokal.
// emoji kosong ("") = hapus reaksi.
func (u *ChatUseCase) SetReaction(ctx context.Context, messageID uuid.UUID, emoji string) (*domain.MessageReaction, error) {
	if u.reactions == nil {
		return nil, errors.New("reaction repository belum di-inject")
	}
	m, err := u.messages.FindByID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if m.WAMessageID == nil || *m.WAMessageID == "" {
		return nil, errors.New("pesan belum ter-sync ke WA (wa_message_id kosong)")
	}
	contact, err := u.contacts.FindByID(ctx, m.ContactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	// Tentukan sender JID (pengirim asli pesan target).
	senderJID := contact.JID
	if contact.IsGroup && m.ParticipantJID != nil && *m.ParticipantJID != "" {
		senderJID = *m.ParticipantJID
	}
	if m.IsFromMe {
		if own := u.wa.OwnJID(); own != "" {
			senderJID = own
		}
	}
	// Pelaku reaksi = akun kita (own JID).
	reactor := ""
	if u.wa != nil {
		reactor = u.wa.OwnJID()
	}
	if reactor == "" {
		return nil, errors.New("WhatsApp belum connected (own JID kosong)")
	}
	// Kirim ke WA.
	if err := u.wa.SendReaction(ctx, contact.JID, senderJID, *m.WAMessageID, emoji, m.IsFromMe); err != nil {
		return nil, fmt.Errorf("send reaction: %w", err)
	}
	// Upsert lokal.
	rec := &domain.MessageReaction{
		MessageID:  messageID,
		ReactorJID: reactor,
		IsFromMe:   true,
		Emoji:      emoji,
		ReactedAt:  time.Now(),
	}
	saved, _, err := u.reactions.Set(ctx, rec)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"message_id":  messageID.String(),
		"reactor_jid": reactor,
		"is_from_me":  true,
		"emoji":       emoji,
	}
	if saved != nil {
		payload["id"] = saved.ID.String()
		payload["reacted_at"] = saved.ReactedAt
	}
	u.notifier.Notify("reaction_updated", payload)
	return saved, nil
}

// SetStarred star/unstar sebuah pesan dan sync ke device lain via AppState.
// Pesan harus punya wa_message_id (kalau NULL, misal echo internal yang
// belum di-ack, kita skip AppState sync tapi tetap update DB).
func (u *ChatUseCase) SetStarred(ctx context.Context, messageID uuid.UUID, starred bool) (*domain.Message, error) {
	m, err := u.messages.FindByID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if err := u.messages.SetStarred(ctx, messageID, starred); err != nil {
		return nil, err
	}
	m.Starred = starred
	// Sync ke WA kalau possible.
	if u.wa != nil && m.WAMessageID != nil && *m.WAMessageID != "" {
		contact, cerr := u.contacts.FindByID(ctx, m.ContactID, uuid.Nil)
		if cerr == nil {
			senderJID := contact.JID
			if contact.IsGroup && m.ParticipantJID != nil && *m.ParticipantJID != "" {
				senderJID = *m.ParticipantJID
			}
			if m.IsFromMe {
				if own := u.wa.OwnJID(); own != "" {
					senderJID = own
				}
			}
			if err := u.wa.SendStar(ctx, contact.JID, senderJID, *m.WAMessageID, m.IsFromMe, starred); err != nil {
				log.Printf("[chat] send star AppState failed: %v", err)
			}
		}
	}
	u.notifier.Notify("message_starred", map[string]any{
		"message_id": m.ID.String(),
		"starred":    starred,
	})
	return m, nil
}

// SetArchive archive/unarchive contact. Mengambil pesan terakhir dari DB
// sebagai reference (jika ada) supaya AppState patch valid.
func (u *ChatUseCase) SetArchive(ctx context.Context, contactID uuid.UUID, archived bool) (*domain.Contact, error) {
	if u.wa == nil {
		return nil, errors.New("whatsapp manager belum di-inject")
	}
	c, err := u.contacts.FindByID(ctx, contactID, uuid.Nil)
	if err != nil {
		return nil, err
	}
	// Ambil 1 pesan terbaru untuk reference (boleh kosong).
	var (
		lastTs  time.Time
		lastID  string
		lastMe  bool
	)
	msgs, err := u.messages.ListByContact(ctx, c.ID, 1, 0)
	if err == nil && len(msgs) > 0 {
		m := msgs[0]
		lastTs = m.Timestamp
		if m.WAMessageID != nil {
			lastID = *m.WAMessageID
		}
		lastMe = m.IsFromMe
	}
	if err := u.wa.SendArchive(ctx, c.JID, archived, lastTs, lastID, lastMe); err != nil {
		return nil, fmt.Errorf("send archive: %w", err)
	}
	if err := u.contacts.UpdateArchived(ctx, c.JID, archived); err != nil {
		return nil, err
	}
	c.IsArchived = archived
	u.notifier.Notify("contact_state_changed", map[string]any{
		"id":          c.ID.String(),
		"jid":         c.JID,
		"is_archived": archived,
	})
	return c, nil
}

func uuidStr(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

// ErrChatHidden: chat tidak boleh dilihat peran ini (dijawab 404 supaya
// keberadaannya tidak bocor).
var ErrChatHidden = errors.New("chat tidak ditemukan")

// CheckAccess memastikan pengguna boleh melihat chat (dan membalas bila
// reply=true). Saat membalas chat di antrean, chat otomatis menjadi milik
// pengguna itu, kecuali perannya boleh membalas chat siapa pun.
func (u *ChatUseCase) CheckAccess(ctx context.Context, contactID, userID uuid.UUID, role string, reply bool) (*domain.Contact, error) {
	c, err := u.contacts.FindByID(ctx, contactID, userID)
	if err != nil {
		return nil, err
	}
	self := userID.String()
	assigned := uuidStr(c.AssignedAgentID)
	if !rbac.CanSeeChat(role, assigned, self) {
		return nil, ErrChatHidden
	}
	if !reply {
		return c, nil
	}
	if !rbac.CanReply(role, assigned, self) {
		return nil, ErrForbidden
	}
	if assigned == nil && !rbac.Can(role, rbac.ReplyAny) {
		return u.AssignContact(ctx, contactID, userID, role, &userID)
	}
	return c, nil
}
