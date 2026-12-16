package usecase

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/types"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// APISenderName adalah label pengirim untuk pesan yang dikirim aplikasi lain
// lewat API kompatibel WAHA. Tampil di bubble sebagai "Dibalas oleh: API".
const APISenderName = "API"

// SendTextToJID mengirim teks ke JID (bukan contact ID) atas nama aplikasi
// lain (API), bukan agen. Kontak dibuat bila belum ada, lalu pesan dicatat di
// inbox sebagai pesan keluar tanpa sender_id supaya tim tetap melihatnya.
//
// replyToWAID opsional: wa_message_id pesan yang dibalas.
func (u *ChatUseCase) SendTextToJID(ctx context.Context, jid, text, replyToWAID string) (*domain.Message, *domain.Contact, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil, errors.New("text wajib diisi")
	}
	if u.wa == nil {
		return nil, nil, errors.New("whatsapp manager belum di-inject")
	}
	contact, err := u.upsertContactForJID(ctx, jid)
	if err != nil {
		return nil, nil, err
	}
	quotedID, quoteRef := u.resolveQuoteByWAID(ctx, contact, replyToWAID)

	waID, ts, err := u.wa.SendText(ctx, contact.JID, text, quoteRef)
	if err != nil {
		return nil, nil, err
	}
	msg := &domain.Message{
		ContactID:      contact.ID,
		WAMessageID:    ptrString(waID),
		IsFromMe:       true,
		MessageType:    domain.MsgTypeText,
		Content:        &text,
		QuotedID:       quotedID,
		ReadBy:         []string{},
		DeliveryStatus: domain.DeliverySent,
		Timestamp:      ts,
	}
	if err := u.saveAPIMessage(ctx, msg, contact); err != nil {
		return nil, nil, err
	}
	return msg, contact, nil
}

// SendMediaToJID mengirim media ke JID atas nama API. kind wajib salah satu
// image/audio/video/document (WAHA membedakan sendImage dan sendFile, jadi
// jenis ditentukan endpoint, bukan hanya MIME).
func (u *ChatUseCase) SendMediaToJID(
	ctx context.Context,
	jid, kind string,
	data []byte,
	mime, filename, caption, replyToWAID string,
) (*domain.Message, *domain.Contact, error) {
	if u.wa == nil {
		return nil, nil, errors.New("whatsapp manager belum di-inject")
	}
	if len(data) == 0 {
		return nil, nil, errors.New("file kosong")
	}
	if kind == "" {
		kind = whatsapp.DetectMediaKind(mime)
	}
	if kind == "" {
		return nil, nil, fmt.Errorf("tipe media tidak dikenali: %q", mime)
	}
	contact, err := u.upsertContactForJID(ctx, jid)
	if err != nil {
		return nil, nil, err
	}
	quotedID, quoteRef := u.resolveQuoteByWAID(ctx, contact, replyToWAID)

	waID, ts, err := u.wa.SendMedia(ctx, contact.JID, kind, data, mime, filename, caption, quoteRef)
	if err != nil {
		return nil, nil, err
	}
	var mediaURL string
	if u.media != nil {
		if url, serr := u.media.SaveBytes(data, mime, kind, waID); serr != nil {
			log.Printf("[chat-api] simpan media keluar gagal: %v", serr)
		} else {
			mediaURL = url
		}
	}
	msg := &domain.Message{
		ContactID:      contact.ID,
		WAMessageID:    ptrString(waID),
		IsFromMe:       true,
		MessageType:    kind,
		Content:        ptrIfNotEmpty(caption),
		MediaURL:       ptrIfNotEmpty(mediaURL),
		MediaMime:      ptrIfNotEmpty(mime),
		QuotedID:       quotedID,
		ReadBy:         []string{},
		DeliveryStatus: domain.DeliverySent,
		Timestamp:      ts,
	}
	if err := u.saveAPIMessage(ctx, msg, contact); err != nil {
		return nil, nil, err
	}
	return msg, contact, nil
}

func (u *ChatUseCase) saveAPIMessage(ctx context.Context, msg *domain.Message, contact *domain.Contact) error {
	if _, err := u.messages.Insert(ctx, msg); err != nil {
		// Pesan sudah terkirim ke WhatsApp; gagal simpan tidak boleh membuat
		// pemanggil mengirim ulang. Catat saja.
		log.Printf("[chat-api] simpan pesan %v gagal (pesan tetap terkirim): %v", msg.WAMessageID, err)
	}
	name := APISenderName
	msg.SenderName = &name
	u.notifier.Notify("message_out", map[string]any{
		"message": msg,
		"contact": contact,
		"source":  "api",
	})
	return nil
}

// upsertContactForJID memastikan kontak untuk JID ada di DB.
func (u *ChatUseCase) upsertContactForJID(ctx context.Context, jidStr string) (*domain.Contact, error) {
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return nil, fmt.Errorf("jid tidak valid: %w", err)
	}
	jid = jid.ToNonAD()
	c := &domain.Contact{JID: jid.String(), IsGroup: jid.Server == types.GroupServer}
	if jid.Server == types.DefaultUserServer {
		phone := jid.User
		c.Phone = &phone
	}
	return u.contacts.Upsert(ctx, c)
}

// resolveQuoteByWAID mencari pesan yang dibalas lewat wa_message_id. Kalau
// tidak ketemu, kiriman tetap jalan tanpa quote (bukan error).
func (u *ChatUseCase) resolveQuoteByWAID(ctx context.Context, contact *domain.Contact, waID string) (*uuid.UUID, *whatsapp.QuoteRef) {
	if waID == "" {
		return nil, nil
	}
	id, err := u.messages.FindIDByWAID(ctx, waID)
	if err != nil || id == uuid.Nil {
		return nil, nil
	}
	ref, err := u.resolveQuote(ctx, contact, &id)
	if err != nil {
		return nil, nil
	}
	return &id, ref
}
