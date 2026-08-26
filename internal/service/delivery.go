package service

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type DeliveryManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

type ConfirmDeliveryInput struct {
	VersionID  string `json:"version_id"`
	AcceptedBy string `json:"accepted_by"`
}

func (s *DeliveryManager) Confirm(ctx context.Context, principal domain.Principal, caseID string, input ConfirmDeliveryInput, meta RequestMeta) (domain.ClientReceipt, error) {
	caseItem, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionClientConfirm, meta.RequestID)
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	if caseItem.Status != domain.CaseClientConfirmation {
		return domain.ClientReceipt{}, &domain.StateError{Entity: "case", From: string(caseItem.Status), To: string(domain.CaseDelivered), Reason: "all current document versions must pass legal review"}
	}
	version, err := s.repos.Versions.ByID(ctx, input.VersionID)
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	document, err := s.repos.Documents.ByID(ctx, version.DocumentID)
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	if document.CaseID != caseID || document.HeadVersionID != version.ID || version.Status != domain.VersionApproved {
		return domain.ClientReceipt{}, &domain.ConflictError{Resource: "delivery version", Reason: "must be an approved current version in the case"}
	}
	if input.AcceptedBy == "" {
		return domain.ClientReceipt{}, &domain.FieldError{Field: "accepted_by", Problem: "required"}
	}
	now := s.clock.Now()
	receiptID, err := security.NewID("rcp")
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	receipt := domain.ClientReceipt{ID: receiptID, CaseID: caseID, VersionID: version.ID,
		AcceptedBy: input.AcceptedBy, ReceiptDigest: security.ContentDigest(caseID, version.ID, input.AcceptedBy, timestampValue(now)),
		AcceptedAt: now, CreatedBy: principal.UserID}
	documents, err := s.repos.Delivery.StageArtifacts(ctx, caseID, timestampValue(now))
	if err != nil {
		return domain.ClientReceipt{}, fmt.Errorf("stage delivery artifacts: %w", err)
	}
	allDocuments, err := s.repos.Documents.ListByCase(ctx, caseID)
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	if int64(len(allDocuments)) != documents {
		return domain.ClientReceipt{}, &domain.ConflictError{Resource: "delivery", Reason: "not every document was approved at confirmation time"}
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		delivery := s.repos.Delivery.With(tx)
		if err := delivery.CreateReceipt(ctx, receipt); err != nil {
			return err
		}
		if err := s.repos.Cases.With(tx).UpdateStatus(ctx, caseID, caseItem.Version, caseItem.Status,
			domain.CaseDelivered, timestampValue(now)); err != nil {
			return err
		}
		if _, err := s.repos.Jobs.With(tx).CancelByObject(ctx, "deadline_escalation", caseID, now); err != nil {
			return err
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: caseID,
			ObjectType: "client_receipt", ObjectID: receipt.ID, Action: "client_confirm", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"accepted_by": receipt.AcceptedBy,
				"receipt_digest": receipt.ReceiptDigest, "documents_delivered": documents}, At: now})
		return err
	})
	if err != nil {
		return domain.ClientReceipt{}, fmt.Errorf("confirm delivery transaction: %w", err)
	}
	return receipt, nil
}
