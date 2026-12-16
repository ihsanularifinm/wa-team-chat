package wahacompat

import (
	"encoding/json"
	"net/http"

	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// Status sesi WAHA.
const (
	StatusStopped  = "STOPPED"
	StatusStarting = "STARTING"
	StatusScanQR   = "SCAN_QR_CODE"
	StatusWorking  = "WORKING"
	StatusFailed   = "FAILED"
	engineName     = "GOWS" // engine WAHA yang juga berbasis whatsmeow
	compatVersion  = "0.1.0-wa-team-chat"
	compatTier     = "CORE"
)

// MapState menerjemahkan state Manager ke status sesi WAHA. clientAlive
// menandai klien whatsmeow masih ada (sedang menyambung ulang), sehingga
// "disconnected" dilaporkan STARTING alih-alih STOPPED.
func MapState(s whatsapp.State, clientAlive bool) string {
	switch s {
	case whatsapp.StateConnected:
		return StatusWorking
	case whatsapp.StateQR:
		return StatusScanQR
	case whatsapp.StateConnecting:
		return StatusStarting
	case whatsapp.StateDisconnected:
		if clientAlive {
			return StatusStarting
		}
		return StatusStopped
	case whatsapp.StateLoggedOut:
		return StatusStopped
	}
	return StatusFailed
}

// Me adalah identitas akun yang tersambung.
type Me struct {
	ID       string `json:"id"`
	PushName string `json:"pushName"`
}

// WebhookRetries mengikuti bentuk config WAHA.
type WebhookRetries struct {
	Policy       string  `json:"policy,omitempty"` // constant | linear | exponential
	DelaySeconds float64 `json:"delaySeconds,omitempty"`
	Attempts     int     `json:"attempts,omitempty"`
}

// WebhookHMAC menyimpan kunci tanda tangan.
type WebhookHMAC struct {
	Key string `json:"key,omitempty"`
}

// Header tambahan yang dikirim bersama webhook.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// WebhookConfig satu tujuan webhook.
type WebhookConfig struct {
	URL           string          `json:"url"`
	Events        []string        `json:"events"`
	HMAC          *WebhookHMAC    `json:"hmac,omitempty"`
	Retries       *WebhookRetries `json:"retries,omitempty"`
	CustomHeaders []Header        `json:"customHeaders,omitempty"`
}

// SessionConfig adalah bagian config sesi WAHA yang kita dukung. Field lain
// yang dikirim klien (proxy, debug, noweb, ...) disimpan apa adanya di Extra
// supaya GET mengembalikan yang dikirim.
type SessionConfig struct {
	Webhooks []WebhookConfig            `json:"webhooks,omitempty"`
	Extra    map[string]json.RawMessage `json:"-"`
}

// MarshalJSON menggabungkan Extra dan Webhooks.
func (c SessionConfig) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(c.Extra)+1)
	for k, v := range c.Extra {
		out[k] = v
	}
	if c.Webhooks != nil {
		out["webhooks"] = c.Webhooks
	}
	return json.Marshal(out)
}

// UnmarshalJSON memisahkan webhooks dari field lain.
func (c *SessionConfig) UnmarshalJSON(b []byte) error {
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if wh, ok := raw["webhooks"]; ok {
		if err := json.Unmarshal(wh, &c.Webhooks); err != nil {
			return err
		}
		delete(raw, "webhooks")
	}
	c.Extra = raw
	return nil
}

// Session adalah respons GET /api/sessions/{name}.
type Session struct {
	Name   string         `json:"name"`
	Status string         `json:"status"`
	Config *SessionConfig `json:"config"`
	Me     *Me            `json:"me"`
	Engine map[string]any `json:"engine"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr menulis error berformat NestJS seperti WAHA:
// {"statusCode":400,"message":"...","error":"Bad Request"}.
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"statusCode": status,
		"message":    msg,
		"error":      http.StatusText(status),
	})
}
