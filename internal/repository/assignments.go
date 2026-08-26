package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Assignments struct{ db storage.Querier }

func NewAssignments(db storage.Querier) *Assignments       { return &Assignments{db: db} }
func (r *Assignments) With(q storage.Querier) *Assignments { return &Assignments{db: q} }

func (r *Assignments) Create(ctx context.Context, item domain.Assignment) error {
	if err := item.Validate(); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO assignments(id,case_id,document_id,assignee_id,assignment_role,
        starts_at,ends_at,urgent,status,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, item.ID,
		item.CaseID, item.DocumentID, item.AssigneeID, item.AssignmentRole, timestamp(item.StartsAt), timestamp(item.EndsAt),
		item.Urgent, item.Status, item.Version, timestamp(item.CreatedAt), timestamp(item.UpdatedAt))
	if err != nil {
		return fmt.Errorf("create assignment: %w", mapError(err))
	}
	return nil
}

func (r *Assignments) CountActive(ctx context.Context, assigneeID string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assignments WHERE assignee_id=? AND status='active'`, assigneeID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active assignments: %w", err)
	}
	return count, nil
}

func (r *Assignments) Conflicts(ctx context.Context, assigneeID string, start, end time.Time) ([]domain.Assignment, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,case_id,document_id,assignee_id,assignment_role,starts_at,ends_at,
        urgent,status,version,created_at,updated_at FROM assignments WHERE assignee_id=? AND status='active'
        AND starts_at<? AND ends_at>? ORDER BY starts_at`, assigneeID, timestamp(end), timestamp(start))
	if err != nil {
		return nil, fmt.Errorf("find assignment conflicts: %w", err)
	}
	defer rows.Close()
	items := make([]domain.Assignment, 0)
	for rows.Next() {
		var item domain.Assignment
		var starts, ends, created, updated string
		if err := rows.Scan(&item.ID, &item.CaseID, &item.DocumentID, &item.AssigneeID, &item.AssignmentRole,
			&starts, &ends, &item.Urgent, &item.Status, &item.Version, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan assignment conflict: %w", err)
		}
		if item.StartsAt, err = parseTime(starts); err != nil {
			return nil, err
		}
		if item.EndsAt, err = parseTime(ends); err != nil {
			return nil, err
		}
		if item.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if item.UpdatedAt, err = parseTime(updated); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Assignments) CompleteForDocument(ctx context.Context, documentID string, role domain.AssignmentRole, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE assignments SET status='completed',version=version+1,updated_at=?
        WHERE document_id=? AND assignment_role=? AND status='active'`, timestamp(now), documentID, role)
	if err != nil {
		return fmt.Errorf("complete assignments: %w", mapError(err))
	}
	return nil
}

func (r *Assignments) CancelByCase(ctx context.Context, caseID string, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE assignments SET status='cancelled',version=version+1,updated_at=?
        WHERE case_id=? AND status='active'`, timestamp(now), caseID)
	if err != nil {
		return 0, fmt.Errorf("cancel case assignments: %w", mapError(err))
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read cancelled assignment count: %w", err)
	}
	return count, nil
}

func (r *Assignments) Cancel(ctx context.Context, id string, expectedVersion int64, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE assignments SET status='cancelled',version=version+1,updated_at=?
        WHERE id=? AND version=? AND status='active'`, timestamp(now), id, expectedVersion)
	if err != nil {
		return fmt.Errorf("cancel assignment: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read assignment cancellation: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}
