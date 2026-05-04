package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// StatusHandler menangani endpoint /api/statuses/* untuk feed status WA.
type StatusHandler struct {
	uc *usecase.StatusUseCase
}

func NewStatusHandler(uc *usecase.StatusUseCase) *StatusHandler {
	return &StatusHandler{uc: uc}
}

// List: GET /api/statuses?limit=100
// Mengembalikan semua status aktif (expires_at > NOW()) diurut terbaru.
func (h *StatusHandler) List(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	items, err := h.uc.List(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items, "limit": limit})
}

// ListMine: GET /api/statuses/mine?limit=50
func (h *StatusHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	items, err := h.uc.ListMine(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items, "limit": limit})
}

// Post: POST /api/statuses
// Body: {"text": "hello", "background_color": "#ff0055ff"} (background hex
// AARRGGBB opsional; "" = status teks biasa tanpa background).
func (h *StatusHandler) Post(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	var body struct {
		Text            string `json:"text"`
		BackgroundColor string `json:"background_color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var argb uint32
	if bg := strings.TrimPrefix(strings.TrimSpace(body.BackgroundColor), "#"); bg != "" {
		// Dukung hex 6-char (RRGGBB, alpha=0xff) dan 8-char (AARRGGBB).
		if len(bg) == 6 {
			bg = "ff" + bg
		}
		if len(bg) != 8 {
			writeError(w, http.StatusBadRequest, "background_color harus hex 6 atau 8 digit")
			return
		}
		v, err := strconv.ParseUint(bg, 16, 32)
		if err != nil {
			writeError(w, http.StatusBadRequest, "background_color bukan hex valid")
			return
		}
		argb = uint32(v)
	}
	st, err := h.uc.PostText(r.Context(), body.Text, argb)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, st)
}
