package whatsapp

import (
	"context"
	"log"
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
func (h *MessageHandler) OnPresence(_ context.Context, evt *events.Presence) {
	if evt == nil {
		return
	}
	data := map[string]any{
		"jid":         evt.From.ToNonAD().String(),
		"unavailable": evt.Unavailable,
	}
	if !evt.LastSeen.IsZero() {
		data["last_seen"] = evt.LastSeen
	}
	h.notifier.Notify("presence", data)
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
	switch data.GetSyncType() {
	case waHistorySync.HistorySync_FULL,
		waHistorySync.HistorySync_RECENT,
		waHistorySync.HistorySync_INITIAL_BOOTSTRAP:
		// proses
	default:
		return
	}

	var imported, skipped int
	for _, conv := range data.GetConversations() {
		if conv == nil {
			continue
		}
		jidStr := conv.GetID()
		contactJID, err := types.ParseJID(jidStr)
		if err != nil || contactJID.Server != types.DefaultUserServer {
			continue // skip group, broadcast, status
		}

		contact, err := h.contacts.Upsert(ctx, &domain.Contact{
			JID:      contactJID.String(),
			Phone:    strPtr(contactJID.User),
			PushName: strPtr(conv.GetName()),
		})
		if err != nil {
			log.Printf("[whatsapp] history: upsert contact (%s) failed: %v", jidStr, err)
			continue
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

			inserted, err := h.messages.Insert(ctx, msg)
			if err != nil {
				log.Printf("[whatsapp] history: insert msg (%s) failed: %v", *msg.WAMessageID, err)
				continue
			}
			if inserted {
				imported++
			} else {
				skipped++
			}
		}
	}

	if imported > 0 || skipped > 0 {
		log.Printf("[whatsapp] history sync (%s): imported=%d, skipped/dup=%d",
			data.GetSyncType().String(), imported, skipped)
		h.notifier.Notify("history_synced", map[string]any{
			"type":     data.GetSyncType().String(),
			"imported": imported,
			"skipped":  skipped,
		})
	}
}

// OnMessage menyimpan pesan masuk ke DB. Saat ini hanya menangani pesan personal
// (bukan group, bukan broadcast).
func (h *MessageHandler) OnMessage(ctx context.Context, evt *events.Message) {
	if evt == nil || evt.Message == nil {
		return
	}
	// Skip pesan dari diri sendiri di device lain (akan kita handle saat outgoing API)
	if evt.Info.IsFromMe {
		return
	}
	// Skip group chat dulu — fokus 1-on-1
	if evt.Info.IsGroup {
		return
	}

	sender := evt.Info.Sender
	if sender.IsEmpty() {
		return
	}

	jid := sender.ToNonAD().String()
	pushName := evt.Info.PushName

	contact, err := h.contacts.Upsert(ctx, &domain.Contact{
		JID:      jid,
		Phone:    strPtr(sender.User),
		PushName: strPtr(pushName),
	})
	if err != nil {
		log.Printf("[whatsapp] upsert contact (%s) failed: %v", jid, err)
		return
	}

	msg := buildDomainMessage(contact.ID, evt.Info.ID, false, evt.Info.Timestamp, evt.Message)
	if msg == nil {
		log.Printf("[whatsapp] unsupported message type from %s (id=%s)", jid, evt.Info.ID)
		return
	}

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
	log.Printf("[whatsapp] saved msg id=%s type=%s from=%s", msg.ID, msg.MessageType, jid)

	// Broadcast ke WS subscriber (frontend agent yang lagi online).
	h.notifier.Notify("message_in", map[string]any{
		"message": msg,
		"contact": contact,
	})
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
