package whatsapp

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/google/uuid"
	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
)

// avatarFetchTimeout membatasi durasi total fetch avatar (network roundtrip ke
// server WhatsApp + HTTP download). Tidak boleh terlalu pendek karena server
// signal sometimes lambat; juga tidak boleh terlalu panjang agar goroutine
// tidak menumpuk saat banyak contact baru sekaligus.
const avatarFetchTimeout = 20 * time.Second

// MessageHandler implements EventHandler — meng-persist event WhatsApp ke DB.
//
// Saat pesan masuk:
//  1. Upsert contact (by JID)
//  2. Download media kalau ada (image/audio/video/document/sticker)
//  3. Insert ke tabel messages
type MessageHandler struct {
	contacts  repository.ContactRepository
	messages  repository.MessageRepository
	statuses  repository.StatusRepository
	reactions repository.ReactionRepository
	media     *MediaDownloader
	notifier  Notifier

	// clientFn allows lazy resolution of the underlying whatsmeow client
	// (Manager owns it; circular reference avoided this way).
	clientFn func() *whatsmeow.Client

	// avatarFn dipanggil untuk resolve URL profile picture kontak.
	// Diisi oleh Manager.SetAvatarFn (lihat manager.go) saat wiring.
	avatarFn func(ctx context.Context, jid string) (string, error)

	// ownJIDFn mengembalikan non-AD JID akun WhatsApp kita sendiri (mis.
	// "62812...@s.whatsapp.net"). Dipakai untuk deteksi mention/reply ke
	// kita di pesan group. Return string kosong kalau belum pair.
	ownJIDFn func() string
}

// SetStatusRepo menyuntikkan repository untuk persist status messages.
// Optional — kalau nil, handleStatus akan skip save tapi tetap log.
func (h *MessageHandler) SetStatusRepo(r repository.StatusRepository) {
	h.statuses = r
}

// SetReactionRepo menyuntikkan repository untuk persist reaksi pesan.
// Optional — kalau nil, reaction event akan di-log & di-skip.
func (h *MessageHandler) SetReactionRepo(r repository.ReactionRepository) {
	h.reactions = r
}

// SetAvatarFn menyuntikkan resolver avatar URL (Manager.GetAvatarURL).
func (h *MessageHandler) SetAvatarFn(fn func(ctx context.Context, jid string) (string, error)) {
	h.avatarFn = fn
}

// SetOwnJIDFn menyuntikkan resolver own JID (Manager.OwnJID).
func (h *MessageHandler) SetOwnJIDFn(fn func() string) {
	h.ownJIDFn = fn
}

// NewMessageHandler membuat handler. clientFn dipanggil saat butuh download media.
func NewMessageHandler(
	contacts repository.ContactRepository,
	messages repository.MessageRepository,
	media *MediaDownloader,
	clientFn func() *whatsmeow.Client,
) *MessageHandler {
	return &MessageHandler{
		contacts: contacts,
		messages: messages,
		media:    media,
		notifier: noopNotifier{},
		clientFn: clientFn,
	}
}

// SetNotifier menyuntikkan publisher event (mis. WebSocket hub).
func (h *MessageHandler) SetNotifier(n Notifier) {
	if n == nil {
		h.notifier = noopNotifier{}
		return
	}
	h.notifier = n
}

func (h *MessageHandler) OnConnected() {
	log.Printf("[whatsapp] connected to WA server")
	// Broadcast presence "available" supaya server WA cache pushname kita
	// (tanpa ini, kontak akan lihat "-" sebagai nama). Sekaligus avatar kita
	// muncul "online" di kontak yang punya privilege presence.
	go h.broadcastOwnPresence()
	// Bulk-import saved contact names dari device store. Dipanggil async
	// supaya tidak blok event dispatch. AppState sync biasanya sudah selesai
	// saat Connected (server-side history sync juga akan trigger OnContact).
	go h.importSavedContacts()
	// Bulk-sync newsletter (channel) yang di-follow user. Subscribe live update
	// per channel supaya pesan baru ke-stream realtime.
	go h.importSubscribedNewsletters()
}

