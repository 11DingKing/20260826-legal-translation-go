package service

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type TerminologyManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  *AuditWriter
	access *Access
}

type TermInput struct {
	SourceTerm     string `json:"source_term"`
	TargetTerm     string `json:"target_term"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	Jurisdiction   string `json:"jurisdiction"`
	Required       bool   `json:"required"`
}

func (s *TerminologyManager) Add(ctx context.Context, principal domain.Principal, caseID string, input TermInput, meta RequestMeta) (repository.Term, error) {
	if principal.Role != domain.RoleDomainExpert && principal.Role != domain.RoleLegalReviewer && principal.Role != domain.RoleComplianceAdmin {
		return repository.Term{}, domain.ErrForbidden
	}
	if _, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionCaseRead, meta.RequestID); err != nil {
		return repository.Term{}, err
	}
	if input.SourceTerm == "" || input.TargetTerm == "" || input.SourceLanguage == input.TargetLanguage || input.Jurisdiction == "" {
		return repository.Term{}, &domain.FieldError{Field: "term", Problem: "terms, distinct languages and jurisdiction are required"}
	}
	id, err := security.NewID("trm")
	if err != nil {
		return repository.Term{}, err
	}
	now := s.clock.Now()
	term := repository.Term{ID: id, SourceTerm: input.SourceTerm, TargetTerm: input.TargetTerm,
		SourceLanguage: input.SourceLanguage, TargetLanguage: input.TargetLanguage, Jurisdiction: input.Jurisdiction,
		ApprovedBy: principal.UserID, Version: 1, CreatedAt: now}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		terms := s.repos.Terminology.With(tx)
		if err := terms.Create(ctx, term); err != nil {
			return err
		}
		if err := terms.AddToCase(ctx, caseID, term.ID, principal.UserID, input.Required, now); err != nil {
			return err
		}
		_, err := s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: caseID,
			ObjectType: "terminology_entry", ObjectID: term.ID, Action: "case_term_add", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"source_term": term.SourceTerm,
				"target_term": term.TargetTerm, "jurisdiction": term.Jurisdiction, "required": input.Required}, At: now})
		return err
	})
	if err != nil {
		return repository.Term{}, fmt.Errorf("add case terminology transaction: %w", err)
	}
	return term, nil
}

func (s *TerminologyManager) List(ctx context.Context, principal domain.Principal, caseID, requestID string) ([]repository.Term, error) {
	if _, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionCaseRead, requestID); err != nil {
		return nil, err
	}
	return s.repos.Terminology.ListForCase(ctx, caseID)
}
