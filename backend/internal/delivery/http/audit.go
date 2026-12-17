package http

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/rbac"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// auditActions memberi nama aksi untuk rute tulis. Rute yang tidak ada di
// sini tetap dicatat dengan nama "METHOD pola-rute".
var auditActions = map[string]string{
	"POST /api/contacts/{id}/claim":           "chat.claim",
	"POST /api/contacts/{id}/release":         "chat.release",
	"POST /api/contacts/{id}/assign":          "chat.assign",
	"POST /api/contacts/{id}/tags":            "chat.tag_add",
	"DELETE /api/contacts/{id}/tags/{tag_id}": "chat.tag_remove",
	"POST /api/users":                         "user.create",
	"PATCH /api/users/{id}":                   "user.update",
	"POST /api/users/{id}/password":           "user.password_reset",
	"DELETE /api/users/{id}":                  "user.delete",
	"POST /api/whatsapp/connect":              "whatsapp.connect",
	"POST /api/whatsapp/logout":               "whatsapp.logout",
	"POST /api/tags":                          "tag.create",
	"DELETE /api/tags/{id}":                   "tag.delete",
	"POST /api/templates":                     "template.create",
	"PATCH /api/templates/{id}":               "template.update",
	"DELETE /api/templates/{id}":              "template.delete",
}

// auditSkip: aksi harian yang sudah tercatat di tabel pesan, tidak perlu
// diulang di audit log.
var auditSkip = map[string]bool{
	"POST /api/contacts/{id}/messages": true,
	"POST /api/contacts/{id}/media":    true,
	"POST /api/contacts/{id}/typing":   true,
	"POST /api/contacts/{id}/read-all": true,
	"POST /api/messages/{id}/read":     true,
}

func clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if i := strings.LastIndexByte(ip, ':'); i > 0 && !strings.Contains(ip[i:], "]") {
		ip = ip[:i]
	}
	return ip
}

func actorFrom(r *http.Request) usecase.Actor {
	a := usecase.Actor{IP: clientIP(r)}
	if c, ok := ClaimsFromContext(r.Context()); ok {
		a.ID, a.Name, a.Role = c.UserID, c.Username, c.Role
	}
	return a
}

// AuditTrail mencatat setiap aksi tulis yang berhasil atau ditolak (403),
// dan setiap kali auditor membuka isi chat. Isi body tidak disimpan.
func AuditTrail(a *usecase.Auditor) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			if a == nil {
				return
			}
			rc := chi.RouteContext(r.Context())
			if rc == nil {
				return
			}
			key := r.Method + " " + rc.RoutePattern()
			status := ww.Status()
			actor := actorFrom(r)
			if r.Method == http.MethodGet {
				if key == "GET /api/contacts/{id}/messages" && actor.Role == rbac.Auditor && status < 400 {
					a.Record(r.Context(), actor, "chat.view", "contact", rc.URLParam("id"), nil)
				}
				return
			}
			if auditSkip[key] || (status >= 400 && status != http.StatusForbidden) {
				return
			}
			action, ok := auditActions[key]
			if !ok {
				action = key
			}
			if status == http.StatusForbidden {
				action += ".denied"
			}
			entityType, entityID := "", rc.URLParam("id")
			if entityID != "" {
				switch {
				case strings.HasPrefix(rc.RoutePattern(), "/api/contacts/"):
					entityType = "contact"
				case strings.HasPrefix(rc.RoutePattern(), "/api/users/"):
					entityType = "user"
				default:
					entityType = strings.Split(strings.TrimPrefix(rc.RoutePattern(), "/api/"), "/")[0]
				}
			}
			a.Record(r.Context(), actor, action, entityType, entityID, map[string]any{"status": status})
		})
	}
}

// AuditHandler: GET /api/audit-logs (manager, auditor, admin).
type AuditHandler struct{ a *usecase.Auditor }

func NewAuditHandler(a *usecase.Auditor) *AuditHandler { return &AuditHandler{a: a} }

// List: GET /api/audit-logs?action=chat.&actor_id=&entity_type=&entity_id=&since=&until=&limit=&offset=
// since/until format RFC3339.
func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := repository.AuditListOpts{
		Action:     q.Get("action"),
		EntityType: q.Get("entity_type"),
		EntityID:   q.Get("entity_id"),
	}
	opts.Limit, _ = strconv.Atoi(q.Get("limit"))
	opts.Offset, _ = strconv.Atoi(q.Get("offset"))
	if v := q.Get("actor_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "actor_id bukan UUID")
			return
		}
		opts.ActorID = id
	}
	for _, f := range []struct {
		key string
		dst *time.Time
	}{{"since", &opts.Since}, {"until", &opts.Until}} {
		if v := q.Get(f.key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				writeError(w, http.StatusBadRequest, f.key+" harus RFC3339")
				return
			}
			*f.dst = t
		}
	}
	items, total, err := h.a.List(r.Context(), opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items, "total": total, "limit": opts.Limit, "offset": opts.Offset})
}
