package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AuditLog mencatat siapa melakukan apa dan kapan.
type AuditLog struct {
	ID         uuid.UUID       `json:"id"`
	ActorID    *uuid.UUID      `json:"actor_id,omitempty"`
	ActorName  *string         `json:"actor_name,omitempty"`
	ActorRole  *string         `json:"actor_role,omitempty"`
	Action     string          `json:"action"`
	EntityType *string         `json:"entity_type,omitempty"`
	EntityID   *string         `json:"entity_id,omitempty"`
	Data       json.RawMessage `json:"data"`
	IP         *string         `json:"ip,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}
