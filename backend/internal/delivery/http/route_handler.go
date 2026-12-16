package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// RouteHandler: CRUD aturan rute grup untuk API kompatibel WAHA (admin).
type RouteHandler struct {
	uc *usecase.RouteUseCase
}

func NewRouteHandler(uc *usecase.RouteUseCase) *RouteHandler {
	return &RouteHandler{uc: uc}
}

// List: GET /api/route-rules
func (h *RouteHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.uc.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		writeOK(w, map[string]any{"items": []any{}})
		return
	}
	writeOK(w, map[string]any{"items": items})
}

// Groups: GET /api/route-rules/groups — grup yang bisa dipilih sebagai tujuan.
func (h *RouteHandler) Groups(w http.ResponseWriter, r *http.Request) {
	items, err := h.uc.Groups(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "daftar grup belum bisa diambil: "+err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items})
}

// Logs: GET /api/route-rules/logs?limit=100
func (h *RouteHandler) Logs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := h.uc.Logs(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		writeOK(w, map[string]any{"items": []any{}})
		return
	}
	writeOK(w, map[string]any{"items": items})
}

func actorID(r *http.Request) uuid.UUID {
	if c, ok := ClaimsFromContext(r.Context()); ok {
		return c.UserID
	}
	return uuid.Nil
}

func routeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrRouteNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, repository.ErrRouteAliasConflict):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// Create: POST /api/route-rules
func (h *RouteHandler) Create(w http.ResponseWriter, r *http.Request) {
	var in usecase.RouteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := h.uc.Create(r.Context(), in, actorID(r))
	if err != nil {
		routeError(w, err)
		return
	}
	writeOK(w, out)
}

// Update: PATCH /api/route-rules/{id} (isian lengkap seperti Create)
func (h *RouteHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var in usecase.RouteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := h.uc.Update(r.Context(), id, in, actorID(r))
	if err != nil {
		routeError(w, err)
		return
	}
	writeOK(w, out)
}

// Delete: DELETE /api/route-rules/{id} (soft delete)
func (h *RouteHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := h.uc.Delete(r.Context(), id, actorID(r)); err != nil {
		routeError(w, err)
		return
	}
	writeOK(w, map[string]string{"message": "deleted"})
}
