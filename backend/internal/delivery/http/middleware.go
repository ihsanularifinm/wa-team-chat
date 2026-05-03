package http

import (
	"context"
	"net/http"
	"strings"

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
//   1. Header `Authorization: Bearer <token>` (prioritas utama), atau
//   2. Query param `?access_token=<token>` (fallback).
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
