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

// auditAppender persists an audit event within a transaction. *AuditWriter
// satisfies it in production; tests substitute a failing implementation to
// exercise the failure path without depending on nondeterministic collisions.
type auditAppender interface {
	Append(ctx context.Context, q storage.Querier, input AuditInput) (domain.AuditEvent, error)
}

type AssignmentManager struct {
	db     *storage.Database
	clock  clock.Clock
	repos  Repositories
	audit  auditAppender
	access *Access
}

type AssignInput struct {
	DocumentID     string                `json:"document_id"`
	AssigneeID     string                `json:"assignee_id"`
	AssignmentRole domain.AssignmentRole `json:"assignment_role"`
	StartsAt       time.Time             `json:"starts_at"`
	EndsAt         time.Time             `json:"ends_at"`
	Urgent         bool                  `json:"urgent"`
}

type AssignmentResult struct {
	Assignment domain.Assignment   `json:"assignment"`
	Preempted  []domain.Assignment `json:"preempted,omitempty"`
}

func (s *AssignmentManager) Assign(ctx context.Context, principal domain.Principal, caseID string, input AssignInput, meta RequestMeta) (AssignmentResult, error) {
	caseItem, err := s.access.CheckCase(ctx, principal, caseID, domain.ActionCaseAssign, meta.RequestID)
	if err != nil {
		return AssignmentResult{}, err
	}
	if caseItem.Terminal() || caseItem.Status == domain.CaseDelivered || caseItem.Status == domain.CaseArchived {
		return AssignmentResult{}, &domain.StateError{Entity: "case", From: string(caseItem.Status), To: string(domain.CaseAssigned), Reason: "case does not accept assignments"}
	}
	document, err := s.repos.Documents.ByID(ctx, input.DocumentID)
	if err != nil {
		return AssignmentResult{}, err
	}
	if document.CaseID != caseID {
		return AssignmentResult{}, domain.ErrForbidden
	}
	assignee, err := s.repos.Users.ByID(ctx, input.AssigneeID)
	if err != nil {
		return AssignmentResult{}, err
	}
	if !assignee.Active || !assignmentRoleMatches(input.AssignmentRole, assignee.Role) {
		return AssignmentResult{}, &domain.FieldError{Field: "assignee_id", Problem: "user is inactive or role does not match assignment"}
	}
	if domain.RoleClearance(assignee.Role).Rank() < document.Classification.Rank() {
		return AssignmentResult{}, &domain.PermissionError{Action: "assignment", Reason: "assignee clearance is below document classification"}
	}
	now := s.clock.Now()
	itemID, err := security.NewID("asn")
	if err != nil {
		return AssignmentResult{}, err
	}
	item := domain.Assignment{ID: itemID, CaseID: caseID, DocumentID: document.ID, AssigneeID: assignee.ID,
		AssignmentRole: input.AssignmentRole, StartsAt: input.StartsAt.UTC(), EndsAt: input.EndsAt.UTC(),
		Urgent: input.Urgent, Status: domain.AssignmentActive, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := item.Validate(); err != nil {
		return AssignmentResult{}, err
	}
	if item.StartsAt.Before(now.Add(-time.Minute)) || item.EndsAt.After(caseItem.DeadlineAt) {
		return AssignmentResult{}, &domain.FieldError{Field: "assignment_window", Problem: "must be current and end by case deadline"}
	}
	preempted := make([]domain.Assignment, 0)
	conflicts, err := s.repos.Assignments.Conflicts(ctx, assignee.ID, item.StartsAt, item.EndsAt)
	if err != nil {
		return AssignmentResult{}, err
	}
	if len(conflicts) > 0 && !item.Urgent {
		return AssignmentResult{}, &domain.ConflictError{Resource: "assignee schedule", Reason: "requested interval overlaps an active assignment"}
	}
	for _, conflict := range conflicts {
		if conflict.Urgent {
			return AssignmentResult{}, &domain.ConflictError{Resource: "assignee schedule", Reason: "cannot preempt another urgent assignment"}
		}
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		assignments := s.repos.Assignments.With(tx)
		// Preempt conflicting ordinary assignments inside the transaction so a
		// failed commit (e.g. audit persistence) rolls back their cancellation
		// alongside the new assignment, keeping the original schedule intact.
		for _, conflict := range conflicts {
			if err := assignments.Cancel(ctx, conflict.ID, conflict.Version, now); err != nil {
				return err
			}
			preempted = append(preempted, conflict)
		}
		active, err := assignments.CountActive(ctx, assignee.ID)
		if err != nil {
			return err
		}
		if active >= assignee.Capacity {
			return domain.ErrCapacity
		}
		if err := assignments.Create(ctx, item); err != nil {
			return err
		}
		if err := s.repos.Cases.With(tx).AddMember(ctx, caseID, assignee.ID, assignee.Role, principal.UserID, timestampValue(now), nil); err != nil {
			return err
		}
		if input.AssignmentRole == domain.AssignmentTranslator && document.Status == domain.DocumentPending {
			if err := s.repos.Documents.With(tx).UpdateState(ctx, document.ID, document.Version, document.Status,
				domain.DocumentAssigned, "", timestampValue(now)); err != nil {
				return err
			}
		}
		if caseItem.Status == domain.CaseAccepted {
			if err := s.repos.Cases.With(tx).UpdateStatus(ctx, caseID, caseItem.Version, caseItem.Status,
				domain.CaseAssigned, timestampValue(now)); err != nil {
				return err
			}
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, CaseID: caseID,
			ObjectType: "assignment", ObjectID: item.ID, Action: "assignment_create", Result: "success",
			RequestID: meta.RequestID, Details: map[string]any{"assignee_id": item.AssigneeID, "role": item.AssignmentRole,
				"urgent": item.Urgent, "preempted": len(preempted), "starts_at": item.StartsAt, "ends_at": item.EndsAt}, At: now})
		return err
	})
	if err != nil {
		return AssignmentResult{}, fmt.Errorf("assign document transaction: %w", err)
	}
	return AssignmentResult{Assignment: item, Preempted: preempted}, nil
}

func assignmentRoleMatches(assignment domain.AssignmentRole, role domain.Role) bool {
	switch assignment {
	case domain.AssignmentTranslator:
		return role == domain.RoleTranslator
	case domain.AssignmentLegalReviewer:
		return role == domain.RoleLegalReviewer
	case domain.AssignmentDomainExpert:
		return role == domain.RoleDomainExpert
	default:
		return false
	}
}
