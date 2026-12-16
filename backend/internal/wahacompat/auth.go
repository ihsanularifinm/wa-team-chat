package wahacompat

import (
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

// APIKey memeriksa kunci API gaya WAHA. Kunci bisa disimpan polos atau
// dalam bentuk "sha512:{hex}" (sama dengan WAHA_API_KEY versi hash);
// pemanggil tetap mengirim kunci polos.
type APIKey struct {
	plain []byte
	hash  []byte // sha512 kunci, dipakai kalau disimpan dalam bentuk hash
}

// NewAPIKey membuat pemeriksa dari nilai env.
func NewAPIKey(configured string) APIKey {
	configured = strings.TrimSpace(configured)
	if rest, ok := strings.CutPrefix(configured, "sha512:"); ok {
		if h, err := hex.DecodeString(strings.ToLower(rest)); err == nil && len(h) == sha512.Size {
			return APIKey{hash: h}
		}
	}
	return APIKey{plain: []byte(configured)}
}

// Valid membandingkan kunci dengan waktu konstan.
func (k APIKey) Valid(got string) bool {
	if got == "" {
		return false
	}
	if k.hash != nil {
		sum := sha512.Sum512([]byte(got))
		return subtle.ConstantTimeCompare(sum[:], k.hash) == 1
	}
	if len(k.plain) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), k.plain) == 1
}

// Middleware menolak permintaan tanpa kunci yang benar dengan 401 berformat
// WAHA. Kunci dibaca dari header X-Api-Key atau query ?x-api-key= (WAHA
// memakai query untuk URL media dan websocket).
func (k APIKey) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Api-Key")
		if got == "" {
			got = r.URL.Query().Get("x-api-key")
		}
		if !k.Valid(got) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"message":    "Unauthorized",
				"statusCode": http.StatusUnauthorized,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
