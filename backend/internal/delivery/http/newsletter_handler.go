package http

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// NewsletterHandler untuk endpoint subscribe/unsubscribe channel.
type NewsletterHandler struct {
	uc *usecase.NewsletterUseCase
}

func NewNewsletterHandler(uc *usecase.NewsletterUseCase) *NewsletterHandler {
	return &NewsletterHandler{uc: uc}
}

// List: GET /api/newsletters
// Mengembalikan semua channel yang di-follow user.
func (h *NewsletterHandler) List(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	items, err := h.uc.List(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items})
}

// Preview: POST /api/newsletters/preview
// Body: {"invite":"<code or full URL>"}
// Fetch metadata channel via invite tanpa follow.
func (h *NewsletterHandler) Preview(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	var body struct {
		Invite string `json:"invite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Invite == "" {
		writeError(w, http.StatusBadRequest, "invite kosong")
		return
	}
	c, err := h.uc.PreviewByInvite(r.Context(), body.Invite)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, c)
}

// Follow: POST /api/newsletters/follow
// Body: {"invite":"<code>"} atau {"jid":"<channelJID>"}
func (h *NewsletterHandler) Follow(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	var body struct {
		Invite string `json:"invite"`
		JID    string `json:"jid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Invite != "" {
		c, err := h.uc.FollowByInvite(r.Context(), body.Invite)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeOK(w, c)
		return
	}
	if body.JID == "" {
		writeError(w, http.StatusBadRequest, "perlu invite atau jid")
		return
	}
	if err := h.uc.Follow(r.Context(), body.JID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "jid": body.JID})
}

// Unfollow: DELETE /api/newsletters/{jid}
func (h *NewsletterHandler) Unfollow(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	jid := chi.URLParam(r, "jid")
	if jid == "" {
		writeError(w, http.StatusBadRequest, "jid kosong")
		return
	}
	if err := h.uc.Unfollow(r.Context(), jid); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "jid": jid})
}
