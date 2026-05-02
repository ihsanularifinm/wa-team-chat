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

// UserHandler menangani endpoint /api/users/* untuk admin panel.
//
// Semua route di-pasang setelah JWTAuth + RequireAdmin di router.
// Policy fine-grained (admin tidak boleh sentuh superadmin) di-enforce
// di layer usecase, BUKAN di middleware — supaya error message konsisten.
type UserHandler struct {
	uc *usecase.UserUseCase
}

func NewUserHandler(uc *usecase.UserUseCase) *UserHandler {
	return &UserHandler{uc: uc}
}

// List: GET /api/users?q=text&limit=50&offset=0
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	limit, offset := paginationFromQuery(r)
	q := r.URL.Query().Get("q")

	items, total, err := h.uc.ListUsers(r.Context(), claims.Role, q, limit, offset)
	if err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  limit,
		"offset": offset,
		"q":      q,
	})
}

// Get: GET /api/users/{id}
func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	u, err := h.uc.GetUser(r.Context(), claims.Role, id)
	if err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, u)
}

// Create: POST /api/users
// Body: {username, password, full_name, role}
func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		FullName string `json:"full_name"`
		Role     string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	u, err := h.uc.CreateUser(r.Context(), claims.Role, usecase.CreateUserInput{
		Username: body.Username,
		Password: body.Password,
		FullName: body.FullName,
		Role:     body.Role,
	})
	if err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, u)
}

// Update: PATCH /api/users/{id}
// Body: {full_name?, role?, is_active?}  (semua optional)
func (h *UserHandler) Update(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var body struct {
		FullName *string `json:"full_name,omitempty"`
		Role     *string `json:"role,omitempty"`
		IsActive *bool   `json:"is_active,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	u, err := h.uc.UpdateUser(r.Context(), claims.Role, claims.UserID, id, usecase.UpdateUserInput{
		FullName: body.FullName,
		Role:     body.Role,
		IsActive: body.IsActive,
	})
	if err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, u)
}

// ResetPassword: POST /api/users/{id}/password
// Body: {password: "new"}
func (h *UserHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.uc.ResetPassword(r.Context(), claims.Role, id, body.Password); err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]string{"message": "password updated"})
}

// Delete: DELETE /api/users/{id}
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	if err := h.uc.DeleteUser(r.Context(), claims.Role, claims.UserID, id); err != nil {
		writeUserUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]string{"message": "deleted"})
}

// writeUserUseCaseError memetakan error usecase ke HTTP code yang sesuai.
func writeUserUseCaseError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecase.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, repository.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "user tidak ditemukan")
	case errors.Is(err, usecase.ErrUserExists):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, usecase.ErrInvalidPayload),
		errors.Is(err, usecase.ErrInvalidRole),
		errors.Is(err, usecase.ErrLastSuperadmin),
		errors.Is(err, usecase.ErrCannotSelfDelete):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
