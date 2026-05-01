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
	contacts repository.ContactRepository
	messages repository.MessageRepository
	media    *MediaDownloader
	notifier Notifier

	// clientFn allows lazy resolution of the underlying whatsmeow client
	// (Manager owns it; circular reference avoided this way).
	clientFn func() *whatsmeow.Client

	// avatarFn dipanggil untuk resolve URL profile picture kontak.
	// Diisi oleh Manager.SetAvatarFn (lihat manager.go) saat wiring.
	avatarFn func(ctx context.Context, jid string) (string, error)
}

// SetAvatarFn menyuntikkan resolver avatar URL (Manager.GetAvatarURL).
func (h *MessageHandler) SetAvatarFn(fn func(ctx context.Context, jid string) (string, error)) {
	h.avatarFn = fn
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

// OnMessage menyimpan pesan masuk ke DB. Mendukung pesan personal (DM) maupun
// group (grup di-tandai dengan `is_group=true` dan `participant_jid` diisi).
// Pesan dari diri sendiri (echo dari device lain) tetap di-skip karena outgoing
// di-handle oleh ChatUseCase.SendText.
func (h *MessageHandler) OnMessage(ctx context.Context, evt *events.Message) {
	if evt == nil || evt.Message == nil {
		return
	}
	if evt.Info.IsFromMe {
		return
	}

	sender := evt.Info.Sender
	if sender.IsEmpty() {
		return
	}

	var (
		contactJID    string
		participantJID *string
		isGroup       = evt.Info.IsGroup
		pushName      = evt.Info.PushName
		phone         *string
		name          *string
	)
	if isGroup {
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
	} else {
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

	msg := buildDomainMessage(contact.ID, evt.Info.ID, false, evt.Info.Timestamp, evt.Message)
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

	// Download media untuk pesan live (best-effort).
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
		// Sudah ada di DB (mis. dari history sync sebelumnya) — skip broadcast.
		return
	}
	log.Printf("[whatsapp] saved msg id=%s type=%s from=%s group=%v",
		msg.ID, msg.MessageType, contactJID, isGroup)

	// Broadcast ke WS subscriber (frontend agent yang lagi online).
	h.notifier.Notify("message_in", map[string]any{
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
