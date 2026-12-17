package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
)

// MaxUploadBytes membatasi ukuran upload media dari agent (32 MiB).
const MaxUploadBytes = 32 << 20

// parseOptionalUUID mengubah pointer string opsional ke pointer UUID.
// Return (nil, nil) untuk input nil/empty.
func parseOptionalUUID(s *string) (*uuid.UUID, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// ChatHandler menangani endpoint /api/contacts/* untuk read-only inbox.
type ChatHandler struct {
	uc *usecase.ChatUseCase
}

func NewChatHandler(uc *usecase.ChatUseCase) *ChatHandler {
	return &ChatHandler{uc: uc}
}

// ListContacts: GET /api/contacts?limit=50&offset=0&filter=mine|unassigned|all&q=text&tags=name1,name2
// Default filter = `all`. `unread_count_for_me` di setiap item dihitung untuk
// agent yang sedang login. `q` matching case-insensitive substring di name,
// push_name, phone, jid. `tags` adalah CSV nama tag (intersect: kontak harus
// punya semua tag yang di-list).
func (h *ChatHandler) ListContacts(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	limit, offset := paginationFromQuery(r)
	filter := parseContactFilter(r.URL.Query().Get("filter"))
	query := r.URL.Query().Get("q")
	tagNames := splitCSV(r.URL.Query().Get("tags"))

	items, total, err := h.uc.ListContacts(r.Context(), claims.UserID, claims.Role, filter, query, tagNames, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  limit,
		"offset": offset,
		"filter": string(filter),
		"q":      query,
		"tags":   tagNames,
	})
}

// splitCSV memecah string CSV jadi slice non-empty trimmed.
func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// AttachTag: POST /api/contacts/{id}/tags
// Body: {"tag_id": "<UUID>"}
func (h *ChatHandler) AttachTag(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	cid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	var body struct {
		TagID string `json:"tag_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	tagID, err := uuid.Parse(body.TagID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "tag_id bukan UUID valid")
		return
	}
	if err := h.uc.AttachTag(r.Context(), cid, tagID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]string{"message": "attached"})
}

// DetachTag: DELETE /api/contacts/{id}/tags/{tag_id}
func (h *ChatHandler) DetachTag(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	cid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	tagID, err := uuid.Parse(chi.URLParam(r, "tag_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid tag id")
		return
	}
	if err := h.uc.DetachTag(r.Context(), cid, tagID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]string{"message": "detached"})
}

// parseContactFilter mengubah query string ke ContactFilter; nilai tak dikenal
// dianggap `all`.
func parseContactFilter(s string) repository.ContactFilter {
	switch s {
	case string(repository.ContactFilterMine):
		return repository.ContactFilterMine
	case string(repository.ContactFilterUnassigned):
		return repository.ContactFilterUnassigned
	default:
		return repository.ContactFilterAll
	}
}

// AssignContact: POST /api/contacts/{id}/assign
// Body: {"agent_id": "<UUID>" | null}
// Admin: assign ke siapa saja. Agent: hanya boleh claim diri sendiri / release.
func (h *ChatHandler) AssignContact(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	var body struct {
		AgentID *string `json:"agent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	targetID, err := parseOptionalUUID(body.AgentID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent_id bukan UUID valid")
		return
	}

	contact, err := h.uc.AssignContact(r.Context(), cid, claims.UserID, claims.Role, targetID)
	if err != nil {
		writeAssignError(w, err)
		return
	}
	writeOK(w, contact)
}

func writeAssignError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrContactNotFound):
		writeError(w, http.StatusNotFound, "contact not found")
	case errors.Is(err, usecase.ErrForbidden):
		writeError(w, http.StatusForbidden, "peran Anda tidak boleh memindahkan chat ini")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// ClaimContact: POST /api/contacts/{id}/claim
// Shorthand untuk "AssignContact ke diri sendiri". Agent boleh tanpa admin.
func (h *ChatHandler) ClaimContact(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	self := claims.UserID
	contact, err := h.uc.AssignContact(r.Context(), cid, claims.UserID, claims.Role, &self)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeOK(w, contact)
}

// ReleaseContact: POST /api/contacts/{id}/release
// Shorthand untuk unassign. Agent hanya bisa release kontak yang sedang dia pegang.
func (h *ChatHandler) ReleaseContact(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	contact, err := h.uc.AssignContact(r.Context(), cid, claims.UserID, claims.Role, nil)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeOK(w, contact)
}

// BusinessProfile: GET /api/contacts/{id}/business-profile
// Fetch profil business account WhatsApp (alamat, email, kategori, jam
// operasional). 200 + null payload kalau bukan business account.
func (h *ChatHandler) BusinessProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	profile, err := h.uc.BusinessProfile(r.Context(), cid)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	// profile bisa nil kalau bukan business account — biarkan FE handle.
	writeOK(w, profile)
}

// ListMessages: GET /api/contacts/{id}/messages?limit=50&offset=0
func (h *ChatHandler) ListMessages(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	if _, err := h.uc.GetContact(r.Context(), cid, claims.UserID); err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	limit, offset := paginationFromQuery(r)
	items, err := h.uc.ListMessages(r.Context(), cid, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"items":  items,
		"limit":  limit,
		"offset": offset,
	})
}

