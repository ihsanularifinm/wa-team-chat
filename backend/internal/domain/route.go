package domain

import (
	"time"

	"github.com/google/uuid"
)

// RouteRule adalah aturan rute kiriman API ke grup (lihat migrasi 014).
type RouteRule struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"` // redirect | copy
	MatchPhone   *string    `json:"match_phone,omitempty"`
	MatchText    *string    `json:"match_text,omitempty"`
	TargetJID    string     `json:"target_jid"`
	TargetName   *string    `json:"target_name,omitempty"` // nama grup dari tabel contacts
	MaskPersonal bool       `json:"mask_personal"`
	IsActive     bool       `json:"is_active"`
	Note         *string    `json:"note,omitempty"`
	CreatedBy    *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// RouteLog mencatat satu pesan yang dialihkan atau disalin.
type RouteLog struct {
	ID          uuid.UUID  `json:"id"`
	RuleID      *uuid.UUID `json:"rule_id,omitempty"`
	RuleName    string     `json:"rule_name"`
	Action      string     `json:"action"` // redirect | copy
	OriginalJID string     `json:"original_jid"`
	TargetJID   string     `json:"target_jid"`
	WAMessageID *string    `json:"wa_message_id,omitempty"`
	Status      string     `json:"status"` // sent | failed
	Error       *string    `json:"error,omitempty"`
	Masked      bool       `json:"masked"`
	CreatedAt   time.Time  `json:"created_at"`
}
