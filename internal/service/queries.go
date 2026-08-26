package service

import (
	"context"
	"errors"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

type Queries struct {
	clock  clock.Clock
	repos  Repositories
	access *Access
}

type CaseView struct {
	Case      domain.Case       `json:"case"`
	Documents []domain.Document `json:"documents"`
}

func (s *Queries) Case(ctx context.Context, principal domain.Principal, caseID, requestID string) (CaseView, error) {
	item, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionCaseRead, requestID)
	if err != nil {
		return CaseView{}, err
	}
	documents, err := s.repos.Documents.ListByCase(ctx, item.ID)
	if err != nil {
		return CaseView{}, err
	}
	return CaseView{Case: item, Documents: documents}, nil
}

type CasePage struct {
	Items  []domain.Case `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

func (s *Queries) Cases(ctx context.Context, principal domain.Principal, filter domain.CaseFilter) (CasePage, error) {
	if !domain.RoleAllows(principal.Role, domain.ActionCaseRead) {
		return CasePage{}, domain.ErrForbidden
	}
	if principal.Role != domain.RoleComplianceAdmin {
		filter.MemberID = principal.UserID
	}
	filter.Normalize()
	items, total, err := s.repos.Cases.List(ctx, filter)
	if err != nil {
		return CasePage{}, err
	}
	visible := make([]domain.Case, 0, len(items))
	for _, item := range items {
		if domain.RoleClearance(principal.Role).Rank() >= item.Confidentiality.Rank() {
			visible = append(visible, item)
		}
	}
	return CasePage{Items: visible, Total: total, Limit: filter.Limit, Offset: filter.Offset}, nil
}

func (s *Queries) AuditTrail(ctx context.Context, principal domain.Principal, caseID, requestID string) ([]domain.AuditEvent, error) {
	if principal.Role != domain.RoleComplianceAdmin {
		if _, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionAuditRead, requestID); err != nil {
			return nil, err
		}
	}
	events, err := s.repos.Audits.ListByCase(ctx, caseID, 500)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, errors.New("audit trail is empty")
	}
	return events, nil
}
