package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// AuthHandler menangani endpoint /api/auth/*.
type AuthHandler struct {
	auth *usecase.AuthUseCase
}

// NewAuthHandler membuat instance AuthHandler.
func NewAuthHandler(auth *usecase.AuthUseCase) *AuthHandler {
	return &AuthHandler{auth: auth}
}

// loginRequest adalah payload JSON untuk POST /api/auth/login.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Login: POST /api/auth/login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "payload JSON tidak valid")
		return
	}

	result, err := h.auth.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, usecase.ErrInvalidPayload):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, usecase.ErrInvalidCredentials):
			writeError(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, usecase.ErrUserInactive):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "gagal login")
		}
		return
	}
	writeOK(w, result)
}

// Me: GET /api/auth/me  (butuh JWT)
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	user, err := h.auth.Me(r.Context(), claims)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "user tidak ditemukan")
		return
	}
	writeOK(w, user)
}
