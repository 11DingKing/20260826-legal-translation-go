package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Cases struct{ db storage.Querier }

func NewCases(db storage.Querier) *Cases       { return &Cases{db: db} }
func (r *Cases) With(q storage.Querier) *Cases { return &Cases{db: q} }

func (r *Cases) Create(ctx context.Context, item domain.Case) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO cases(
        id,client_reference,title,source_language,target_language,jurisdiction_timezone,confidentiality,status,
        deadline_at,change_window_ends_at,retention_until,coordinator_id,version,created_at,updated_at
    ) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, item.ID, item.ClientReference, item.Title, item.SourceLanguage,
		item.TargetLanguage, item.JurisdictionTimezone, item.Confidentiality, item.Status, timestamp(item.DeadlineAt),
		timestamp(item.ChangeWindowEndsAt), optionalTimestamp(item.RetentionUntil), item.CoordinatorID, item.Version,
		timestamp(item.CreatedAt), timestamp(item.UpdatedAt))
	if err != nil {
		return fmt.Errorf("create case: %w", mapError(err))
	}
	return nil
}

func (r *Cases) ByID(ctx context.Context, id string) (domain.Case, error) {
	return scanCase(r.db.QueryRowContext(ctx, `SELECT id,client_reference,title,source_language,target_language,
        jurisdiction_timezone,confidentiality,status,deadline_at,change_window_ends_at,retention_until,
        coordinator_id,version,created_at,updated_at FROM cases WHERE id=?`, id))
}

func (r *Cases) AddMember(ctx context.Context, caseID, userID string, role domain.Role, grantedBy string, grantedAt, expiresAt any) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO case_members(case_id,user_id,role,granted_by,granted_at,expires_at)
        VALUES(?,?,?,?,?,?) ON CONFLICT(case_id,user_id,role) DO UPDATE SET granted_by=excluded.granted_by,
        granted_at=excluded.granted_at,expires_at=excluded.expires_at`, caseID, userID, role, grantedBy, grantedAt, expiresAt)
	if err != nil {
		return fmt.Errorf("add case member: %w", mapError(err))
	}
	return nil
}

func (r *Cases) IsMember(ctx context.Context, caseID, userID string) (bool, error) {
	var present int
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM case_members
        WHERE case_id=? AND user_id=? AND (expires_at IS NULL OR expires_at>CURRENT_TIMESTAMP))`, caseID, userID).Scan(&present)
	if err != nil {
		return false, fmt.Errorf("check case membership: %w", err)
	}
	return present == 1, nil
}

func (r *Cases) UpdateStatus(ctx context.Context, id string, expectedVersion int64, from, to domain.CaseStatus, updatedAt string) error {
	if err := domain.ValidateCaseTransition(from, to); err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE cases SET status=?,version=version+1,updated_at=?
        WHERE id=? AND version=? AND status=?`, to, updatedAt, id, expectedVersion, from)
	if err != nil {
		return fmt.Errorf("update case status: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read case status update: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Cases) Archive(ctx context.Context, id string, expectedVersion int64, retentionUntil time.Time, updatedAt string) error {
	if err := domain.ValidateCaseTransition(domain.CaseDelivered, domain.CaseArchived); err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE cases SET status='archived',retention_until=?,version=version+1,updated_at=?
        WHERE id=? AND version=? AND status='delivered'`, timestamp(retentionUntil), updatedAt, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("archive case: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read case archive result: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Cases) List(ctx context.Context, filter domain.CaseFilter) ([]domain.Case, int, error) {
	filter.Normalize()
	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if filter.Status != "" {
		where = append(where, "c.status=?")
		args = append(args, filter.Status)
	}
	if filter.CoordinatorID != "" {
		where = append(where, "c.coordinator_id=?")
		args = append(args, filter.CoordinatorID)
	}
	if filter.MemberID != "" {
		where = append(where, "EXISTS(SELECT 1 FROM case_members m WHERE m.case_id=c.id AND m.user_id=?)")
		args = append(args, filter.MemberID)
	}
	if filter.DeadlineBefore != nil {
		where = append(where, "c.deadline_at<=?")
		args = append(args, timestamp(*filter.DeadlineBefore))
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cases c WHERE "+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count cases: %w", err)
	}
	direction := "ASC"
	if filter.SortDescending {
		direction = "DESC"
	}
	queryArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
	rows, err := r.db.QueryContext(ctx, `SELECT id,client_reference,title,source_language,target_language,
        jurisdiction_timezone,confidentiality,status,deadline_at,change_window_ends_at,retention_until,
        coordinator_id,version,created_at,updated_at FROM cases c WHERE `+clause+` ORDER BY deadline_at `+direction+`,id ASC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list cases: %w", err)
	}
	defer rows.Close()
	items := make([]domain.Case, 0, filter.Limit)
	for rows.Next() {
		item, err := scanCaseRows(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate cases: %w", err)
	}
	return items, total, nil
}

type rowScanner interface{ Scan(...any) error }

func scanCase(row rowScanner) (domain.Case, error) { return scanCaseRows(row) }

func scanCaseRows(row rowScanner) (domain.Case, error) {
	var item domain.Case
	var deadline, window, created, updated string
	var retention sql.NullString
	err := row.Scan(&item.ID, &item.ClientReference, &item.Title, &item.SourceLanguage, &item.TargetLanguage,
		&item.JurisdictionTimezone, &item.Confidentiality, &item.Status, &deadline, &window, &retention,
		&item.CoordinatorID, &item.Version, &created, &updated)
	if err != nil {
		return domain.Case{}, fmt.Errorf("scan case: %w", mapError(err))
	}
	if item.DeadlineAt, err = parseTime(deadline); err != nil {
		return domain.Case{}, err
	}
	if item.ChangeWindowEndsAt, err = parseTime(window); err != nil {
		return domain.Case{}, err
	}
	if item.RetentionUntil, err = parseOptionalTime(retention); err != nil {
		return domain.Case{}, err
	}
	if item.CreatedAt, err = parseTime(created); err != nil {
		return domain.Case{}, err
	}
	if item.UpdatedAt, err = parseTime(updated); err != nil {
		return domain.Case{}, err
	}
	return item, nil
}

func optionalTimestamp(value *time.Time) any {
	if value == nil {
		return nil
	}
	return timestamp(*value)
}
