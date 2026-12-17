package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// AuthHandler menangani endpoint /api/auth/*.
type AuthHandler struct {
	auth  *usecase.AuthUseCase
	audit *usecase.Auditor
}

// SetAuditor memasang pencatat audit untuk login berhasil/gagal.
func (h *AuthHandler) SetAuditor(a *usecase.Auditor) { h.audit = a }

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
	actor := usecase.Actor{Name: req.Username, IP: clientIP(r)}
	if err != nil {
		if errors.Is(err, usecase.ErrInvalidCredentials) || errors.Is(err, usecase.ErrUserInactive) {
			h.audit.Record(r.Context(), actor, "auth.login_failed", "", "", map[string]string{"reason": err.Error()})
		}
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
	if result.User != nil {
		actor.ID, actor.Name, actor.Role = result.User.ID, result.User.Username, result.User.Role
	}
	h.audit.Record(r.Context(), actor, "auth.login", "", "", nil)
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