// broadcastOwnPresence mengirim PresenceAvailable ke server WA — sekali
// langsung pas connect, lalu loop refresh tiap 5 menit selama klien masih
// terhubung. Server kadang reset state setelah idle panjang, refresh berkala
// memastikan kontak yang lihat presence selalu melihat kita "online".
//
// Loop berhenti otomatis kalau client.IsConnected() == false (mis. karena
// Disconnect / LoggedOut). Idempoten — boleh dipanggil ulang saat reconnect.
func (h *MessageHandler) broadcastOwnPresence() {
	if h.clientFn == nil {
		return
	}
	send := func() bool {
		cli := h.clientFn()
		if cli == nil || !cli.IsConnected() {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := cli.SendPresence(ctx, types.PresenceAvailable); err != nil {
			log.Printf("[whatsapp] send own presence: %v", err)
		}
		return true
	}
	if !send() {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		if !send() {
			return
		}
	}
}

// importSavedContacts mengambil semua entry address book dari whatsmeow store
// (sudah di-sync dari HP) dan update kolom contacts.name di DB kita supaya UI
// menampilkan nama tersimpan, bukan push_name/phone.
func (h *MessageHandler) importSavedContacts() {
	if h.clientFn == nil {
		return
	}
	c := h.clientFn()
	if c == nil || c.Store == nil || c.Store.Contacts == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	all, err := c.Store.Contacts.GetAllContacts(ctx)
	if err != nil {
		log.Printf("[whatsapp] import saved contacts: %v", err)
		return
	}
	var n int
	for jid, info := range all {
		// Prioritas FullName > FirstName > BusinessName.
		var name string
		switch {
		case info.FullName != "":
			name = info.FullName
		case info.FirstName != "":
			name = info.FirstName
		case info.BusinessName != "":
			name = info.BusinessName
		}
		if name == "" {
			continue
		}
		jidStr := jid.ToNonAD().String()
		if err := h.contacts.UpdateName(ctx, jidStr, &name); err != nil {
			log.Printf("[whatsapp] import saved name (%s): %v", jidStr, err)
			continue
		}
		n++
	}
	if n > 0 {
		log.Printf("[whatsapp] imported %d saved contact names", n)
		h.notifier.Notify("contacts_reloaded", map[string]any{"reason": "saved_names_imported"})
	}
}

func (h *MessageHandler) OnLoggedOut() {
	log.Printf("[whatsapp] logged out (session removed)")
}

// OnChatPresence dipanggil saat kontak typing / paused.
// Forward ke notifier sebagai event "chat_presence".
func (h *MessageHandler) OnChatPresence(_ context.Context, evt *events.ChatPresence) {
	if evt == nil {
		return
	}
	h.notifier.Notify("chat_presence", map[string]any{
		"jid":   evt.MessageSource.Sender.ToNonAD().String(),
		"state": string(evt.State), // "composing" | "paused"
		"media": string(evt.Media), // "text" | "audio"
	})
}

// OnPresence dipanggil saat kontak online/offline. Hanya datang setelah
// SubscribePresence(jid) dipanggil sebelumnya.
func (h *MessageHandler) OnPresence(ctx context.Context, evt *events.Presence) {
	if evt == nil {
		return
	}
	jid := evt.From.ToNonAD().String()
	data := map[string]any{
		"jid":         jid,
		"unavailable": evt.Unavailable,
	}
	if !evt.LastSeen.IsZero() {
		data["last_seen"] = evt.LastSeen
	}
	h.notifier.Notify("presence", data)

	// Update DB: kontak available => set last_seen=NOW; offline + LastSeen ada
	// => pakai LastSeen dari event. Anti-downgrade ditangani repository.
	var t time.Time
	if !evt.Unavailable {
		t = time.Now().UTC()
	} else if !evt.LastSeen.IsZero() {
		t = evt.LastSeen
	}
	if !t.IsZero() {
		if err := h.contacts.UpdateLastSeen(ctx, jid, t); err != nil {
			log.Printf("[whatsapp] update last_seen (%s): %v", jid, err)
		}
	}
}

// OnHistorySync mengimport batch pesan historis dari HP saat pairing pertama atau
// reconnect. Hanya tipe sync yang relevan untuk inbox kita yang diproses
// (FULL / RECENT / INITIAL_BOOTSTRAP).
//
// Catatan: media tidak diunduh untuk pesan historis (file lama umumnya sudah
// di-rotate di server WhatsApp). UI hanya menampilkan caption/text.
func (h *MessageHandler) OnHistorySync(ctx context.Context, evt *events.HistorySync) {
	if evt == nil || evt.Data == nil {
		return
	}
	data := evt.Data
	syncType := data.GetSyncType().String()
	convCount := len(data.GetConversations())
	log.Printf("[whatsapp] history sync received: type=%s conversations=%d",
		syncType, convCount)

	switch data.GetSyncType() {
	case waHistorySync.HistorySync_FULL,
		waHistorySync.HistorySync_RECENT,
		waHistorySync.HistorySync_INITIAL_BOOTSTRAP:
		// proses
	default:
		log.Printf("[whatsapp] history sync skipped (type %s tidak relevan)", syncType)
		return
	}

	var imported, skipped, failed int
	for _, conv := range data.GetConversations() {
		if conv == nil {
			continue
		}
		jidStr := conv.GetID()
		contactJID, err := types.ParseJID(jidStr)
		if err != nil {
			continue
		}
		// Hanya proses DM & group; skip status/broadcast/newsletter.
		isGroup := false
		switch contactJID.Server {
		case types.DefaultUserServer:
			// DM
		case types.GroupServer:
			isGroup = true
		default:
			continue
		}

		contactRow := &domain.Contact{
			JID:      contactJID.String(),
			IsGroup:  isGroup,
			PushName: strPtr(conv.GetName()),
		}
		if !isGroup {
			contactRow.Phone = strPtr(contactJID.User)
		} else if conv.GetName() != "" {
			n := conv.GetName()
			contactRow.Name = &n
		}

		contact, err := h.contacts.Upsert(ctx, contactRow)
		if err != nil {
			log.Printf("[whatsapp] history: upsert contact (%s) failed: %v", jidStr, err)
			continue
		}

		// Best-effort fetch avatar untuk kontak history yang belum punya foto.
		// Async supaya proses sync tetap cepat (~1 goroutine per kontak baru).
		if contact.AvatarURL == nil {
			go h.fetchAvatarAsync(contact.ID, contact.JID)
		}

		for _, hsMsg := range conv.GetMessages() {
			webMsg := hsMsg.GetMessage()
			if webMsg == nil || webMsg.GetMessage() == nil || webMsg.GetKey() == nil {
				skipped++
				continue
			}

			ts := time.Unix(int64(webMsg.GetMessageTimestamp()), 0)
			msg := buildDomainMessage(
				contact.ID,
				webMsg.GetKey().GetID(),
				webMsg.GetKey().GetFromMe(),
				ts,
				webMsg.GetMessage(),
			)
			if msg == nil {
				skipped++
				continue
			}
			if isGroup {
				if pjid := webMsg.GetParticipant(); pjid != "" {
					if pj, perr := types.ParseJID(pjid); perr == nil {
						p := pj.ToNonAD().String()
						msg.ParticipantJID = &p
					}
				}
				// PushName di WebMessageInfo (history) adalah nama profile WA
				// participant — dipakai frontend untuk render label sender group.
				if pn := webMsg.GetPushName(); pn != "" {
					msg.ParticipantPushName = &pn
				}
			}
			msg.QuotedID = h.resolveQuotedID(ctx, webMsg.GetMessage())
			// Backfill mention/reply detection untuk pesan historis incoming.
			if !msg.IsFromMe && h.ownJIDFn != nil {
				msg.MentionsMe = detectMentionsMe(webMsg.GetMessage(), h.ownJIDFn())
			}

			inserted, err := h.messages.Insert(ctx, msg)
			if err != nil {
				log.Printf("[whatsapp] history: insert msg (%s) failed: %v", *msg.WAMessageID, err)
				failed++
				continue
			}
			if inserted {
				imported++
			} else {
				skipped++
			}
		}
	}

	log.Printf("[whatsapp] history sync done (%s): imported=%d skipped/dup=%d failed=%d",
		syncType, imported, skipped, failed)
	if imported > 0 {
		h.notifier.Notify("history_synced", map[string]any{
			"type":     syncType,
			"imported": imported,
			"skipped":  skipped,
		})
	}
}

// OnMessage menyimpan pesan masuk DAN outgoing-echo dari linked device (HP /
// official WA Web) ke DB. Mendukung pesan personal (DM) maupun group.
//
// Untuk pesan dengan `IsFromMe=true`:
//   - DM:    contact = penerima (evt.Info.Chat), bukan sender (=kita).
//   - Group: contact = group JID, participant = JID kita sendiri.
//
// Idempotent via ON CONFLICT pada wa_message_id — echo dari ChatUseCase.SendText
// kita sendiri akan ter-dedup otomatis (insert kedua return inserted=false).
func (h *MessageHandler) OnMessage(ctx context.Context, evt *events.Message) {
	if evt == nil || evt.Message == nil {
		return
	}

	sender := evt.Info.Sender
	if sender.IsEmpty() {
		return
	}

	// Status messages (stories): evt.Info.Chat.Server == "broadcast" dengan
	// user "status". Handle terpisah supaya tidak tercampur dengan contacts/messages.
	if evt.Info.Chat.Server == "broadcast" && evt.Info.Chat.User == "status" {
		h.handleStatus(ctx, evt)
		return
	}

	// Reaction: pesan tipe ReactionMessage → bukan pesan biasa, tapi upsert
	// ke tabel message_reactions terhadap pesan target. Di-handle di luar
	// alur contact upsert/insert normal.
	if rm := evt.Message.GetReactionMessage(); rm != nil {
		h.handleReaction(ctx, evt, rm)
		return
	}

	var (
		contactJID     string
		participantJID *string
		isGroup        = evt.Info.IsGroup
		isFromMe       = evt.Info.IsFromMe
		pushName       = evt.Info.PushName
		phone          *string
		name           *string
	)
	if isGroup {
		// Group: contact = group JID, participant = pengirim (kita atau orang lain).
		contactJID = evt.Info.Chat.String()
		participant := sender.ToNonAD().String()
		participantJID = &participant
		// Best-effort: ambil group subject sebagai contact name.
		if h.clientFn != nil {
			if c := h.clientFn(); c != nil {
				if gi, gerr := c.GetGroupInfo(ctx, evt.Info.Chat); gerr == nil && gi != nil && gi.Name != "" {
					n := gi.Name
					name = &n
				}
			}
		}
	} else if isFromMe {
		// DM outgoing dari linked device: contact = penerima (Chat), bukan kita.
		contactJID = evt.Info.Chat.ToNonAD().String()
		phone = strPtr(evt.Info.Chat.User)
	} else {
		// DM incoming: contact = pengirim.
		contactJID = sender.ToNonAD().String()
		phone = strPtr(sender.User)
	}

	ts := evt.Info.Timestamp
	contact, err := h.contacts.Upsert(ctx, &domain.Contact{
		JID:        contactJID,
		IsGroup:    isGroup,
		Phone:      phone,
		Name:       name,
		PushName:   strPtr(pushName),
		LastSeenAt: &ts,
	})
	if err != nil {
		log.Printf("[whatsapp] upsert contact (%s) failed: %v", contactJID, err)
		return
	}

	// Trigger fetch avatar async untuk contact baru (avatar_url masih NULL).
	if contact.AvatarURL == nil {
		go h.fetchAvatarAsync(contact.ID, contact.JID)
	}

	msg := buildDomainMessage(contact.ID, evt.Info.ID, isFromMe, evt.Info.Timestamp, evt.Message)
	if msg == nil {
		log.Printf("[whatsapp] unsupported message type from %s (id=%s)", contactJID, evt.Info.ID)
		return
	}
	msg.ParticipantJID = participantJID
	// Simpan PushName participant ke row message supaya UI group chat
	// bisa tampilkan nama profil WA pengirim (bukan cuma nomor).
	if isGroup && pushName != "" {
		msg.ParticipantPushName = &pushName
	}
	msg.QuotedID = h.resolveQuotedID(ctx, evt.Message)

	// Mention/reply detection — hanya untuk pesan incoming (kalau kita yang
	// kirim, tentu tidak relevan untuk badge "@" diri sendiri).
	if !isFromMe && h.ownJIDFn != nil {
		msg.MentionsMe = detectMentionsMe(evt.Message, h.ownJIDFn())
	}

	// Download media untuk pesan live (best-effort). Untuk pesan outgoing dari
	// device lain, MediaKey biasanya tetap valid — coba download juga.
	waMsg := evt.Message
	switch msg.MessageType {
	case domain.MsgTypeImage:
		h.tryDownload(ctx, msg, waMsg.GetImageMessage(), evt.Info.ID, "image")
	case domain.MsgTypeAudio:
		h.tryDownload(ctx, msg, waMsg.GetAudioMessage(), evt.Info.ID, "audio")
	case domain.MsgTypeVideo:
		h.tryDownload(ctx, msg, waMsg.GetVideoMessage(), evt.Info.ID, "video")
	case domain.MsgTypeDocument:
		h.tryDownload(ctx, msg, waMsg.GetDocumentMessage(), evt.Info.ID, "document")
	case domain.MsgTypeSticker:
		h.tryDownload(ctx, msg, waMsg.GetStickerMessage(), evt.Info.ID, "sticker")
	}

	inserted, err := h.messages.Insert(ctx, msg)
	if err != nil {
		log.Printf("[whatsapp] insert message (%s) failed: %v", evt.Info.ID, err)
		return
	}
	if !inserted {
		// Sudah ada di DB (mis. echo dari ChatUseCase.SendText, atau history sync).
		// Skip broadcast supaya tidak duplicate.
		return
	}
	log.Printf("[whatsapp] saved msg id=%s type=%s from=%s group=%v fromMe=%v",
		msg.ID, msg.MessageType, contactJID, isGroup, isFromMe)

	// Broadcast ke WS subscriber. Outgoing dari linked device → message_out
	// (konsisten dengan ChatUseCase). Frontend store handle keduanya identik.
	eventType := "message_in"
	if isFromMe {
		eventType = "message_out"
	}
	h.notifier.Notify(eventType, map[string]any{
		"message": msg,
		"contact": contact,
	})
}

// OnReceipt dipanggil saat ada acknowledgment dari WhatsApp untuk pesan outgoing
// kita (delivered / read / played) atau saat device lain dari kita membaca pesan
// incoming (read-self).
func (h *MessageHandler) OnReceipt(ctx context.Context, evt *events.Receipt) {
	if evt == nil || len(evt.MessageIDs) == 0 {
		return
	}

	status := mapReceiptType(evt.Type)
	if status == "" {
		return // tipe yang tidak relevan untuk progress UI (retry, sender, dll.)
	}

	ts := evt.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}

	updated := make([]string, 0, len(evt.MessageIDs))
	for _, mid := range evt.MessageIDs {
		if _, err := h.messages.UpdateDeliveryStatus(ctx, string(mid), status, ts); err != nil {
			if errors.Is(err, repository.ErrMessageNotFound) {
				continue // pesan belum di-import (mis. echo dari device lain)
			}
			log.Printf("[whatsapp] update delivery (%s, %s): %v", mid, status, err)
			continue
		}
		updated = append(updated, string(mid))
	}

	if len(updated) > 0 {
		h.notifier.Notify("delivery_status", map[string]any{
			"message_ids": updated,
			"status":      status,
			"timestamp":   ts,
		})
	}
}

