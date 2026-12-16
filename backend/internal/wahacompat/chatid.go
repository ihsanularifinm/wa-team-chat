// Package wahacompat menyediakan lapisan HTTP yang meniru kontrak WAHA
// (WhatsApp HTTP API, waha.devlike.pro) di atas klien whatsmeow yang sudah
// dipakai inbox tim. Tujuannya: aplikasi yang sudah punya integrasi
// "WAHA (server sendiri)" bisa memakai backend ini tanpa server WAHA asli.
//
// Lapisan ini berjalan di listener terpisah (lihat server.go), jadi tidak
// bertabrakan dengan /api milik dashboard.
package wahacompat

import (
	"errors"
	"strings"
)

// Server JID versi WAHA dan versi whatsmeow.
const (
	wahaUserServer = "c.us"
	waUserServer   = "s.whatsapp.net"
	groupServer    = "g.us"
	lidServer      = "lid"
	newsletterSrv  = "newsletter"
	maxPhoneDigits = 15 // E.164
	minPhoneDigits = 8
)

var errInvalidChatID = errors.New("chatId tidak valid: pakai format 628xxx@c.us atau ID grup @g.us")

// ToJID mengubah chatId gaya WAHA menjadi JID whatsmeow.
//
//	"6281234@c.us"          -> "6281234@s.whatsapp.net"
//	"6281234@s.whatsapp.net" -> tetap
//	"+62 812-34"            -> "6281234@s.whatsapp.net" (nomor polos diterima)
//	"1203630xxx@g.us"       -> tetap (grup)
//
// Nomor berawalan 0 ditolak: kode negara wajib, sama seperti WAHA.
func ToJID(chatID string) (string, error) {
	s := strings.TrimSpace(chatID)
	if s == "" {
		return "", errInvalidChatID
	}
	user, server, hasServer := strings.Cut(s, "@")
	if !hasServer {
		server = wahaUserServer
	}
	// Buang bagian device (628xx:12@s.whatsapp.net).
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[:i]
	}
	switch server {
	case wahaUserServer, waUserServer:
		phone, err := NormalizePhone(user)
		if err != nil {
			return "", err
		}
		return phone + "@" + waUserServer, nil
	case groupServer, lidServer, newsletterSrv:
		if user == "" {
			return "", errInvalidChatID
		}
		return user + "@" + server, nil
	default:
		return "", errInvalidChatID
	}
}

// FromJID mengubah JID whatsmeow menjadi chatId gaya WAHA (@c.us).
func FromJID(jid string) string {
	user, server, ok := strings.Cut(jid, "@")
	if !ok {
		return jid
	}
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[:i]
	}
	if server == waUserServer {
		server = wahaUserServer
	}
	return user + "@" + server
}

// NormalizePhone menyisakan digit dari nomor. Tanda +, spasi, titik, dan
// tanda hubung dibuang. Nomor berawalan 0 ditolak (kode negara wajib).
func NormalizePhone(raw string) (string, error) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
			// abaikan pemisah
		default:
			return "", errInvalidChatID
		}
	}
	p := b.String()
	if len(p) < minPhoneDigits || len(p) > maxPhoneDigits || p[0] == '0' {
		return "", errInvalidChatID
	}
	return p, nil
}

// SerializeMessageID membentuk ID pesan gaya WAHA: "{fromMe}_{chatId}_{id}".
func SerializeMessageID(fromMe bool, chatID, waID string) string {
	prefix := "false"
	if fromMe {
		prefix = "true"
	}
	return prefix + "_" + chatID + "_" + waID
}

// ParseMessageID mengambil wa_message_id dari ID gaya WAHA. ID polos
// (tanpa garis bawah) dikembalikan apa adanya.
func ParseMessageID(id string) string {
	id = strings.TrimSpace(id)
	if i := strings.LastIndexByte(id, '_'); i >= 0 {
		return id[i+1:]
	}
	return id
}
