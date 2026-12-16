// Package routing memutuskan apakah kiriman lewat API dialihkan ke grup
// (redirect) dan/atau disalin ke grup pemantau (copy). Paket ini murni
// (tanpa DB/WhatsApp) supaya mudah dites.
package routing

import (
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Jenis aturan.
const (
	KindRedirect = "redirect"
	KindCopy     = "copy"
)

// Rule adalah aturan rute (salinan dari baris route_rules).
type Rule struct {
	ID           uuid.UUID
	Name         string
	Kind         string
	MatchPhone   string // digit saja; kosong = semua nomor (hanya untuk copy)
	MatchText    string // pola dipisah "|"; kosong = semua teks
	TargetJID    string // grup ...@g.us
	MaskPersonal bool
	Active       bool
}

// Plan adalah keputusan untuk satu kiriman.
type Plan struct {
	Redirect *Rule  // nil = kirim ke tujuan asli
	Copies   []Rule // salinan ke grup lain
}

// Decide mencocokkan kiriman ke nomor phone (digit) dengan teks text.
// Redirect: aturan aktif pertama dengan MatchPhone sama persis.
// Copy: semua aturan aktif yang nomornya cocok (atau kosong) DAN teksnya
// cocok (atau kosong). Salinan ke grup yang sama dengan tujuan redirect,
// atau grup yang sudah ada di daftar, dilewati.
func Decide(rules []Rule, phone, text string) Plan {
	var p Plan
	for i := range rules {
		r := rules[i]
		if r.Active && r.Kind == KindRedirect && r.MatchPhone != "" && r.MatchPhone == phone {
			p.Redirect = &r
			break
		}
	}
	seen := map[string]bool{}
	if p.Redirect != nil {
		seen[p.Redirect.TargetJID] = true
	}
	for _, r := range rules {
		if !r.Active || r.Kind != KindCopy || seen[r.TargetJID] {
			continue
		}
		if r.MatchPhone == "" && r.MatchText == "" {
			continue // aturan tanpa syarat tidak boleh menyalin semua pesan
		}
		if r.MatchPhone != "" && r.MatchPhone != phone {
			continue
		}
		if r.MatchText != "" && !TextMatches(r.MatchText, text) {
			continue
		}
		seen[r.TargetJID] = true
		p.Copies = append(p.Copies, r)
	}
	return p
}

// TextMatches true bila text mengandung salah satu pola (dipisah "|"),
// tanpa membedakan huruf besar-kecil.
func TextMatches(patterns, text string) bool {
	lt := strings.ToLower(text)
	for _, p := range strings.Split(patterns, "|") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" && strings.Contains(lt, p) {
			return true
		}
	}
	return false
}

// Validate memeriksa aturan sebelum disimpan.
func Validate(r Rule) error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("nama aturan wajib diisi")
	}
	switch r.Kind {
	case KindRedirect:
		if r.MatchPhone == "" {
			return errors.New("aturan alihkan wajib punya nomor alias")
		}
	case KindCopy:
		if r.MatchPhone == "" && strings.TrimSpace(r.MatchText) == "" {
			return errors.New("aturan salin wajib punya nomor tujuan atau pola teks")
		}
	default:
		return errors.New("jenis aturan harus redirect atau copy")
	}
	if r.MatchPhone != "" && !digitsOnly.MatchString(r.MatchPhone) {
		return errors.New("nomor harus digit dengan kode negara, mis. 6281234567890")
	}
	if !strings.HasSuffix(r.TargetJID, "@g.us") || len(r.TargetJID) <= len("@g.us") {
		return errors.New("tujuan harus grup WhatsApp (ID berakhiran @g.us)")
	}
	return nil
}

var digitsOnly = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)

// Pola data pribadi yang disembunyikan sebelum teks disalin ke grup.
var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// Nomor HP Indonesia: +62/62/08 diikuti 7-13 digit, boleh dipisah spasi/tanda hubung.
	rePhone = regexp.MustCompile(`(?:\+62|\b62|\b0)8[0-9](?:[ -]?[0-9]){6,11}\b`)
	// Deretan 10 digit atau lebih (NIK 16 digit, NISN 10 digit, nomor KK, rekening).
	reLongNum = regexp.MustCompile(`\b[0-9]{10,}\b`)
	// Baris berlabel data pribadi: nilai setelah tanda ":" disembunyikan.
	reLabeled = regexp.MustCompile(`(?im)^(\s*[*_]*(?:nik|nisn|nis|no\.? ?kk|nomor kk|alamat|tempat,? tanggal lahir|ttl|tanggal lahir|no\.? ?hp|nomor hp|no\.? ?telp|nomor telepon|email|nama ibu|nama ayah)[*_]*\s*:)[^\n]*`)
)

// Placeholder pengganti data pribadi.
const Hidden = "[disembunyikan]"

// MaskPersonal menyembunyikan data pribadi yang umum di pesan sekolah:
// nilai baris berlabel (NIK, NISN, alamat, tanggal lahir, nomor HP, ...),
// email, nomor HP, dan deretan angka panjang (NIK/NISN/KK).
func MaskPersonal(text string) string {
	out := reLabeled.ReplaceAllString(text, "${1} "+Hidden)
	out = reEmail.ReplaceAllString(out, Hidden)
	out = rePhone.ReplaceAllString(out, Hidden)
	out = reLongNum.ReplaceAllString(out, Hidden)
	return out
}
