package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Audits struct{ db storage.Querier }

func NewAudits(db storage.Querier) *Audits       { return &Audits{db: db} }
func (r *Audits) With(q storage.Querier) *Audits { return &Audits{db: q} }

func (r *Audits) LastDigest(ctx context.Context, caseID string) (string, error) {
	var digest string
	err := r.db.QueryRowContext(ctx, `SELECT digest FROM audit_events WHERE COALESCE(case_id,'')=? ORDER BY sequence DESC LIMIT 1`, caseID).Scan(&digest)
	if err != nil {
		if mapError(err) == domain.ErrNotFound {
			return "", nil
		}
		return "", fmt.Errorf("read latest audit digest: %w", mapError(err))
	}
	return digest, nil
}

func (r *Audits) NextSequence(ctx context.Context, caseID string) (int64, error) {
	var sequence int64
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM audit_events WHERE COALESCE(case_id,'')=?`, caseID).Scan(&sequence); err != nil {
		return 0, fmt.Errorf("read next audit sequence: %w", err)
	}
	return sequence, nil
}

func (r *Audits) Append(ctx context.Context, event domain.AuditEvent) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO audit_events(id,sequence,actor_id,case_id,object_type,object_id,action,result,
		request_id,previous_digest,digest,details,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, event.ID, event.Sequence,
		nullableString(event.ActorID), nullableString(event.CaseID), event.ObjectType, event.ObjectID, event.Action,
		event.Result, event.RequestID, event.PreviousDigest, event.Digest, event.Details, timestamp(event.CreatedAt))
	if err != nil {
		return fmt.Errorf("append audit event: %w", mapError(err))
	}
	return nil
}

func (r *Audits) ListByCase(ctx context.Context, caseID string, limit int) ([]domain.AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,sequence,COALESCE(actor_id,''),COALESCE(case_id,''),object_type,object_id,
		action,result,request_id,previous_digest,digest,details,created_at FROM audit_events WHERE case_id=?
		ORDER BY sequence LIMIT ?`, caseID, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()
	events := make([]domain.AuditEvent, 0, limit)
	for rows.Next() {
		var event domain.AuditEvent
		var created string
		if err := rows.Scan(&event.ID, &event.Sequence, &event.ActorID, &event.CaseID, &event.ObjectType, &event.ObjectID,
			&event.Action, &event.Result, &event.RequestID, &event.PreviousDigest, &event.Digest, &event.Details,
			&created); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		if event.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *Audits) RecordDecision(ctx context.Context, decision domain.AuthorizationDecision) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO authorization_decisions(id,actor_id,case_id,action,allowed,reason,request_id,decided_at)
        VALUES(?,?,?,?,?,?,?,?)`, decision.ID, nullableString(decision.ActorID), nullableString(decision.CaseID),
		decision.Action, decision.Allowed, decision.Reason, decision.RequestID, timestamp(decision.DecidedAt))
	if err != nil {
		return fmt.Errorf("record authorization decision: %w", mapError(err))
	}
	return nil
}
