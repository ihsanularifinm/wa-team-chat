package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/usecase"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// GroupHandler menangani endpoint /api/groups/* — CRUD group + manage members.
type GroupHandler struct {
	uc *usecase.GroupUseCase
}

func NewGroupHandler(uc *usecase.GroupUseCase) *GroupHandler {
	return &GroupHandler{uc: uc}
}

// Create: POST /api/groups
//
//	body: { name: string, participants: [phone, ...] }
func (h *GroupHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         string   `json:"name"`
		Participants []string `json:"participants"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	c, err := h.uc.CreateGroup(r.Context(), body.Name, body.Participants)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, c)
}

// FetchInfo: GET /api/groups/{id}/info
//
// Realtime fetch metadata + participant list dari whatsmeow (bukan dari DB
// cache). Dipakai panel info group di FE.
func (h *GroupHandler) FetchInfo(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	info, err := h.uc.FetchInfo(r.Context(), id)
	if err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, info)
}

// EditName: PATCH /api/groups/{id}/name  body: { name }
func (h *GroupHandler) EditName(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := h.uc.EditName(r.Context(), id, body.Name); err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]string{"name": body.Name})
}

// EditTopic: PATCH /api/groups/{id}/topic  body: { topic }
func (h *GroupHandler) EditTopic(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var body struct {
		Topic string `json:"topic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := h.uc.EditTopic(r.Context(), id, body.Topic); err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]string{"topic": body.Topic})
}

// SetPhoto: PATCH /api/groups/{id}/photo
//
// Multipart form-data dengan field `file` berisi image. Empty body untuk hapus.
func (h *GroupHandler) SetPhoto(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := r.ParseMultipartForm(MaxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "parse multipart: "+err.Error())
		return
	}
	var data []byte
	if file, _, ferr := r.FormFile("file"); ferr == nil {
		defer file.Close()
		buf, rerr := io.ReadAll(io.LimitReader(file, MaxUploadBytes))
		if rerr != nil {
			writeError(w, http.StatusBadRequest, "read file: "+rerr.Error())
			return
		}
		data = buf
	}
	if err := h.uc.SetPhoto(r.Context(), id, data); err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]any{"updated": true})
}

// participantAction handler factory — POST /api/groups/{id}/participants/{action}
//
//	body: { phones: [...] }
func (h *GroupHandler) participantAction(action whatsapp.ParticipantAction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}
		var body struct {
			Phones []string `json:"phones"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid body")
			return
		}
		if err := h.uc.UpdateParticipants(r.Context(), id, body.Phones, action); err != nil {
			h.writeUseCaseError(w, err)
			return
		}
		writeOK(w, map[string]any{"action": string(action), "phones": body.Phones})
	}
}

// AddParticipants: POST /api/groups/{id}/participants/add
func (h *GroupHandler) AddParticipants() http.HandlerFunc {
	return h.participantAction(whatsapp.ParticipantActionAdd)
}

// RemoveParticipants: POST /api/groups/{id}/participants/remove
func (h *GroupHandler) RemoveParticipants() http.HandlerFunc {
	return h.participantAction(whatsapp.ParticipantActionRemove)
}

// PromoteParticipants: POST /api/groups/{id}/participants/promote
func (h *GroupHandler) PromoteParticipants() http.HandlerFunc {
	return h.participantAction(whatsapp.ParticipantActionPromote)
}

// DemoteParticipants: POST /api/groups/{id}/participants/demote
func (h *GroupHandler) DemoteParticipants() http.HandlerFunc {
	return h.participantAction(whatsapp.ParticipantActionDemote)
}

// InviteLink: GET /api/groups/{id}/invite-link?reset=true
func (h *GroupHandler) InviteLink(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	reset := r.URL.Query().Get("reset") == "true"
	link, err := h.uc.GetInviteLink(r.Context(), id, reset)
	if err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]any{"link": link, "reset": reset})
}

// JoinViaLink: POST /api/groups/join  body: { code: string }
func (h *GroupHandler) JoinViaLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if body.Code == "" {
		writeError(w, http.StatusBadRequest, "code wajib diisi")
		return
	}
	c, err := h.uc.JoinViaLink(r.Context(), body.Code)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, c)
}

// Leave: DELETE /api/groups/{id}
func (h *GroupHandler) Leave(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := h.uc.LeaveGroup(r.Context(), id); err != nil {
		h.writeUseCaseError(w, err)
		return
	}
	writeOK(w, map[string]any{"left": true})
}

// writeUseCaseError memetakan error usecase ke HTTP status yang sesuai.
func (h *GroupHandler) writeUseCaseError(w http.ResponseWriter, err error) {
	if errors.Is(err, usecase.ErrNotGroup) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}
