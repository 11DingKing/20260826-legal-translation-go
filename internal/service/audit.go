package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type AuditWriter struct{}

type AuditInput struct {
	ActorID    string
	CaseID     string
	ObjectType string
	ObjectID   string
	Action     string
	Result     string
	RequestID  string
	Details    any
	At         time.Time
}

func (a *AuditWriter) Append(ctx context.Context, q storage.Querier, input AuditInput) (domain.AuditEvent, error) {
	repo := repository.NewAudits(q)
	previous, err := repo.LastDigest(ctx, input.CaseID)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	sequence, err := repo.NextSequence(ctx, input.CaseID)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	details, err := json.Marshal(input.Details)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("marshal audit details: %w", err)
	}
	id, err := security.NewID("aud")
	if err != nil {
		return domain.AuditEvent{}, err
	}
	event := domain.AuditEvent{
		ID:             id,
		Sequence:       sequence,
		ActorID:        input.ActorID,
		CaseID:         input.CaseID,
		ObjectType:     input.ObjectType,
		ObjectID:       input.ObjectID,
		Action:         input.Action,
		Result:         input.Result,
		RequestID:      input.RequestID,
		PreviousDigest: previous,
		Details:        string(details),
		CreatedAt:      input.At.UTC(),
	}
	event, err = security.SealAudit(event)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	if err := repo.Append(ctx, event); err != nil {
		return domain.AuditEvent{}, err
	}
	return event, nil
}
