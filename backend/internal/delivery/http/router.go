package http

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/zs/wa-team-chat/backend/internal/rbac"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

// RouterDeps adalah dependency injection bundle untuk membangun router.
type RouterDeps struct {
	AuthHandler     *AuthHandler
	WhatsAppHandler *WhatsAppHandler
	ChatHandler     *ChatHandler
	TagHandler      *TagHandler
	MediaHandler    *MediaHandler
	WSHandler       *WSHandler
	UserHandler     *UserHandler
	AdminHandler    *AdminHandler
	GroupHandler    *GroupHandler
	StatusHandler     *StatusHandler
	TemplateHandler   *TemplateHandler
	NewsletterHandler *NewsletterHandler
	RouteHandler      *RouteHandler
	AuditHandler      *AuditHandler
	ChatUC            *usecase.ChatUseCase
	Auditor           *usecase.Auditor
	JWTManager      *jwt.Manager
	CORSOrigins     []string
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

		// WebSocket: auth via query param `?token=<jwt>` (browser tidak support custom header).
		// JWTAuth middleware tidak dipasang di sini — token divalidasi di dalam handler.
		api.Get("/ws", deps.WSHandler.Upgrade)

		// Semua route di bawah perlu JWT (Authorization: Bearer <token>).
		api.Group(func(p chi.Router) {
			p.Use(JWTAuth(deps.JWTManager))
			// Audit dulu supaya penolakan oleh ReadOnlyGuard ikut tercatat.
			p.Use(AuditTrail(deps.Auditor))
			p.Use(ReadOnlyGuard)

			// ----- WhatsApp session management -----
			p.Route("/whatsapp", func(wr chi.Router) {
				// /status boleh agen juga (untuk indicator connected/disconnected)
				wr.Get("/status", deps.WhatsAppHandler.Status)

				// Operasi sensitive — admin only
				wr.Group(func(ar chi.Router) {
					ar.Use(RequireAdmin)
					ar.Post("/connect", deps.WhatsAppHandler.Connect)
					ar.Get("/qr", deps.WhatsAppHandler.QR)
					ar.Post("/logout", deps.WhatsAppHandler.Logout)
				})
			})

			// ----- Inbox (contact + messages) -----
			p.Get("/contacts", deps.ChatHandler.ListContacts)
			// Akses per chat: L1 hanya chat di antrean dan miliknya; membalas
			// chat antrean otomatis mengambilnya (lihat internal/rbac).
			see := ContactAccess(deps.ChatUC, false)
			reply := ContactAccess(deps.ChatUC, true)
			p.With(see).Get("/contacts/{id}/messages", deps.ChatHandler.ListMessages)
			p.With(see).Get("/contacts/{id}/business-profile", deps.ChatHandler.BusinessProfile)
			p.With(reply).Post("/contacts/{id}/messages", deps.ChatHandler.SendMessage)
			p.With(reply).Post("/contacts/{id}/media", deps.ChatHandler.SendMedia)
			p.With(reply).Post("/contacts/{id}/typing", deps.ChatHandler.Typing)
			p.With(see).Post("/contacts/{id}/read-all", deps.ChatHandler.MarkContactRead)
			p.With(see).Post("/contacts/{id}/claim", deps.ChatHandler.ClaimContact)
			p.With(see).Post("/contacts/{id}/release", deps.ChatHandler.ReleaseContact)
			p.With(see).Post("/contacts/{id}/assign", deps.ChatHandler.AssignContact)
			p.With(see).Post("/contacts/{id}/tags", deps.ChatHandler.AttachTag)
			p.With(see).Delete("/contacts/{id}/tags/{tag_id}", deps.ChatHandler.DetachTag)
			p.With(see).Post("/contacts/{id}/pin", deps.ChatHandler.Pin)
			p.With(see).Post("/contacts/{id}/mute", deps.ChatHandler.Mute)
			p.With(see).Post("/contacts/{id}/archive", deps.ChatHandler.Archive)

			if deps.AuditHandler != nil {
				p.With(RequirePerm(rbac.ViewAuditLog)).Get("/audit-logs", deps.AuditHandler.List)
			}
			p.Post("/messages/{id}/read", deps.ChatHandler.MarkRead)
			p.Post("/messages/{id}/star", deps.ChatHandler.Star)
			p.Post("/messages/{id}/react", deps.ChatHandler.React)
			p.Get("/messages/starred", deps.ChatHandler.StarredList)

			// ----- Group management -----
			if deps.GroupHandler != nil {
				p.Post("/groups", deps.GroupHandler.Create)
				p.Post("/groups/join", deps.GroupHandler.JoinViaLink)
				p.Get("/groups/{id}/info", deps.GroupHandler.FetchInfo)
				p.Patch("/groups/{id}/name", deps.GroupHandler.EditName)
				p.Patch("/groups/{id}/topic", deps.GroupHandler.EditTopic)
				p.Patch("/groups/{id}/photo", deps.GroupHandler.SetPhoto)
				p.Get("/groups/{id}/invite-link", deps.GroupHandler.InviteLink)
				p.Post("/groups/{id}/participants/add", deps.GroupHandler.AddParticipants())
				p.Post("/groups/{id}/participants/remove", deps.GroupHandler.RemoveParticipants())
				p.Post("/groups/{id}/participants/promote", deps.GroupHandler.PromoteParticipants())
				p.Post("/groups/{id}/participants/demote", deps.GroupHandler.DemoteParticipants())
				p.Delete("/groups/{id}", deps.GroupHandler.Leave)
			}

			// ----- Status (stories 24h) -----
			if deps.StatusHandler != nil {
				p.Get("/statuses", deps.StatusHandler.List)
				p.Get("/statuses/mine", deps.StatusHandler.ListMine)
				p.Post("/statuses", deps.StatusHandler.Post)
			}

			// ----- Templates (quick reply shortcuts) -----
			if deps.TemplateHandler != nil {
				p.Get("/templates", deps.TemplateHandler.List)
				p.Post("/templates", deps.TemplateHandler.Create)
				p.Patch("/templates/{id}", deps.TemplateHandler.Update)
				p.Delete("/templates/{id}", deps.TemplateHandler.Delete)
			}

			// ----- Newsletter / Channels -----
			if deps.NewsletterHandler != nil {
				p.Get("/newsletters", deps.NewsletterHandler.List)
				p.Post("/newsletters/preview", deps.NewsletterHandler.Preview)
				p.Post("/newsletters/follow", deps.NewsletterHandler.Follow)
				p.Delete("/newsletters/{jid}", deps.NewsletterHandler.Unfollow)
			}

			// ----- Tags (CRUD) -----
			p.Get("/tags", deps.TagHandler.List)
			p.Group(func(ar chi.Router) {
				ar.Use(RequireAdmin)
				ar.Post("/tags", deps.TagHandler.Create)
				ar.Delete("/tags/{id}", deps.TagHandler.Delete)
			})

			// ----- Users management (admin + superadmin) -----
			// Policy fine-grained (admin tidak boleh sentuh superadmin) di
			// usecase. Middleware cuma cek admin/superadmin.
			p.Group(func(ar chi.Router) {
				ar.Use(RequireAdmin)
				ar.Get("/users", deps.UserHandler.List)
				ar.Post("/users", deps.UserHandler.Create)
				ar.Get("/users/{id}", deps.UserHandler.Get)
				ar.Patch("/users/{id}", deps.UserHandler.Update)
				ar.Post("/users/{id}/password", deps.UserHandler.ResetPassword)
				ar.Delete("/users/{id}", deps.UserHandler.Delete)

				// Dashboard stats — gabungan metric dari beberapa repo.
				ar.Get("/admin/stats", deps.AdminHandler.Stats)

				// Aturan rute grup untuk API kompatibel WAHA.
				if deps.RouteHandler != nil {
					ar.Get("/route-rules", deps.RouteHandler.List)
					ar.Post("/route-rules", deps.RouteHandler.Create)
					ar.Get("/route-rules/groups", deps.RouteHandler.Groups)
					ar.Get("/route-rules/logs", deps.RouteHandler.Logs)
					ar.Patch("/route-rules/{id}", deps.RouteHandler.Update)
					ar.Delete("/route-rules/{id}", deps.RouteHandler.Delete)
				}
			})

			// ----- Media file (auth required) -----
			p.Get("/media/*", deps.MediaHandler.Serve)
		})
	})

	return r
}
