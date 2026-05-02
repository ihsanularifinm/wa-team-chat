package http

import (
	"net/http"
	"time"

	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// AdminHandler menangani endpoint admin panel yang sifatnya cross-cutting
// (mis. dashboard stats yang gabungin beberapa repository).
//
// Mounted di /api/admin/* dengan RequireAdmin (admin + superadmin).
type AdminHandler struct {
	users    repository.UserRepository
	contacts repository.ContactRepository
	messages repository.MessageRepository
	wa       *whatsapp.Manager
}

func NewAdminHandler(
	users repository.UserRepository,
	contacts repository.ContactRepository,
	messages repository.MessageRepository,
	wa *whatsapp.Manager,
) *AdminHandler {
	return &AdminHandler{users: users, contacts: contacts, messages: messages, wa: wa}
}

// Stats: GET /api/admin/stats
//
// Mengembalikan metric ringkas untuk dashboard:
//   - total_users        : semua user (semua role)
//   - total_contacts     : semua kontak di DB
//   - messages_today     : pesan dengan timestamp >= 00:00 lokal hari ini
//   - whatsapp_state     : "connected" / "disconnected" / "qr" / dsb (dari Manager)
func (h *AdminHandler) Stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	totalUsers, err := h.users.Count(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	totalContacts, err := h.contacts.Count(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Start-of-today pakai Local zone server (sesuai konteks operasional).
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	messagesToday, err := h.messages.CountSince(ctx, startOfDay)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	state := "unknown"
	if h.wa != nil {
		state = string(h.wa.Status().State)
	}

	writeOK(w, map[string]any{
		"total_users":     totalUsers,
		"total_contacts":  totalContacts,
		"messages_today":  messagesToday,
		"whatsapp_state":  state,
		"server_time":     now.Format(time.RFC3339),
	})
}
