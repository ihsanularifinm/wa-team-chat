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

// JWTAuth middleware: memvalidasi header Authorization: Bearer <token>.
// Bila valid, menyimpan claims ke context.
func JWTAuth(jwtMgr *jwt.Manager) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				writeError(w, http.StatusUnauthorized, "missing Authorization header")
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
				writeError(w, http.StatusUnauthorized, "format Authorization harus: Bearer <token>")
				return
			}

			claims, err := jwtMgr.Parse(parts[1])
			if err != nil {
				writeError(w, http.StatusUnauthorized, err.Error())
				return
			}

			ctx := context.WithValue(r.Context(), claimsCtxKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireAdmin meneruskan request hanya kalau claims.Role == "admin".
// Wajib di-pasang SETELAH JWTAuth.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing auth context")
			return
		}
		if claims.Role != "admin" {
			writeError(w, http.StatusForbidden, "admin role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}
