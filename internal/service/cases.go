package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type CaseManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

type DocumentInput struct {
	Name           string                 `json:"name"`
	Classification domain.Confidentiality `json:"classification"`
	SourceChecksum string                 `json:"source_checksum"`
}

type CreateCaseInput struct {
	ClientReference      string                 `json:"client_reference"`
	Title                string                 `json:"title"`
	SourceLanguage       string                 `json:"source_language"`
	TargetLanguage       string                 `json:"target_language"`
	JurisdictionTimezone string                 `json:"jurisdiction_timezone"`
	Confidentiality      domain.Confidentiality `json:"confidentiality"`
	DeadlineAt           time.Time              `json:"deadline_at"`
	ChangeWindowEndsAt   time.Time              `json:"change_window_ends_at"`
	Documents            []DocumentInput        `json:"documents"`
}

type CreatedCase struct {
	Case      domain.Case       `json:"case"`
	Documents []domain.Document `json:"documents"`
	Replayed  bool              `json:"replayed"`
}

func (s *CaseManager) Create(ctx context.Context, principal domain.Principal, input CreateCaseInput, meta RequestMeta) (CreatedCase, error) {
	if !domain.RoleAllows(principal.Role, domain.ActionCaseCreate) {
		return CreatedCase{}, domain.ErrForbidden
	}
	if domain.RoleClearance(principal.Role).Rank() < input.Confidentiality.Rank() {
		return CreatedCase{}, domain.ErrForbidden
	}
	if meta.IdempotencyKey == "" {
		return CreatedCase{}, &domain.FieldError{Field: "Idempotency-Key", Problem: "required"}
	}
	if len(input.Documents) == 0 || len(input.Documents) > 100 {
		return CreatedCase{}, &domain.FieldError{Field: "documents", Problem: "must contain between 1 and 100 documents"}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return CreatedCase{}, fmt.Errorf("encode case request: %w", err)
	}
	now := s.clock.Now()
	caseID, err := security.NewID("cas")
	if err != nil {
		return CreatedCase{}, err
	}
	item := domain.Case{ID: caseID, ClientReference: input.ClientReference, Title: input.Title,
		SourceLanguage: input.SourceLanguage, TargetLanguage: input.TargetLanguage,
		JurisdictionTimezone: input.JurisdictionTimezone, Confidentiality: input.Confidentiality,
		Status: domain.CaseAccepted, DeadlineAt: input.DeadlineAt.UTC(), ChangeWindowEndsAt: input.ChangeWindowEndsAt.UTC(),
		CoordinatorID: principal.UserID, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := item.Validate(now); err != nil {
		return CreatedCase{}, err
	}
	documents := make([]domain.Document, 0, len(input.Documents))
	seenNames := make(map[string]struct{}, len(input.Documents))
	for _, documentInput := range input.Documents {
		if documentInput.Name == "" || documentInput.SourceChecksum == "" || !documentInput.Classification.Valid() {
			return CreatedCase{}, &domain.FieldError{Field: "documents", Problem: "each document requires name, checksum and valid classification"}
		}
		if documentInput.Classification.Rank() > input.Confidentiality.Rank() {
			return CreatedCase{}, &domain.FieldError{Field: "documents.classification", Problem: "cannot exceed case confidentiality"}
		}
		if _, duplicate := seenNames[documentInput.Name]; duplicate {
			return CreatedCase{}, &domain.FieldError{Field: "documents.name", Problem: "must be unique within request"}
		}
		seenNames[documentInput.Name] = struct{}{}
		documentID, err := security.NewID("doc")
		if err != nil {
			return CreatedCase{}, err
		}
		documents = append(documents, domain.Document{ID: documentID, CaseID: caseID, Name: documentInput.Name,
			Classification: documentInput.Classification, Status: domain.DocumentPending, SourceChecksum: documentInput.SourceChecksum,
			Version: 1, CreatedAt: now, UpdatedAt: now})
	}
	replayed := false
	replayID := ""
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		idempotency := s.repos.Idempotency.With(tx)
		created, existing, err := idempotency.Reserve(ctx, repository.IdempotencyRecord{Scope: principal.UserID,
			Key: meta.IdempotencyKey, Method: meta.Method, Path: meta.Path, RequestHash: security.ContentDigest(string(raw)),
			ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now})
		if err != nil {
			return err
		}
		if !created {
			if existing.ResourceID == "" {
				return &domain.ConflictError{Resource: "idempotency key", Reason: "original request is still in progress"}
			}
			replayed, replayID = true, existing.ResourceID
			return nil
		}
		if err := s.repos.Cases.With(tx).Create(ctx, item); err != nil {
			return err
		}
		if err := s.repos.Cases.With(tx).AddMember(ctx, item.ID, principal.UserID, principal.Role, principal.UserID, timestampValue(now), nil); err != nil {
			return err
		}
		for _, document := range documents {
			if err := s.repos.Documents.With(tx).Create(ctx, document); err != nil {
				return err
			}
		}
		jobID, err := security.NewID("job")
		if err != nil {
			return err
		}
		jobPayload, _ := json.Marshal(map[string]string{"case_id": item.ID, "deadline_at": timestampValue(item.DeadlineAt)})
		if err := s.repos.Jobs.With(tx).Enqueue(ctx, domain.Job{ID: jobID, Kind: "deadline_escalation", ObjectID: item.ID,
			Payload: string(jobPayload), Status: domain.JobPending, MaxAttempts: 5, RunAfter: item.DeadlineAt,
			CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if _, err := s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: item.ID,
			ObjectType: "case", ObjectID: item.ID, Action: "case_accept", Result: "success", RequestID: meta.RequestID,
			Details: map[string]any{"client_reference": item.ClientReference, "documents": len(documents), "confidentiality": item.Confidentiality}, At: now}); err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]string{"case_id": item.ID})
		return idempotency.Complete(ctx, principal.UserID, meta.IdempotencyKey, meta.Method, meta.Path, 201, body, item.ID)
	})
	if err != nil {
		return CreatedCase{}, fmt.Errorf("create case transaction: %w", err)
	}
	if replayed {
		stored, err := s.repos.Cases.ByID(ctx, replayID)
		if err != nil {
			return CreatedCase{}, fmt.Errorf("read replayed case: %w", err)
		}
		storedDocs, err := s.repos.Documents.ListByCase(ctx, replayID)
		if err != nil {
			return CreatedCase{}, err
		}
		return CreatedCase{Case: stored, Documents: storedDocs, Replayed: true}, nil
	}
	return CreatedCase{Case: item, Documents: documents}, nil
}