// OnGroupInfo dipanggil saat ada perubahan metadata group (rename, topic,
// member add/remove, settings). Kita refresh contact name dari whatsmeow dan
// broadcast ke FE supaya sidebar update.
func (h *MessageHandler) OnGroupInfo(ctx context.Context, evt *events.GroupInfo) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.String()
	// Refetch group info untuk dapat nama terbaru.
	var name *string
	if h.clientFn != nil {
		if c := h.clientFn(); c != nil {
			if gi, gerr := c.GetGroupInfo(ctx, evt.JID); gerr == nil && gi != nil && gi.Name != "" {
				n := gi.Name
				name = &n
			}
		}
	}
	if name != nil {
		// Upsert minimal supaya nama terbaru tersimpan tanpa overwrite field lain.
		if _, err := h.contacts.Upsert(ctx, &domain.Contact{
			JID:     jidStr,
			IsGroup: true,
			Name:    name,
		}); err != nil {
			log.Printf("[whatsapp] group info upsert (%s): %v", jidStr, err)
		}
	}
	h.notifier.Notify("group_info_changed", map[string]any{
		"jid":  jidStr,
		"name": name,
	})
}

// OnJoinedGroup dipanggil saat kita masuk ke group baru (via invite link, dibuat
// sendiri, atau di-add oleh admin lain). Upsert contact + trigger avatar fetch.
func (h *MessageHandler) OnJoinedGroup(ctx context.Context, evt *events.JoinedGroup) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.String()
	name := evt.GroupName.Name
	contact, err := h.contacts.Upsert(ctx, &domain.Contact{
		JID:     jidStr,
		IsGroup: true,
		Name:    strPtr(name),
	})
	if err != nil {
		log.Printf("[whatsapp] joined group upsert (%s): %v", jidStr, err)
		return
	}
	if contact.AvatarURL == nil {
		go h.fetchAvatarAsync(contact.ID, contact.JID)
	}
	h.notifier.Notify("group_joined", map[string]any{
		"contact": contact,
	})
}

