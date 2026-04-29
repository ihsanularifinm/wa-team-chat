package whatsapp

import (
	"context"
	"log"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"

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

func (h *MessageHandler) OnHistorySync(ctx context.Context, evt *events.HistorySync) {
	// Untuk Task 2: skip history sync (volume bisa besar, biar ditangani Task 3+)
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

	msg := &domain.Message{
		ContactID:   contact.ID,
		WAMessageID: strPtr(evt.Info.ID),
		IsFromMe:    false,
		MessageType: domain.MsgTypeText,
		Timestamp:   evt.Info.Timestamp,
		ReadBy:      []string{},
	}

	waMsg := evt.Message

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
		h.tryDownload(ctx, msg, waMsg.GetImageMessage(), evt.Info.ID, "image")

	case waMsg.GetAudioMessage() != nil:
		msg.MessageType = domain.MsgTypeAudio
		h.tryDownload(ctx, msg, waMsg.GetAudioMessage(), evt.Info.ID, "audio")

	case waMsg.GetVideoMessage() != nil:
		msg.MessageType = domain.MsgTypeVideo
		if cap := waMsg.GetVideoMessage().GetCaption(); cap != "" {
			msg.Content = &cap
		}
		h.tryDownload(ctx, msg, waMsg.GetVideoMessage(), evt.Info.ID, "video")

	case waMsg.GetDocumentMessage() != nil:
		msg.MessageType = domain.MsgTypeDocument
		if cap := waMsg.GetDocumentMessage().GetCaption(); cap != "" {
			msg.Content = &cap
		} else if title := waMsg.GetDocumentMessage().GetTitle(); title != "" {
			msg.Content = &title
		}
		h.tryDownload(ctx, msg, waMsg.GetDocumentMessage(), evt.Info.ID, "document")

	case waMsg.GetStickerMessage() != nil:
		msg.MessageType = domain.MsgTypeSticker
		h.tryDownload(ctx, msg, waMsg.GetStickerMessage(), evt.Info.ID, "sticker")

	default:
		// Unsupported tipe — log & skip.
		log.Printf("[whatsapp] unsupported message type from %s (id=%s)", jid, evt.Info.ID)
		return
	}

	if err := h.messages.Insert(ctx, msg); err != nil {
		log.Printf("[whatsapp] insert message (%s) failed: %v", evt.Info.ID, err)
		return
	}
	log.Printf("[whatsapp] saved msg id=%s type=%s from=%s", msg.ID, msg.MessageType, jid)

	// Broadcast ke WS subscriber (frontend agent yang lagi online).
	h.notifier.Notify("message_in", map[string]any{
		"message": msg,
		"contact": contact,
	})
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