func (s *CaseManager) Withdraw(ctx context.Context, principal domain.Principal, caseID string, expectedVersion int64, reason string, meta RequestMeta) (domain.Case, error) {
	item, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionCaseAssign, meta.RequestID)
	if err != nil {
		return domain.Case{}, err
	}
	now := s.clock.Now()
	if !item.CanChange(now) {
		return domain.Case{}, &domain.StateError{Entity: "case", From: string(item.Status), To: string(domain.CaseWithdrawn), Reason: "change window is closed"}
	}
	if reason == "" {
		return domain.Case{}, &domain.FieldError{Field: "reason", Problem: "required"}
	}
	if expectedVersion != item.Version {
		return domain.Case{}, domain.ErrVersionConflict
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		cases := s.repos.Cases.With(tx)
		if err := cases.UpdateStatus(ctx, item.ID, item.Version, item.Status, domain.CaseWithdrawn, timestampValue(now)); err != nil {
			return err
		}
		cancelled, err := s.repos.Assignments.With(tx).CancelByCase(ctx, item.ID, now)
		if err != nil {
			return err
		}
		withdrawn, err := s.repos.Documents.With(tx).WithdrawByCase(ctx, item.ID, timestampValue(now))
		if err != nil {
			return err
		}
		if _, err := s.repos.Jobs.With(tx).CancelByObject(ctx, "deadline_escalation", item.ID, now); err != nil {
			return err
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: item.ID, ObjectType: "case",
			ObjectID: item.ID, Action: "case_withdraw", Result: "success", RequestID: meta.RequestID,
			Details: map[string]any{"reason": reason, "assignments_cancelled": cancelled, "documents_withdrawn": withdrawn}, At: now})
		return err
	})
	if err != nil {
		return domain.Case{}, fmt.Errorf("withdraw case transaction: %w", err)
	}
	item.Status = domain.CaseWithdrawn
	item.Version++
	item.UpdatedAt = now
	return item, nil
}

func timestampValue(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }
