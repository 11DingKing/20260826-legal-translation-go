package security

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

type auditCanonical struct {
	ID             string `json:"id"`
	Sequence       int64  `json:"sequence"`
	ActorID        string `json:"actor_id"`
	CaseID         string `json:"case_id"`
	ObjectType     string `json:"object_type"`
	ObjectID       string `json:"object_id"`
	Action         string `json:"action"`
	Result         string `json:"result"`
	RequestID      string `json:"request_id"`
	PreviousDigest string `json:"previous_digest"`
	Details        string `json:"details"`
	CreatedAt      string `json:"created_at"`
}

func SealAudit(event domain.AuditEvent) (domain.AuditEvent, error) {
	if event.ID == "" || event.ObjectType == "" || event.ObjectID == "" || event.Action == "" || event.Result == "" || event.RequestID == "" {
		return domain.AuditEvent{}, fmt.Errorf("seal audit event: %w", domain.ErrInvalid)
	}
	canonical := auditCanonical{
		ID:             event.ID,
		Sequence:       event.Sequence,
		ActorID:        event.ActorID,
		CaseID:         event.CaseID,
		ObjectType:     event.ObjectType,
		ObjectID:       event.ObjectID,
		Action:         event.Action,
		Result:         event.Result,
		RequestID:      event.RequestID,
		PreviousDigest: event.PreviousDigest,
		Details:        event.Details,
		CreatedAt:      event.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("marshal audit event: %w", err)
	}
	event.Digest = ContentDigest(string(raw))
	return event, nil
}

func VerifyAuditChain(events []domain.AuditEvent) error {
	previous := ""
	for i, event := range events {
		if event.Sequence != int64(i+1) {
			return fmt.Errorf("audit event %d sequence mismatch: got %d want %d: %w", i, event.Sequence, i+1, domain.ErrConflict)
		}
		if event.PreviousDigest != previous {
			return fmt.Errorf("audit event %d previous digest mismatch: %w", i, domain.ErrConflict)
		}
		sealed, err := SealAudit(event)
		if err != nil {
			return err
		}
		if sealed.Digest != event.Digest {
			return fmt.Errorf("audit event %d digest mismatch: %w", i, domain.ErrConflict)
		}
		previous = event.Digest
	}
	return nil
}
