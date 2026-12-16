package wahacompat

import (
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestToJID(t *testing.T) {
	cases := []struct {
		in, want string
		wantErr  bool
	}{
		{"6281234567890@c.us", "6281234567890@s.whatsapp.net", false},
		{"6281234567890@s.whatsapp.net", "6281234567890@s.whatsapp.net", false},
		{"6281234567890:12@s.whatsapp.net", "6281234567890@s.whatsapp.net", false},
		{"+62 812-3456-7890", "6281234567890@s.whatsapp.net", false},
		{"6281234567890", "6281234567890@s.whatsapp.net", false},
		{"120363012345678901@g.us", "120363012345678901@g.us", false},
		{"123456789@lid", "123456789@lid", false},
		{"081234567890@c.us", "", true}, // tanpa kode negara
		{"62abc@c.us", "", true},
		{"62812@example.com", "", true},
		{"", "", true},
		{"@g.us", "", true},
		{"1234567890123456@c.us", "", true}, // > 15 digit
	}
	for _, c := range cases {
		got, err := ToJID(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ToJID(%q) = %q, mau error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ToJID(%q) = %q, %v; mau %q", c.in, got, err, c.want)
		}
	}
}

func TestFromJID(t *testing.T) {
	cases := map[string]string{
		"6281234567890@s.whatsapp.net":   "6281234567890@c.us",
		"6281234567890:7@s.whatsapp.net": "6281234567890@c.us",
		"120363012345678901@g.us":        "120363012345678901@g.us",
		"6281234567890@c.us":             "6281234567890@c.us",
	}
	for in, want := range cases {
		if got := FromJID(in); got != want {
			t.Errorf("FromJID(%q) = %q, mau %q", in, got, want)
		}
	}
}

func TestMessageIDRoundTrip(t *testing.T) {
	id := SerializeMessageID(true, "6281234567890@c.us", "3EB0ABC")
	if id != "true_6281234567890@c.us_3EB0ABC" {
		t.Fatalf("serialize = %q", id)
	}
	if got := ParseMessageID(id); got != "3EB0ABC" {
		t.Fatalf("parse = %q", got)
	}
	if got := ParseMessageID("3EB0ABC"); got != "3EB0ABC" {
		t.Fatalf("parse polos = %q", got)
	}
}

func TestAPIKey(t *testing.T) {
	k := NewAPIKey("kunci-rahasia-contoh-123")
	if !k.Valid("kunci-rahasia-contoh-123") {
		t.Fatal("kunci benar ditolak")
	}
	if k.Valid("kunci-rahasia-contoh-12") || k.Valid("") {
		t.Fatal("kunci salah diterima")
	}

	sum := sha512.Sum512([]byte("kunci-hash-contoh-456"))
	hk := NewAPIKey("sha512:" + hex.EncodeToString(sum[:]))
	if !hk.Valid("kunci-hash-contoh-456") {
		t.Fatal("kunci hash benar ditolak")
	}
	if hk.Valid("sha512:" + hex.EncodeToString(sum[:])) {
		t.Fatal("nilai hash itu sendiri tidak boleh diterima sebagai kunci")
	}

	if NewAPIKey("").Valid("apa-saja") {
		t.Fatal("kunci kosong harus menolak semua")
	}
}

func TestAPIKeyMiddleware(t *testing.T) {
	k := NewAPIKey("kunci-rahasia-contoh-123")
	h := k.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("tanpa kunci: status %d", rec.Code)
	}
	if body := rec.Body.String(); body != "{\"message\":\"Unauthorized\",\"statusCode\":401}\n" {
		t.Fatalf("body 401 = %q", body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	req.Header.Set("X-Api-Key", "kunci-rahasia-contoh-123")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("header benar: status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/x?x-api-key=kunci-rahasia-contoh-123", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("query benar: status %d", rec.Code)
	}
}
