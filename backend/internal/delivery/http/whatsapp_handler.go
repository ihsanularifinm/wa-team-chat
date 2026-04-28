package http

import (
	"net/http"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// WhatsAppHandler menangani endpoint /api/whatsapp/*.
//
// Semua endpoint di sini wajib admin role kecuali /status (boleh agent juga).
type WhatsAppHandler struct {
	uc *usecase.WhatsAppUseCase
}

func NewWhatsAppHandler(uc *usecase.WhatsAppUseCase) *WhatsAppHandler {
	return &WhatsAppHandler{uc: uc}
}

// Connect: POST /api/whatsapp/connect (admin)
// Memulai koneksi whatsmeow. Bila belum login, masuk fase QR.
func (h *WhatsAppHandler) Connect(w http.ResponseWriter, r *http.Request) {
	s, err := h.uc.Connect(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, s)
}

// Status: GET /api/whatsapp/status (auth)
func (h *WhatsAppHandler) Status(w http.ResponseWriter, r *http.Request) {
	writeOK(w, h.uc.Status())
}

// QR: GET /api/whatsapp/qr (admin)
// Return raw QR string + PNG data URI (siap di-render <img src=qr_png>).
func (h *WhatsAppHandler) QR(w http.ResponseWriter, r *http.Request) {
	s, png, err := h.uc.QR()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"state":    s.State,
		"qr":       s.QR,
		"qr_png":   png,
		"jid":      s.JID,
		"phone":    s.Phone,
		"pushname": s.PushName,
	})
}

// Logout: POST /api/whatsapp/logout (admin)
func (h *WhatsAppHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := h.uc.Logout(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]string{"message": "logged out"})
}