// OnPin dipanggil saat ada pin/unpin chat dari device lain (HP, WA Web).
// Sync ke kolom `contacts.is_pinned` lokal supaya UI kita ikut update.
func (h *MessageHandler) OnPin(ctx context.Context, evt *events.Pin) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	pinned := evt.Action.GetPinned()
	if err := h.contacts.UpdatePinned(ctx, jidStr, pinned); err != nil {
		log.Printf("[whatsapp] update pinned (%s): %v", jidStr, err)
		return
	}
	h.notifier.Notify("contact_state_changed", map[string]any{
		"jid":       jidStr,
		"is_pinned": pinned,
	})
}

// OnMute dipanggil saat ada mute/unmute chat dari device lain.
func (h *MessageHandler) OnMute(ctx context.Context, evt *events.Mute) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	var until *time.Time
	if evt.Action.GetMuted() {
		// MuteEndTimestamp 0 = forever; treat sebagai timestamp jauh di masa depan
		// supaya UI tahu kontak ini muted "selamanya".
		ms := evt.Action.GetMuteEndTimestamp()
		if ms == 0 {
			t := time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)
			until = &t
		} else {
			t := time.UnixMilli(ms)
			until = &t
		}
	}
	if err := h.contacts.UpdateMuteUntil(ctx, jidStr, until); err != nil {
		log.Printf("[whatsapp] update mute (%s): %v", jidStr, err)
		return
	}
	h.notifier.Notify("contact_state_changed", map[string]any{
		"jid":        jidStr,
		"mute_until": until,
	})
}

// OnArchive dipanggil saat ada archive/unarchive chat dari device lain.
func (h *MessageHandler) OnArchive(ctx context.Context, evt *events.Archive) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	archived := evt.Action.GetArchived()
	if err := h.contacts.UpdateArchived(ctx, jidStr, archived); err != nil {
		log.Printf("[whatsapp] update archived (%s): %v", jidStr, err)
		return
	}
	h.notifier.Notify("contact_state_changed", map[string]any{
		"jid":         jidStr,
		"is_archived": archived,
	})
}

// handleReaction memproses reaksi emoji untuk pesan.
// ReactionMessage.Key berisi identitas pesan target (wa_message_id, fromMe,
// chatJID). Kita resolve message_id lokal via FindIDByWAID lalu upsert ke
// message_reactions.
func (h *MessageHandler) handleReaction(ctx context.Context, evt *events.Message, rm *waE2E.ReactionMessage) {
	if h.reactions == nil {
		return
	}
	key := rm.GetKey()
	if key == nil {
		return
	}
	targetWAID := key.GetID()
	if targetWAID == "" {
		return
	}
	msgID, err := h.messages.FindIDByWAID(ctx, targetWAID)
	if err != nil {
		log.Printf("[whatsapp] reaction: lookup target %s: %v", targetWAID, err)
		return
	}
	if msgID == uuid.Nil {
		// Target message belum ada di DB kita (mis. pesan lama belum ke-sync).
		return
	}
	// Pelaku reaksi.
	reactor := evt.Info.Sender.ToNonAD().String()
	isFromMe := evt.Info.IsFromMe
	emoji := rm.GetText()
	ts := evt.Info.Timestamp
	rec := &domain.MessageReaction{
		MessageID:  msgID,
		ReactorJID: reactor,
		IsFromMe:   isFromMe,
		Emoji:      emoji,
		ReactedAt:  ts,
	}
	saved, _, err := h.reactions.Set(ctx, rec)
	if err != nil {
		log.Printf("[whatsapp] reaction set: %v", err)
		return
	}
	payload := map[string]any{
		"message_id":  msgID.String(),
		"reactor_jid": reactor,
		"is_from_me":  isFromMe,
		"emoji":       emoji,
	}
	if saved != nil {
		payload["id"] = saved.ID.String()
		payload["reacted_at"] = saved.ReactedAt
	}
	h.notifier.Notify("reaction_updated", payload)
}