// SendMessage: POST /api/contacts/{id}/messages
// Body: {"text": "halo"} — Task 3 hanya support text. Media reply dibuka di Task 4+.
// Pesan dikirim via whatsmeow lalu disimpan ke DB sebagai outgoing.
func (h *ChatHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	var body struct {
		Text     string  `json:"text"`
		QuotedID *string `json:"quoted_id,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	quotedID, err := parseOptionalUUID(body.QuotedID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "quoted_id bukan UUID valid")
		return
	}

	msg, err := h.uc.SendText(r.Context(), claims.UserID, claims.FullName, claims.Username, cid, body.Text, quotedID)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, msg)
}

// SendMedia: POST /api/contacts/{id}/media
// multipart/form-data dengan field:
//   - "file"    : binary file (image/audio/video/document)
//   - "caption" : optional teks caption (image/video/document)
//
// MIME type ditentukan dari header file (multipart). Filename diambil dari
// FileHeader.Filename (untuk DocumentMessage).
func (h *ChatHandler) SendMedia(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	// Batasi total body size
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes)
	if err := r.ParseMultipartForm(MaxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "file melebihi batas atau form-data invalid")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "field 'file' wajib diisi")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "gagal membaca file")
		return
	}

	mime := header.Header.Get("Content-Type")
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	filename := header.Filename
	caption := r.FormValue("caption")

	var quotedID *uuid.UUID
	if raw := r.FormValue("quoted_id"); raw != "" {
		parsed, perr := uuid.Parse(raw)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "quoted_id bukan UUID valid")
			return
		}
		quotedID = &parsed
	}

	msg, err := h.uc.SendMedia(r.Context(), claims.UserID, claims.FullName, claims.Username, cid, data, mime, filename, caption, quotedID)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, msg)
}

// Typing: POST /api/contacts/{id}/typing
// Body: {"composing": true|false}
// Memberitahukan kontak bahwa agent sedang/berhenti mengetik. Sekaligus
// subscribe ke presence updates kontak (best-effort).
func (h *ChatHandler) Typing(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	var body struct {
		Composing bool `json:"composing"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if err := h.uc.SendTyping(r.Context(), cid, body.Composing); err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]bool{"composing": body.Composing})
}

// MarkContactRead: POST /api/contacts/{id}/read-all
// Tandai SEMUA pesan incoming dari contact ini sebagai sudah dibaca oleh agen
// yang sedang login. Idempotent: pesan yang sudah dibaca tidak duplikasi.
func (h *ChatHandler) MarkContactRead(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	cid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}

	ids, err := h.uc.MarkContactAsRead(r.Context(), cid, claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"marked_count": len(ids),
		"message_ids":  ids,
	})
}

// MarkRead: POST /api/messages/{id}/read
// Menandai message sudah dibaca oleh agen yang sedang login.
func (h *ChatHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}

	idStr := chi.URLParam(r, "id")
	mid, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid message id")
		return
	}

	if err := h.uc.MarkAsRead(r.Context(), mid, claims.UserID); err != nil {
		if errors.Is(err, repository.ErrMessageNotFound) {
			writeError(w, http.StatusNotFound, "message not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]string{"message": "marked as read"})
}

// Pin: POST /api/contacts/{id}/pin
// Body: {"pinned": true|false}
// Sync ke semua device via AppState.
func (h *ChatHandler) Pin(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	cid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	var body struct {
		Pinned bool `json:"pinned"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	c, err := h.uc.SetPin(r.Context(), cid, body.Pinned)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, c)
}

// Mute: POST /api/contacts/{id}/mute
// Body: {"mute_until": "<RFC3339 timestamp>" | null, "forever": bool}
// forever=true override mute_until ke 2099. null/empty = unmute.
func (h *ChatHandler) Mute(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	cid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	var body struct {
		MuteUntil *string `json:"mute_until"`
		Forever   bool    `json:"forever"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var until *time.Time
	if body.Forever {
		t := time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)
		until = &t
	} else if body.MuteUntil != nil && *body.MuteUntil != "" {
		t, err := time.Parse(time.RFC3339, *body.MuteUntil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "mute_until bukan RFC3339 valid")
			return
		}
		until = &t
	}
	c, err := h.uc.SetMute(r.Context(), cid, until)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, c)
}

// Archive: POST /api/contacts/{id}/archive
// Body: {"archived": true|false}
func (h *ChatHandler) Archive(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	cid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid contact id")
		return
	}
	var body struct {
		Archived bool `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	c, err := h.uc.SetArchive(r.Context(), cid, body.Archived)
	if err != nil {
		if errors.Is(err, repository.ErrContactNotFound) {
			writeError(w, http.StatusNotFound, "contact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, c)
}

// React: POST /api/messages/{id}/react
// Body: {"emoji": "❤"}  (emoji kosong = hapus reaksi)
func (h *ChatHandler) React(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	mid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid message id")
		return
	}
	var body struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	saved, err := h.uc.SetReaction(r.Context(), mid, body.Emoji)
	if err != nil {
		if errors.Is(err, repository.ErrMessageNotFound) {
			writeError(w, http.StatusNotFound, "message not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if saved == nil {
		writeOK(w, map[string]any{"deleted": true, "message_id": mid.String()})
		return
	}
	writeOK(w, saved)
}

// Star: POST /api/messages/{id}/star
// Body: {"starred": true|false}
func (h *ChatHandler) Star(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	mid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid message id")
		return
	}
	var body struct {
		Starred bool `json:"starred"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	m, err := h.uc.SetStarred(r.Context(), mid, body.Starred)
	if err != nil {
		if errors.Is(err, repository.ErrMessageNotFound) {
			writeError(w, http.StatusNotFound, "message not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, m)
}

// StarredList: GET /api/messages/starred?limit=100
func (h *ChatHandler) StarredList(w http.ResponseWriter, r *http.Request) {
	if _, ok := ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "missing auth context")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := h.uc.ListStarred(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items})
}

// paginationFromQuery membaca limit & offset dari query string. Default limit=50.
func paginationFromQuery(r *http.Request) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
