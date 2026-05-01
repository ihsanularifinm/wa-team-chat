package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// TagHandler menangani endpoint CRUD untuk tag.
type TagHandler struct {
	uc *usecase.TagUseCase
}

func NewTagHandler(uc *usecase.TagUseCase) *TagHandler {
	return &TagHandler{uc: uc}
}

// List: GET /api/tags
func (h *TagHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.uc.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items})
}

// Create: POST /api/tags  (admin)
// Body: {"name": "VIP", "color": "#FBBF24"}
func (h *TagHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	t, err := h.uc.Create(r.Context(), body.Name, body.Color)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrTagDuplicate):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeOK(w, t)
}

// Delete: DELETE /api/tags/{id}  (admin)
func (h *TagHandler) Delete(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid tag id")
		return
	}
	if err := h.uc.Delete(r.Context(), id); err != nil {
		if errors.Is(err, repository.ErrTagNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]string{"message": "deleted"})
}
