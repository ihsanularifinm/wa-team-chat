package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"

	"github.com/zs/wa-team-chat/backend/internal/rbac"
	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

// ctxKey adalah type unik untuk key di context.
type ctxKey string

const claimsCtxKey ctxKey = "jwtClaims"

// ClaimsFromContext mengambil JWT claims dari context request.
func ClaimsFromContext(ctx context.Context) (*jwt.Claims, bool) {
	c, ok := ctx.Value(claimsCtxKey).(*jwt.Claims)
	return c, ok
}

// JWTAuth middleware: memvalidasi token JWT dari:
//  1. Header `Authorization: Bearer <token>` (prioritas utama), atau
//  2. Query param `?access_token=<token>` (fallback).
//
// Query fallback diperlukan untuk resource yang di-load browser langsung
// via tag <img>/<video>/<audio>/<a> (tidak ada cara attach custom header).
// Resource JSON yang di-fetch pakai `fetch()` tetap dianjurkan pakai header
// — query token lebih mudah bocor via referrer/access log.
//
// Bila valid, menyimpan claims ke context.
func JWTAuth(jwtMgr *jwt.Manager) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractBearerToken(r.Header.Get("Authorization"))
			if token == "" {
				token = strings.TrimSpace(r.URL.Query().Get("access_token"))
			}
			if token == "" {
				writeError(w, http.StatusUnauthorized, "missing Authorization header or access_token query")
				return
			}

			claims, err := jwtMgr.Parse(token)
			if err != nil {
				writeError(w, http.StatusUnauthorized, err.Error())
				return
			}

			ctx := context.WithValue(r.Context(), claimsCtxKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// extractBearerToken mem-parse header Authorization.
// Mengembalikan "" kalau header kosong atau format salah.
func extractBearerToken(authHeader string) string {
	if authHeader == "" {
		return ""
	}
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// RequireAdmin meneruskan request kalau claims.Role admin ATAU superadmin.
// Wajib di-pasang SETELAH JWTAuth.
//
// Catatan: policy fine-grained (mis. admin tidak boleh hapus superadmin)
// diatur di layer usecase, bukan di middleware ini.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing auth context")
			return
		}
		if claims.Role != "admin" && claims.Role != "superadmin" {
			writeError(w, http.StatusForbidden, "admin role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireSuperAdmin lebih ketat: hanya superadmin yang boleh.
// Dipakai untuk operasi paling sensitif (mis. promote ke superadmin).
func RequireSuperAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing auth context")
			return
		}
		if claims.Role != "superadmin" {
			writeError(w, http.StatusForbidden, "superadmin role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePerm meneruskan request bila peran punya izin p. Pasang setelah JWTAuth.
func RequirePerm(p rbac.Perm) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := ClaimsFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, "missing auth context")
				return
			}
			if !rbac.Can(claims.Role, p) {
				writeError(w, http.StatusForbidden, "akses ditolak")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ReadOnlyGuard menolak semua aksi tulis (selain GET/HEAD) dari peran yang
// hanya boleh membaca (QA, auditor). Pasang setelah JWTAuth.
func ReadOnlyGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		if ok && rbac.ReadOnly(claims.Role) && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusForbidden, "peran ini hanya boleh membaca")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ContactAccess memeriksa hak atas chat {id} di URL. reply=true untuk rute
// yang mengirim sesuatu ke pelanggan (pesan, media, mengetik).
func ContactAccess(uc *usecase.ChatUseCase, reply bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := ClaimsFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, "missing auth context")
				return
			}
			cid, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid contact id")
				return
			}
			if _, err := uc.CheckAccess(r.Context(), cid, claims.UserID, claims.Role, reply); err != nil {
				switch {
				case errors.Is(err, repository.ErrContactNotFound), errors.Is(err, usecase.ErrChatHidden):
					writeError(w, http.StatusNotFound, "contact not found")
				case errors.Is(err, usecase.ErrForbidden):
					writeError(w, http.StatusForbidden, "tidak boleh membalas chat ini; ambil alih dulu atau minta lead menugaskan")
				default:
					writeError(w, http.StatusInternalServerError, err.Error())
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