// OnContact dipanggil saat entry address book (saved contact name) di-update
// di device user, termasuk full sync awal. Kita update kolom `contacts.name`
// supaya UI menampilkan nama yg disimpan user, bukan push_name/phone.
func (h *MessageHandler) OnContact(ctx context.Context, evt *events.Contact) {
	if evt == nil || evt.Action == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	var name *string
	// Prioritas: FullName > FirstName.
	if full := evt.Action.GetFullName(); full != "" {
		n := full
		name = &n
	} else if first := evt.Action.GetFirstName(); first != "" {
		n := first
		name = &n
	} else {
		// User hapus saved contact → set name ke NULL supaya fallback ke push_name.
		name = nil
	}
	if err := h.contacts.UpdateName(ctx, jidStr, name); err != nil {
		log.Printf("[whatsapp] update saved contact name (%s): %v", jidStr, err)
		return
	}
	h.notifier.Notify("contact_updated_name", map[string]any{
		"jid":  jidStr,
		"name": name,
	})
}

// OnStar dipanggil saat pesan di-star / unstar dari device lain.
// Update kolom `starred` di messages berdasarkan wa_message_id.
func (h *MessageHandler) OnStar(ctx context.Context, evt *events.Star) {
	if evt == nil || evt.Action == nil {
		return
	}
	starred := evt.Action.GetStarred()
	if err := h.messages.SetStarredByWAID(ctx, evt.MessageID, starred); err != nil {
		log.Printf("[whatsapp] update starred (%s): %v", evt.MessageID, err)
		return
	}
	h.notifier.Notify("message_starred", map[string]any{
		"wa_message_id": evt.MessageID,
		"starred":       starred,
	})
}

// OnMarkChatAsRead dipanggil saat device lain mark chat as read. Untuk MVP
// kita hanya broadcast ke FE supaya unread badge bisa di-clear (server-side
// mark per-agent tetap dilakukan saat agent kita buka chat).
func (h *MessageHandler) OnMarkChatAsRead(_ context.Context, evt *events.MarkChatAsRead) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	h.notifier.Notify("contact_state_changed", map[string]any{
		"jid":  jidStr,
		"read": evt.Action.GetRead(),
	})
}

// OnNewsletterJoin dipanggil saat user follow channel baru. Upsert sebagai
// contact dengan flag is_newsletter dan broadcast ke FE.
func (h *MessageHandler) OnNewsletterJoin(ctx context.Context, evt *events.NewsletterJoin) {
	if evt == nil {
		return
	}
	c := h.upsertNewsletter(ctx, &evt.NewsletterMetadata)
	if c == nil {
		return
	}
	h.notifier.Notify("newsletter_joined", map[string]any{"contact": c})
	// Subscribe live updates async — kalau gagal, log saja.
	go h.subscribeNewsletterLive(c.JID)
}

// OnNewsletterLeave dipanggil saat user unfollow channel. Set is_newsletter
// tetap, tapi flag baru kita pakai = mark archived (atau hapus row?).
// Untuk safety simpan history pesan, kita set is_archived=true & turunkan
// is_newsletter ke FALSE supaya tidak muncul di tab Channels lagi.
func (h *MessageHandler) OnNewsletterLeave(ctx context.Context, evt *events.NewsletterLeave) {
	if evt == nil {
		return
	}
	jidStr := evt.ID.String()
	if err := h.contacts.UpdateArchived(ctx, jidStr, true); err != nil {
		log.Printf("[whatsapp] newsletter leave archive: %v", err)
	}
	h.notifier.Notify("newsletter_left", map[string]any{"jid": jidStr})
}

// OnNewsletterLiveUpdate dipanggil saat ada pesan baru di channel yang
// di-follow. Setiap entry di Messages adalah satu pesan channel — kita
// persist ke tabel messages dengan contact_id = channel.
func (h *MessageHandler) OnNewsletterLiveUpdate(ctx context.Context, evt *events.NewsletterLiveUpdate) {
	if evt == nil || len(evt.Messages) == 0 {
		return
	}
	jidStr := evt.JID.String()
	contact, err := h.contacts.FindByJID(ctx, jidStr, uuid.Nil)
	if err != nil {
		// Belum ada di DB — fetch metadata & upsert.
		if h.clientFn != nil {
			if cli := h.clientFn(); cli != nil {
				if meta, merr := cli.GetNewsletterInfo(ctx, evt.JID); merr == nil && meta != nil {
					contact = h.upsertNewsletter(ctx, meta)
				}
			}
		}
		if contact == nil {
			log.Printf("[whatsapp] newsletter %s: kontak belum tersimpan & gagal fetch", jidStr)
			return
		}
	}
	for _, nm := range evt.Messages {
		if nm == nil || nm.Message == nil {
			continue
		}
		msg := buildDomainMessage(contact.ID, nm.MessageID, false, nm.Timestamp, nm.Message)
		if msg == nil {
			continue
		}
		// Channel: tidak ada participant (anonim broadcast). Sender adalah
		// channel itu sendiri — kita simpan namanya supaya FE bisa tampilkan.
		if contact.Name != nil {
			msg.ParticipantPushName = contact.Name
		}
		inserted, ierr := h.messages.Insert(ctx, msg)
		if ierr != nil {
			log.Printf("[whatsapp] newsletter insert msg: %v", ierr)
			continue
		}
		if !inserted {
			continue
		}
		h.notifier.Notify("message_in", map[string]any{
			"message": msg,
			"contact": contact,
		})
	}
}

