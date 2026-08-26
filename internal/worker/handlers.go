package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type CaseLifecycleHandler struct {
	db    *storage.Database
	clock clock.Clock
	repos service.Repositories
	audit *service.AuditWriter
}

func NewCaseLifecycleHandler(db *storage.Database, clk clock.Clock) *CaseLifecycleHandler {
	return &CaseLifecycleHandler{db: db, clock: clk, repos: service.NewRepositories(db), audit: &service.AuditWriter{}}
}

func (h *CaseLifecycleHandler) DeadlineEscalation(ctx context.Context, job domain.Job) error {
	var payload struct {
		CaseID string `json:"case_id"`
	}
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return fmt.Errorf("decode deadline escalation payload: %w", err)
	}
	item, err := h.repos.Cases.ByID(ctx, payload.CaseID)
	if err != nil {
		return err
	}
	now := h.clock.Now()
	if item.Status == domain.CaseDelivered || item.Status == domain.CaseArchived || item.Status == domain.CaseDestroyed || item.Status == domain.CaseWithdrawn {
		return nil
	}
	if now.Before(item.DeadlineAt) {
		return fmt.Errorf("deadline job ran before deadline: %w", domain.ErrConflict)
	}
	return h.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		_, err := h.audit.Append(ctx, tx, service.AuditInput{CaseID: item.ID, ObjectType: "case", ObjectID: item.ID,
			Action: "deadline_escalated", Result: "attention_required", RequestID: "worker:" + job.ID,
			Details: map[string]any{"status": item.Status, "deadline_at": item.DeadlineAt, "job_attempt": job.Attempts}, At: now})
		return err
	})
}

func (h *CaseLifecycleHandler) RetentionDue(ctx context.Context, job domain.Job) error {
	item, err := h.repos.Cases.ByID(ctx, job.ObjectID)
	if err != nil {
		return err
	}
	now := h.clock.Now()
	if item.Status == domain.CaseDestroyed {
		return nil
	}
	if item.Status != domain.CaseArchived || item.RetentionUntil == nil {
		return fmt.Errorf("retention job case is not archived: %w", domain.ErrState)
	}
	if now.Before(*item.RetentionUntil) {
		return fmt.Errorf("retention job ran before retention deadline: %w", domain.ErrConflict)
	}
	return h.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		_, err := h.audit.Append(ctx, tx, service.AuditInput{CaseID: item.ID, ObjectType: "case", ObjectID: item.ID,
			Action: "retention_due", Result: "approval_required", RequestID: "worker:" + job.ID,
			Details: map[string]any{"retention_until": item.RetentionUntil, "status": item.Status}, At: now})
		return err
	})
}

func DefaultHandlers(db *storage.Database, clk clock.Clock) map[string]Handler {
	caseHandler := NewCaseLifecycleHandler(db, clk)
	return map[string]Handler{
		"deadline_escalation": HandlerFunc(caseHandler.DeadlineEscalation),
		"retention_due":       HandlerFunc(caseHandler.RetentionDue),
	}
}
