package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Access struct {
	db    *storage.Database
	clock clock.Clock
	repos Repositories
	audit *AuditWriter
}

func (s *Access) CheckCase(ctx context.Context, principal domain.Principal, caseID string, action domain.Action, requestID string) (domain.Case, error) {
	item, err := s.repos.Cases.ByID(ctx, caseID)
	if err != nil {
		return domain.Case{}, err
	}
	member, err := s.repos.Cases.IsMember(ctx, caseID, principal.UserID)
	if err != nil {
		return domain.Case{}, err
	}
	accessErr := domain.CanAccessCase(principal, member, item.Confidentiality, action)
	reason := "role, membership and clearance allow action"
	allowed := accessErr == nil
	if accessErr != nil {
		reason = accessErr.Error()
	}
	decisionID, idErr := security.NewID("dec")
	if idErr != nil {
		return domain.Case{}, idErr
	}
	decision := domain.AuthorizationDecision{ID: decisionID, ActorID: principal.UserID, CaseID: caseID,
		Action: string(action), Allowed: allowed, Reason: reason, RequestID: requestID, DecidedAt: s.clock.Now()}
	if err := s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		return s.repos.Audits.With(tx).RecordDecision(ctx, decision)
	}); err != nil {
		return domain.Case{}, fmt.Errorf("persist authorization decision: %w", err)
	}
	if accessErr != nil {
		return domain.Case{}, accessErr
	}
	return item, nil
}

func (s *Access) RequireRole(principal domain.Principal, roles ...domain.Role) error {
	for _, role := range roles {
		if principal.Role == role {
			return nil
		}
	}
	return domain.ErrForbidden
}

func IsAccessDenied(err error) bool {
	return errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrUnauthorized)
}