// upsertNewsletter konversi NewsletterMetadata → domain.Contact dan upsert.
func (h *MessageHandler) upsertNewsletter(ctx context.Context, m *types.NewsletterMetadata) *domain.Contact {
	if m == nil {
		return nil
	}
	jidStr := m.ID.String()
	name := m.ThreadMeta.Name.Text
	subs := m.ThreadMeta.SubscriberCount
	verified := m.ThreadMeta.VerificationState == types.NewsletterVerificationStateVerified
	invite := m.ThreadMeta.InviteCode
	c := &domain.Contact{
		JID:                   jidStr,
		IsNewsletter:          true,
		NewsletterSubscribers: &subs,
		NewsletterVerified:    verified,
	}
	if name != "" {
		c.Name = &name
	}
	if invite != "" {
		c.NewsletterInvite = &invite
	}
	out, err := h.contacts.Upsert(ctx, c)
	if err != nil {
		log.Printf("[whatsapp] upsert newsletter %s: %v", jidStr, err)
		return nil
	}
	return out
}

// importSubscribedNewsletters mengambil semua channel yang di-follow user
// dari whatsmeow lalu upsert ke DB kita + subscribe live update per channel.
// Dipanggil saat OnConnected (post-login).
func (h *MessageHandler) importSubscribedNewsletters() {
	if h.clientFn == nil {
		return
	}
	cli := h.clientFn()
	if cli == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := cli.GetSubscribedNewsletters(ctx)
	if err != nil {
		log.Printf("[whatsapp] get subscribed newsletters: %v", err)
		return
	}
	for _, m := range list {
		if m == nil {
			continue
		}
		c := h.upsertNewsletter(ctx, m)
		if c == nil {
			continue
		}
		// Subscribe live update; whatsmeow akan emit NewsletterLiveUpdate
		// untuk pesan baru. Re-subscribe akan dilakukan oleh handler kalau
		// durasi sebelumnya habis (server biasa kasih ~1 jam).
		go h.subscribeNewsletterLive(c.JID)
	}
	log.Printf("[whatsapp] imported %d newsletters", len(list))
}

