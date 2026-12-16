package routing

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	grupA = "120363000000000001@g.us"
	grupB = "120363000000000002@g.us"
)

func rule(kind, phone, text, target string) Rule {
	return Rule{ID: uuid.New(), Name: kind + "-" + phone + text, Kind: kind, MatchPhone: phone, MatchText: text, TargetJID: target, Active: true}
}

func TestDecideRedirect(t *testing.T) {
	rules := []Rule{
		rule(KindRedirect, "6280000000001", "", grupA),
		rule(KindRedirect, "6280000000002", "", grupB),
	}
	p := Decide(rules, "6280000000002", "halo")
	if p.Redirect == nil || p.Redirect.TargetJID != grupB {
		t.Fatalf("redirect = %+v", p.Redirect)
	}
	if p := Decide(rules, "6280000000009", "halo"); p.Redirect != nil {
		t.Fatal("nomor biasa tidak boleh dialihkan")
	}
}

func TestDecideInactiveIgnored(t *testing.T) {
	r := rule(KindRedirect, "6280000000001", "", grupA)
	r.Active = false
	if p := Decide([]Rule{r}, "6280000000001", "x"); p.Redirect != nil {
		t.Fatal("aturan nonaktif dipakai")
	}
}

func TestDecideCopyByText(t *testing.T) {
	rules := []Rule{rule(KindCopy, "", "surat peringatan|Rekap", grupA)}
	if p := Decide(rules, "6280000000005", "Kami kirimkan SURAT PERINGATAN pertama"); len(p.Copies) != 1 {
		t.Fatalf("copies = %v", p.Copies)
	}
	if p := Decide(rules, "6280000000005", "Ananda hadir tepat waktu"); len(p.Copies) != 0 {
		t.Fatalf("teks tidak cocok tapi disalin: %v", p.Copies)
	}
}

func TestDecideCopyPhoneAndText(t *testing.T) {
	rules := []Rule{rule(KindCopy, "6280000000005", "rekap", grupA)}
	if p := Decide(rules, "6280000000005", "Rekap mingguan"); len(p.Copies) != 1 {
		t.Fatal("nomor+teks cocok harus disalin")
	}
	if p := Decide(rules, "6280000000006", "Rekap mingguan"); len(p.Copies) != 0 {
		t.Fatal("nomor lain tidak boleh disalin")
	}
}

func TestDecideCopyDedupAndUnconditional(t *testing.T) {
	rules := []Rule{
		rule(KindRedirect, "6280000000001", "", grupA),
		rule(KindCopy, "6280000000001", "", grupA), // sama dengan tujuan redirect
		rule(KindCopy, "", "rekap", grupB),
		rule(KindCopy, "6280000000001", "", grupB),                       // grup B sudah ada
		{ID: uuid.New(), Kind: KindCopy, TargetJID: grupB, Active: true}, // tanpa syarat
	}
	p := Decide(rules, "6280000000001", "rekap")
	if p.Redirect == nil || len(p.Copies) != 1 || p.Copies[0].TargetJID != grupB {
		t.Fatalf("plan = %+v", p)
	}
}

func TestValidate(t *testing.T) {
	ok := rule(KindRedirect, "6280000000001", "", grupA)
	ok.Name = "Grup wali kelas 7A"
	if err := Validate(ok); err != nil {
		t.Fatal(err)
	}
	bad := []Rule{
		{Name: "x", Kind: KindRedirect, TargetJID: grupA},
		{Name: "x", Kind: KindCopy, TargetJID: grupA},
		{Name: "x", Kind: KindRedirect, MatchPhone: "081234567890", TargetJID: grupA},
		{Name: "x", Kind: KindRedirect, MatchPhone: "6280000000001", TargetJID: "6280000000002@c.us"},
		{Name: "", Kind: KindCopy, MatchText: "a", TargetJID: grupA},
		{Name: "x", Kind: "lain", MatchText: "a", TargetJID: grupA},
	}
	for i, r := range bad {
		if Validate(r) == nil {
			t.Errorf("kasus %d harus ditolak: %+v", i, r)
		}
	}
}

func TestMaskPersonal(t *testing.T) {
	in := strings.Join([]string{
		"*MTs Contoh*",
		"Nama: Budi Contoh",
		"NIK: 1271010101010001",
		"NISN : 0012345678",
		"Alamat: Jl. Contoh No. 1",
		"Hubungi 0812-3456-7890 atau +6281234567890",
		"Email ortu@contoh.test",
		"Kehadiran 12/16, nilai 85.",
	}, "\n")
	out := MaskPersonal(in)
	for _, leak := range []string{"1271010101010001", "0012345678", "Jl. Contoh", "0812-3456-7890", "6281234567890", "ortu@contoh.test"} {
		if strings.Contains(out, leak) {
			t.Errorf("masih bocor %q:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"*MTs Contoh*", "Nama: Budi Contoh", "Kehadiran 12/16, nilai 85."} {
		if !strings.Contains(out, keep) {
			t.Errorf("hilang %q:\n%s", keep, out)
		}
	}
}
