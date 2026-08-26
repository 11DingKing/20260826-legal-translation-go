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

type ReviewManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

type ReviewInput struct {
	Decision domain.ReviewDecision `json:"decision"`
	Notes    string                `json:"notes"`
}

func (s *ReviewManager) Decide(ctx context.Context, principal domain.Principal, versionID string, input ReviewInput, meta RequestMeta) (domain.Review, error) {
	if principal.Role != domain.RoleLegalReviewer && principal.Role != domain.RoleComplianceAdmin {
		return domain.Review{}, domain.ErrForbidden
	}
	version, err := s.repos.Versions.ByID(ctx, versionID)
	if err != nil {
		return domain.Review{}, err
	}
	if version.Status != domain.VersionPendingReview {
		return domain.Review{}, &domain.StateError{Entity: "translation_version", From: string(version.Status), To: string(domain.VersionApproved), Reason: "only pending versions may be reviewed"}
	}
	document, err := s.repos.Documents.ByID(ctx, version.DocumentID)
	if err != nil {
		return domain.Review{}, err
	}
	if document.HeadVersionID != version.ID || document.Status != domain.DocumentReview {
		return domain.Review{}, &domain.ConflictError{Resource: "document head", Reason: "review target is not the current frozen version"}
	}
	caseItem, err := s.access.CheckCase(ctx, principal, document.CaseID, domain.ActionReview, meta.RequestID)
	if err != nil {
		return domain.Review{}, err
	}
	if input.Decision != domain.ReviewApproved && input.Decision != domain.ReviewChangesRequested {
		return domain.Review{}, &domain.FieldError{Field: "decision", Problem: "must be approved or changes_requested"}
	}
	if input.Decision == domain.ReviewChangesRequested && input.Notes == "" {
		return domain.Review{}, &domain.FieldError{Field: "notes", Problem: "required when requesting changes"}
	}
	now := s.clock.Now()
	reviewID, err := security.NewID("rev")
	if err != nil {
		return domain.Review{}, err
	}
	review := domain.Review{ID: reviewID, VersionID: version.ID, ReviewerID: principal.UserID,
		Decision: input.Decision, Notes: input.Notes, CreatedAt: now}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Reviews.With(tx).Create(ctx, review); err != nil {
			return err
		}
		versions := s.repos.Versions.With(tx)
		documents := s.repos.Documents.With(tx)
		cases := s.repos.Cases.With(tx)
		if input.Decision == domain.ReviewChangesRequested {
			if err := versions.UpdateStatus(ctx, version.ID, version.Status, domain.VersionChangesRequested); err != nil {
				return err
			}
			if err := documents.ApplyReviewDecision(ctx, document.ID, document.Version, document.Status,
				domain.DocumentTranslating, version.ID, timestampValue(now)); err != nil {
				return err
			}
			if caseItem.Status == domain.CaseLegalReview {
				if err := cases.UpdateStatus(ctx, caseItem.ID, caseItem.Version, caseItem.Status,
					domain.CaseTranslating, timestampValue(now)); err != nil {
					return err
				}
			}
		} else {
			if err := versions.UpdateStatus(ctx, version.ID, version.Status, domain.VersionApproved); err != nil {
				return err
			}
			if err := documents.ApplyReviewDecision(ctx, document.ID, document.Version, document.Status,
				domain.DocumentApproved, version.ID, timestampValue(now)); err != nil {
				return err
			}
			if err := s.repos.Assignments.With(tx).CompleteForDocument(ctx, document.ID, domain.AssignmentLegalReviewer, now); err != nil {
				return err
			}
			approved, total, err := versions.CountApprovedByCase(ctx, caseItem.ID)
			if err != nil {
				return err
			}
			if total > 0 && approved == total && caseItem.Status == domain.CaseLegalReview {
				if err := cases.UpdateStatus(ctx, caseItem.ID, caseItem.Version, caseItem.Status,
					domain.CaseClientConfirmation, timestampValue(now)); err != nil {
					return err
				}
			}
		}
		_, err := s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: caseItem.ID,
			ObjectType: "review", ObjectID: review.ID, Action: "legal_review_decide", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"version_id": version.ID, "document_id": document.ID,
				"decision": review.Decision, "source_kind": version.SourceKind, "source_label": version.SourceLabel}, At: now})
		return err
	})
	if err != nil {
		return domain.Review{}, fmt.Errorf("record legal review transaction: %w", err)
	}
	return review, nil
}