// subscribeNewsletterLive memanggil NewsletterSubscribeLiveUpdates, lalu
// schedule re-subscribe sebelum durasi habis. Idempoten — boleh dipanggil
// berkali-kali, whatsmeow akan handle.
func (h *MessageHandler) subscribeNewsletterLive(jidStr string) {
	if h.clientFn == nil {
		return
	}
	cli := h.clientFn()
	if cli == nil {
		return
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		log.Printf("[whatsapp] newsletter subscribe parse jid: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dur, err := cli.NewsletterSubscribeLiveUpdates(ctx, jid)
	if err != nil {
		log.Printf("[whatsapp] newsletter subscribe %s: %v", jidStr, err)
		return
	}
	log.Printf("[whatsapp] newsletter %s subscribed live (%s)", jidStr, dur)
}

// =====================================================================
// Call events
// =====================================================================

// callWAID generate stable wa_message_id untuk entry call. Pakai prefix
// `call:` supaya tidak collide dengan WA message ID asli (yang server-generated
// alphanum). Sama untuk insert (offer) maupun update (terminate).
func callWAID(callID string) string { return "call:" + callID }

// OnCallOffer dipanggil saat ada panggilan masuk. Kita persist sebagai entry
// messages bertipe "call" dengan content sementara "ringing" — akan di-update
// oleh OnCallTerminate ketika panggilan berakhir.
func (h *MessageHandler) OnCallOffer(ctx context.Context, evt *events.CallOffer) {
	if evt == nil {
		return
	}
	// Caller JID: pakai From (pemanggil non-AD form).
	callerJID := evt.From.ToNonAD().String()
	if callerJID == "" {
		return
	}
	// Upsert kontak supaya panggilan dari nomor baru tetap muncul di sidebar.
	contact, err := h.contacts.Upsert(ctx, &domain.Contact{JID: callerJID})
	if err != nil {
		log.Printf("[whatsapp] call offer upsert contact: %v", err)
		return
	}
	waID := callWAID(evt.CallID)
	content := "ringing"
	msg := &domain.Message{
		ContactID:      contact.ID,
		WAMessageID:    &waID,
		IsFromMe:       false,
		MessageType:    domain.MsgTypeCall,
		Content:        &content,
		Timestamp:      evt.Timestamp,
		DeliveryStatus: domain.DeliveryDelivered,
	}
	inserted, err := h.messages.Insert(ctx, msg)
	if err != nil {
		log.Printf("[whatsapp] call offer insert: %v", err)
		return
	}
	if !inserted {
		// Idempoten — kalau sudah ada, biarkan.
		return
	}
	h.notifier.Notify("message_in", map[string]any{
		"message": msg,
		"contact": contact,
	})
}

// OnCallTerminate dipanggil saat panggilan berakhir. Update entry call yang
// sebelumnya disimpan (via callWAID) dengan state final berdasarkan reason.
//
// Reason umum dari WA:
//   - "timeout"       → tidak terjawab (missed)
//   - "reject"        → di-decline penerima
//   - "accept"/""     → dijawab lalu berakhir
//   - "upgrade_required", "no_offer_data", dll → ended
func (h *MessageHandler) OnCallTerminate(ctx context.Context, evt *events.CallTerminate) {
	if evt == nil {
		return
	}
	state := mapCallReasonToState(evt.Reason)
	waID := callWAID(evt.CallID)
	if err := h.messages.UpdateContentByWAID(ctx, waID, state); err != nil {
		log.Printf("[whatsapp] call terminate update: %v", err)
	}
	// Broadcast ke FE supaya bubble bisa update label tanpa reload.
	h.notifier.Notify("call_state", map[string]any{
		"wa_message_id": waID,
		"state":         state,
	})
}

// mapCallReasonToState menormalisasi reason whatsmeow ke salah satu state UI:
// "missed" / "rejected" / "answered" / "ended".
func mapCallReasonToState(reason string) string {
	switch reason {
	case "timeout":
		return "missed"
	case "reject":
		return "rejected"
	case "accept", "":
		return "answered"
	default:
		return "ended"
	}
}

// OnPicture dipanggil saat avatar contact / group berubah. Trigger refresh
// async (best-effort, tidak fatal).
func (h *MessageHandler) OnPicture(_ context.Context, evt *events.Picture) {
	if evt == nil {
		return
	}
	jidStr := evt.JID.ToNonAD().String()
	// Find contact by JID supaya kita dapat ID-nya untuk update avatar.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), avatarFetchTimeout)
		defer cancel()
		c, err := h.contacts.FindByJID(ctx, jidStr, uuid.Nil)
		if err != nil {
			// Kontak belum tersimpan — biarkan, akan ke-fetch saat pesan pertama.
			return
		}
		h.fetchAvatarAsync(c.ID, c.JID)
	}()
}

// mapReceiptType memetakan whatsmeow types.ReceiptType ke domain delivery status.
// String kosong = tipe yang tidak kita simpan.
func mapReceiptType(t types.ReceiptType) string {
	switch t {
	case types.ReceiptTypeDelivered:
		return domain.DeliveryDelivered
	case types.ReceiptTypeRead, types.ReceiptTypeReadSelf:
		return domain.DeliveryRead
	case types.ReceiptTypePlayed, types.ReceiptTypePlayedSelf:
		return domain.DeliveryPlayed
	case types.ReceiptTypeServerError:
		return domain.DeliveryFailed
	default:
		return ""
	}
}

// extractContextInfo mengembalikan ContextInfo dari pesan apa pun yang punya
// (text/image/audio/video/document/sticker). Return nil kalau tidak ada quote.
func extractContextInfo(m *waE2E.Message) *waE2E.ContextInfo {
	if m == nil {
		return nil
	}
	switch {
	case m.GetExtendedTextMessage() != nil:
		return m.GetExtendedTextMessage().GetContextInfo()
	case m.GetImageMessage() != nil:
		return m.GetImageMessage().GetContextInfo()
	case m.GetAudioMessage() != nil:
		return m.GetAudioMessage().GetContextInfo()
	case m.GetVideoMessage() != nil:
		return m.GetVideoMessage().GetContextInfo()
	case m.GetDocumentMessage() != nil:
		return m.GetDocumentMessage().GetContextInfo()
	case m.GetStickerMessage() != nil:
		return m.GetStickerMessage().GetContextInfo()
	}
	return nil
}

// detectMentionsMe mengecek apakah pesan WA me-@-mention kita atau merupakan
// reply ke salah satu pesan kita. Return false kalau ownJID kosong (belum pair).
//
// Logika:
//   - MentionedJid list mengandung ownJID (non-AD form).
//   - QuotedMessage participant == ownJID (reply ke pesan kita).
//
// Match dilakukan terhadap user-part JID (sebelum '@') agar toleran terhadap
// variasi server suffix (`@s.whatsapp.net` vs LID `@lid`) dan agent-prefix.
func detectMentionsMe(m *waE2E.Message, ownJID string) bool {
	if ownJID == "" || m == nil {
		return false
	}
	ci := extractContextInfo(m)
	if ci == nil {
		return false
	}
	ownUser := jidUserPart(ownJID)
	if ownUser == "" {
		return false
	}

	for _, mj := range ci.GetMentionedJID() {
		if jidUserPart(mj) == ownUser {
			return true
		}
	}

	// Reply: jika participant pesan yang di-quote adalah kita, dan StanzaID
	// non-empty (memang quote, bukan ContextInfo dummy). Pakai user-part match
	// supaya toleran ke perbedaan server suffix.
	if ci.GetStanzaID() != "" && jidUserPart(ci.GetParticipant()) == ownUser {
		return true
	}
	return false
}

// jidUserPart mengembalikan bagian user dari JID string ("62812...@server" -> "62812...").
// String tanpa '@' di-return apa adanya. Empty string -> empty.
func jidUserPart(jid string) string {
	for i := 0; i < len(jid); i++ {
		if jid[i] == '@' {
			return jid[:i]
		}
	}
	return jid
}

// resolveQuotedID memeriksa ContextInfo dan jika ada referensi ke pesan lain
// (StanzaID), lookup UUID internal-nya di DB. Mengembalikan nil pointer jika
// tidak ada quote atau quoted message belum ter-import.
func (h *MessageHandler) resolveQuotedID(ctx context.Context, m *waE2E.Message) *uuid.UUID {
	ci := extractContextInfo(m)
	if ci == nil {
		return nil
	}
	stanza := ci.GetStanzaID()
	if stanza == "" {
		return nil
	}
	id, err := h.messages.FindIDByWAID(ctx, stanza)
	if err != nil {
		log.Printf("[whatsapp] resolve quoted (%s): %v", stanza, err)
		return nil
	}
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// buildDomainMessage memetakan *waE2E.Message ke domain.Message.
// Mengembalikan nil untuk tipe yang belum didukung.
func buildDomainMessage(contactID uuid.UUID, msgID string, isFromMe bool, ts time.Time, waMsg *waE2E.Message) *domain.Message {
	if waMsg == nil {
		return nil
	}
	msg := &domain.Message{
		ContactID:   contactID,
		WAMessageID: strPtr(msgID),
		IsFromMe:    isFromMe,
		MessageType: domain.MsgTypeText,
		Timestamp:   ts,
		ReadBy:      []string{},
	}

	switch {
	case waMsg.GetConversation() != "":
		text := waMsg.GetConversation()
		msg.MessageType = domain.MsgTypeText
		msg.Content = &text
	case waMsg.GetExtendedTextMessage() != nil:
		text := waMsg.GetExtendedTextMessage().GetText()
		msg.MessageType = domain.MsgTypeText
		if text != "" {
			msg.Content = &text
		}
	case waMsg.GetImageMessage() != nil:
		msg.MessageType = domain.MsgTypeImage
		if cap := waMsg.GetImageMessage().GetCaption(); cap != "" {
			msg.Content = &cap
		}
	case waMsg.GetAudioMessage() != nil:
		msg.MessageType = domain.MsgTypeAudio
	case waMsg.GetVideoMessage() != nil:
		msg.MessageType = domain.MsgTypeVideo
		if cap := waMsg.GetVideoMessage().GetCaption(); cap != "" {
			msg.Content = &cap
		}
	case waMsg.GetDocumentMessage() != nil:
		msg.MessageType = domain.MsgTypeDocument
		if cap := waMsg.GetDocumentMessage().GetCaption(); cap != "" {
			msg.Content = &cap
		} else if title := waMsg.GetDocumentMessage().GetTitle(); title != "" {
			msg.Content = &title
		}
	case waMsg.GetStickerMessage() != nil:
		msg.MessageType = domain.MsgTypeSticker
	default:
		return nil
	}
	return msg
}

// fetchAvatarAsync mengambil URL avatar via whatsmeow, men-download bytes lalu
// menyimpannya ke disk dan update kolom avatar_url di DB. Best-effort:
//   - jika tidak ada client/avatarFn/media, langsung return
//   - error transient (jaringan, privacy) tidak fatal — sekadar di-log
//
// Dipanggil sebagai goroutine dari OnMessage saat contact baru pertama kali
// muncul (avatar_url == NULL).
func (h *MessageHandler) fetchAvatarAsync(contactID uuid.UUID, jid string) {
	if h.avatarFn == nil || h.media == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), avatarFetchTimeout)
	defer cancel()

	url, err := h.avatarFn(ctx, jid)
	if err != nil {
		log.Printf("[whatsapp] avatar resolve (%s): %v", jid, err)
		return
	}
	if url == "" {
		return // kontak tanpa foto / privacy locked
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("[whatsapp] avatar request (%s): %v", jid, err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("[whatsapp] avatar download (%s): %v", jid, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		log.Printf("[whatsapp] avatar download (%s): status %d", jid, resp.StatusCode)
		return
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("[whatsapp] avatar read (%s): %v", jid, err)
		return
	}

	mime := resp.Header.Get("Content-Type")
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	idHint := "avatar_" + contactID.String()
	publicURL, err := h.media.SaveBytes(data, mime, "image", idHint)
	if err != nil {
		log.Printf("[whatsapp] avatar save (%s): %v", jid, err)
		return
	}

	if err := h.contacts.UpdateAvatar(ctx, contactID, &publicURL); err != nil {
		log.Printf("[whatsapp] avatar update db (%s): %v", jid, err)
		return
	}
	log.Printf("[whatsapp] avatar saved for %s -> %s", jid, publicURL)
}

// tryDownload best-effort — error tidak menggagalkan insert message (text/caption tetap tersimpan).
func (h *MessageHandler) tryDownload(
	ctx context.Context,
	msg *domain.Message,
	waMsg whatsmeow.DownloadableMessage,
	messageID, kind string,
) {
	if h.media == nil || h.clientFn == nil {
		return
	}
	client := h.clientFn()
	if client == nil {
		return
	}
	url, mime, err := h.media.Download(ctx, client, waMsg, messageID, kind)
	if err != nil {
		log.Printf("[whatsapp] download %s media failed (id=%s): %v", kind, messageID, err)
		return
	}
	msg.MediaURL = &url
	if mime != "" {
		msg.MediaMime = &mime
	}
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// handleStatus memproses event pesan yang diterima di chat status@broadcast
// (WhatsApp Stories). Disimpan ke tabel `statuses`, bukan `messages` /
// `contacts`, supaya UI feed status terpisah dari chat list.
//
// Idempotent via wa_message_id UNIQUE di statuses.
func (h *MessageHandler) handleStatus(ctx context.Context, evt *events.Message) {
	if h.statuses == nil {
		return
	}
	waMsg := evt.Message
	st := &domain.Status{
		WAMessageID: strPtr(evt.Info.ID),
		SenderJID:   evt.Info.Sender.ToNonAD().String(),
		IsFromMe:    evt.Info.IsFromMe,
		PostedAt:    evt.Info.Timestamp,
		ExpiresAt:   evt.Info.Timestamp.Add(24 * time.Hour),
		MessageType: "text",
	}
	if evt.Info.PushName != "" {
		n := evt.Info.PushName
		st.SenderName = &n
	}
	// Deteksi tipe + caption/text.
	if t := waMsg.GetConversation(); t != "" {
		content := t
		st.Content = &content
		st.MessageType = "text"
	} else if ext := waMsg.GetExtendedTextMessage(); ext != nil {
		if txt := ext.GetText(); txt != "" {
			c := txt
			st.Content = &c
		}
		if bg := ext.GetBackgroundArgb(); bg != 0 {
			bgStr := fmtBGColor(bg)
			st.BackgroundColor = &bgStr
		}
		st.MessageType = "text"
	} else if img := waMsg.GetImageMessage(); img != nil {
		st.MessageType = "image"
		if cap := img.GetCaption(); cap != "" {
			st.Content = &cap
		}
	} else if vid := waMsg.GetVideoMessage(); vid != nil {
		st.MessageType = "video"
		if cap := vid.GetCaption(); cap != "" {
			st.Content = &cap
		}
	} else if aud := waMsg.GetAudioMessage(); aud != nil {
		st.MessageType = "audio"
	}

	// Media download best-effort — jika gagal, status tetap tersimpan (text akan tetap ada).
	switch st.MessageType {
	case "image":
		h.tryDownloadStatus(ctx, st, waMsg.GetImageMessage(), evt.Info.ID, "status_image")
	case "video":
		h.tryDownloadStatus(ctx, st, waMsg.GetVideoMessage(), evt.Info.ID, "status_video")
	case "audio":
		h.tryDownloadStatus(ctx, st, waMsg.GetAudioMessage(), evt.Info.ID, "status_audio")
	}

	saved, err := h.statuses.Insert(ctx, st)
	if err != nil {
		log.Printf("[whatsapp] insert status failed (id=%s): %v", evt.Info.ID, err)
		return
	}
	if saved == nil {
		// Duplicate — sudah pernah di-save.
		return
	}
	h.notifier.Notify("status_received", map[string]any{
		"status": saved,
	})
}

// tryDownloadStatus mirror tryDownload untuk message, tapi update struct Status.
func (h *MessageHandler) tryDownloadStatus(ctx context.Context, st *domain.Status, waMsg whatsmeow.DownloadableMessage, messageID, kind string) {
	if h.media == nil || h.clientFn == nil || waMsg == nil {
		return
	}
	client := h.clientFn()
	if client == nil {
		return
	}
	url, mime, err := h.media.Download(ctx, client, waMsg, messageID, kind)
	if err != nil {
		log.Printf("[whatsapp] download %s failed (id=%s): %v", kind, messageID, err)
		return
	}
	st.MediaURL = &url
	if mime != "" {
		st.MediaMime = &mime
	}
}

// fmtBGColor mengubah nilai ARGB uint32 ke hex "#AARRGGBB".
func fmtBGColor(argb uint32) string {
	const hex = "0123456789abcdef"
	buf := [9]byte{'#'}
	for i := 0; i < 8; i++ {
		nibble := (argb >> uint((7-i)*4)) & 0xF
		buf[i+1] = hex[nibble]
	}
	return string(buf[:])
}
