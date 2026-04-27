package http

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

// RouterDeps adalah dependency injection bundle untuk membangun router.
type RouterDeps struct {
	AuthHandler *AuthHandler
	JWTManager  *jwt.Manager
	CORSOrigins []string
}

// NewRouter merangkai seluruh route dan middleware.
func NewRouter(deps RouterDeps) http.Handler {
	r := chi.NewRouter()

	// Built-in middlewares
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   deps.CORSOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Requested-With"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Health check (tanpa auth)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeOK(w, map[string]string{"status": "ok"})
	})

	r.Route("/api", func(api chi.Router) {
		// Public auth routes
		api.Route("/auth", func(a chi.Router) {
			a.Post("/login", deps.AuthHandler.Login)

			// Protected
			a.Group(func(p chi.Router) {
				p.Use(JWTAuth(deps.JWTManager))
				p.Get("/me", deps.AuthHandler.Me)
			})
		})

		// Placeholder untuk Task 2 & 3:
		// api.Route("/whatsapp", ...)  ->  QR & session
		// api.Route("/chats",   ...)   ->  chat list / messages
		// api.Get("/ws",        ...)   ->  WebSocket upgrade
	})

	return r
}
