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

type TranslationManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

type SubmitVersionInput struct {
	Content              string            `json:"content"`
	SourceKind           domain.SourceKind `json:"source_kind"`
	SourceLabel          string            `json:"source_label"`
	ExpectedDocumentHead string            `json:"expected_document_head"`
	ExpectedDocumentVer  int64             `json:"expected_document_version"`
}

func (s *TranslationManager) Submit(ctx context.Context, principal domain.Principal, documentID string, input SubmitVersionInput, meta RequestMeta) (domain.TranslationVersion, error) {
	if principal.Role != domain.RoleTranslator && principal.Role != domain.RoleComplianceAdmin {
		return domain.TranslationVersion{}, domain.ErrForbidden
	}
	document, err := s.repos.Documents.ByID(ctx, documentID)
	if err != nil {
		return domain.TranslationVersion{}, err
	}
	caseItem, err := s.access.CheckCase(ctx, principal, document.CaseID, domain.ActionTranslate, meta.RequestID)
	if err != nil {
		return domain.TranslationVersion{}, err
	}
	if s.clock.Now().After(caseItem.DeadlineAt) {
		return domain.TranslationVersion{}, &domain.StateError{Entity: "case", From: string(caseItem.Status), To: string(domain.CaseLegalReview), Reason: "deadline has passed"}
	}
	if document.Status != domain.DocumentAssigned && document.Status != domain.DocumentTranslating && document.Status != domain.DocumentReview {
		return domain.TranslationVersion{}, &domain.StateError{Entity: "document", From: string(document.Status), To: string(domain.DocumentReview), Reason: "document is not open for translation"}
	}
	if input.ExpectedDocumentVer != document.Version || input.ExpectedDocumentHead != document.HeadVersionID {
		return domain.TranslationVersion{}, domain.ErrVersionConflict
	}
	now := s.clock.Now()
	versionID, err := security.NewID("ver")
	if err != nil {
		return domain.TranslationVersion{}, err
	}
	item := domain.TranslationVersion{ID: versionID, DocumentID: document.ID, ParentVersionID: document.HeadVersionID,
		Content: input.Content, ContentChecksum: security.ContentDigest(input.Content), SourceKind: input.SourceKind,
		SourceLabel: input.SourceLabel, Status: domain.VersionPendingReview, CreatedBy: principal.UserID, CreatedAt: now}
	if err := item.Validate(); err != nil {
		return domain.TranslationVersion{}, err
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		versions := s.repos.Versions.With(tx)
		sequence, err := versions.NextSequence(ctx, document.ID)
		if err != nil {
			return err
		}
		item.Sequence = sequence
		if err := versions.Create(ctx, item); err != nil {
			return err
		}
		documents := s.repos.Documents.With(tx)
		if err := documents.SetHead(ctx, document.ID, document.Version, item.ID, document.HeadVersionID, timestampValue(now)); err != nil {
			return err
		}
		docVersion := document.Version + 1
		docStatus := document.Status
		if docStatus == domain.DocumentReview {
			if err := documents.UpdateState(ctx, document.ID, docVersion, docStatus, domain.DocumentTranslating, item.ID, timestampValue(now)); err != nil {
				return err
			}
			docVersion++
			docStatus = domain.DocumentTranslating
		}
		if docStatus == domain.DocumentAssigned {
			if err := documents.UpdateState(ctx, document.ID, docVersion, docStatus, domain.DocumentTranslating, item.ID, timestampValue(now)); err != nil {
				return err
			}
			docVersion++
			docStatus = domain.DocumentTranslating
		}
		if docStatus == domain.DocumentTranslating {
			if err := documents.UpdateState(ctx, document.ID, docVersion, docStatus, domain.DocumentReview, item.ID, timestampValue(now)); err != nil {
				return err
			}
		}
		cases := s.repos.Cases.With(tx)
		caseVersion := caseItem.Version
		caseStatus := caseItem.Status
		if caseStatus == domain.CaseLegalReview {
			if err := cases.UpdateStatus(ctx, caseItem.ID, caseVersion, caseStatus, domain.CaseTranslating, timestampValue(now)); err != nil {
				return err
			}
			caseVersion++
			caseStatus = domain.CaseTranslating
		}
		if caseStatus == domain.CaseAssigned {
			if err := cases.UpdateStatus(ctx, caseItem.ID, caseVersion, caseStatus, domain.CaseTranslating, timestampValue(now)); err != nil {
				return err
			}
			caseVersion++
			caseStatus = domain.CaseTranslating
		}
		if caseStatus == domain.CaseTranslating {
			if err := cases.UpdateStatus(ctx, caseItem.ID, caseVersion, caseStatus, domain.CaseLegalReview, timestampValue(now)); err != nil {
				return err
			}
		}
		if err := s.repos.Assignments.With(tx).CompleteForDocument(ctx, document.ID, domain.AssignmentTranslator, now); err != nil {
			return err
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: document.CaseID,
			ObjectType: "translation_version", ObjectID: item.ID, Action: "translation_submit", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"document_id": document.ID, "sequence": item.Sequence,
				"parent_version_id": item.ParentVersionID, "source_kind": item.SourceKind, "source_label": item.SourceLabel,
				"content_checksum": item.ContentChecksum}, At: now})
		return err
	})
	if err != nil {
		return domain.TranslationVersion{}, fmt.Errorf("submit translation version transaction: %w", err)
	}
	return item, nil
}
