package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type RetentionManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

func (s *RetentionManager) Archive(ctx context.Context, principal domain.Principal, caseID string, retentionUntil time.Time, expectedVersion int64, meta RequestMeta) (domain.Case, error) {
	item, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionArchive, meta.RequestID)
	if err != nil {
		return domain.Case{}, err
	}
	if item.Status != domain.CaseDelivered {
		return domain.Case{}, &domain.StateError{Entity: "case", From: string(item.Status), To: string(domain.CaseArchived), Reason: "client receipt must exist before archival"}
	}
	if expectedVersion != item.Version {
		return domain.Case{}, domain.ErrVersionConflict
	}
	now := s.clock.Now()
	if !retentionUntil.After(now) {
		return domain.Case{}, &domain.FieldError{Field: "retention_until", Problem: "must be in the future"}
	}
	if _, err := s.repos.Delivery.ReceiptByCase(ctx, caseID); err != nil {
		return domain.Case{}, &domain.ConflictError{Resource: "archive", Reason: "client receipt is missing"}
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Cases.With(tx).Archive(ctx, item.ID, item.Version, retentionUntil.UTC(), timestampValue(now)); err != nil {
			return err
		}
		jobID, err := security.NewID("job")
		if err != nil {
			return err
		}
		if err := s.repos.Jobs.With(tx).Enqueue(ctx, domain.Job{ID: jobID, Kind: "retention_due", ObjectID: item.ID,
			Payload: fmt.Sprintf(`{"case_id":%q}`, item.ID), Status: domain.JobPending, MaxAttempts: 5,
			RunAfter: retentionUntil.UTC(), CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: item.ID,
			ObjectType: "case", ObjectID: item.ID, Action: "case_archive", Result: "success", RequestID: meta.RequestID,
			Details: map[string]any{"retention_until": retentionUntil.UTC()}, At: now})
		return err
	})
	if err != nil {
		return domain.Case{}, fmt.Errorf("archive case transaction: %w", err)
	}
	item.Status = domain.CaseArchived
	item.RetentionUntil = ptrTime(retentionUntil.UTC())
	item.Version++
	item.UpdatedAt = now
	return item, nil
}

type DestroyInput struct {
	ExpectedVersion int64  `json:"expected_version"`
	ApprovalRef     string `json:"approval_ref"`
	Details         string `json:"details"`
}

func (s *RetentionManager) Destroy(ctx context.Context, principal domain.Principal, caseID string, input DestroyInput, meta RequestMeta) (domain.DestructionCertificate, error) {
	if principal.Role != domain.RoleComplianceAdmin {
		return domain.DestructionCertificate{}, domain.ErrForbidden
	}
	item, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionDestroy, meta.RequestID)
	if err != nil {
		return domain.DestructionCertificate{}, err
	}
	if item.Status != domain.CaseArchived || item.RetentionUntil == nil {
		return domain.DestructionCertificate{}, &domain.StateError{Entity: "case", From: string(item.Status), To: string(domain.CaseDestroyed), Reason: "case must be archived with a retention deadline"}
	}
	now := s.clock.Now()
	if now.Before(*item.RetentionUntil) {
		return domain.DestructionCertificate{}, &domain.StateError{Entity: "case", From: string(item.Status), To: string(domain.CaseDestroyed), Reason: "retention period has not elapsed"}
	}
	if input.ExpectedVersion != item.Version {
		return domain.DestructionCertificate{}, domain.ErrVersionConflict
	}
	if input.ApprovalRef == "" || input.Details == "" {
		return domain.DestructionCertificate{}, &domain.FieldError{Field: "approval_ref", Problem: "approval reference and details are required"}
	}
	id, err := security.NewID("dst")
	if err != nil {
		return domain.DestructionCertificate{}, err
	}
	certificate := domain.DestructionCertificate{ID: id, CaseID: caseID, ApprovedBy: principal.UserID,
		CertificateDigest: security.ContentDigest(caseID, input.ApprovalRef, input.Details, timestampValue(now)),
		DestroyedAt:       now, Details: input.Details}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Delivery.With(tx).CreateDestructionCertificate(ctx, certificate); err != nil {
			return err
		}
		if err := s.repos.Cases.With(tx).UpdateStatus(ctx, item.ID, item.Version, item.Status,
			domain.CaseDestroyed, timestampValue(now)); err != nil {
			return err
		}
		if _, err := s.repos.Jobs.With(tx).CancelByObject(ctx, "retention_due", item.ID, now); err != nil {
			return err
		}
		if _, err := s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: item.ID,
			ObjectType: "destruction_certificate", ObjectID: certificate.ID, Action: "case_destroy", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"approval_ref": input.ApprovalRef,
				"certificate_digest": certificate.CertificateDigest}, At: now}); err != nil {
			return err
		}
		// Irreversible artifact cleanup runs last, only after the certificate, status transition,
		// job cancellation and audit trail have all succeeded within the same transaction. Any
		// earlier failure rolls the whole transaction back so receipts, documents and versions survive.
		return s.repos.Delivery.With(tx).PurgeCaseArtifacts(ctx, caseID)
	})
	if err != nil {
		return domain.DestructionCertificate{}, fmt.Errorf("destroy case transaction: %w", err)
	}
	return certificate, nil
}

func ptrTime(value time.Time) *time.Time { return &value }
