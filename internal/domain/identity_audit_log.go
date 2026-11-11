package domain

import (
	"encoding/json"
	"time"
)

type IdentityAuditLog struct {
	ID           string
	ActorUserID  *string
	TargetUserID *string
	EntityType   string
	EntityID     *string
	Action       string
	OldValues    json.RawMessage
	NewValues    json.RawMessage
	Reason       *string
	CreatedAt    time.Time
}
