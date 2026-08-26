package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Documents struct{ db storage.Querier }

func NewDocuments(db storage.Querier) *Documents       { return &Documents{db: db} }
func (r *Documents) With(q storage.Querier) *Documents { return &Documents{db: q} }

func (r *Documents) Create(ctx context.Context, item domain.Document) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO documents(
        id,case_id,name,classification,status,source_checksum,head_version_id,version,created_at,updated_at
    ) VALUES(?,?,?,?,?,?,?,?,?,?)`, item.ID, item.CaseID, item.Name, item.Classification, item.Status,
		item.SourceChecksum, nullableString(item.HeadVersionID), item.Version, timestamp(item.CreatedAt), timestamp(item.UpdatedAt))
	if err != nil {
		return fmt.Errorf("create document: %w", mapError(err))
	}
	return nil
}

func (r *Documents) ByID(ctx context.Context, id string) (domain.Document, error) {
	var item domain.Document
	var head *string
	var created, updated string
	err := r.db.QueryRowContext(ctx, `SELECT id,case_id,name,classification,status,source_checksum,head_version_id,
        version,created_at,updated_at FROM documents WHERE id=?`, id).Scan(&item.ID, &item.CaseID, &item.Name,
		&item.Classification, &item.Status, &item.SourceChecksum, &head, &item.Version, &created, &updated)
	if err != nil {
		return domain.Document{}, fmt.Errorf("find document: %w", mapError(err))
	}
	if head != nil {
		item.HeadVersionID = *head
	}
	if item.CreatedAt, err = parseTime(created); err != nil {
		return domain.Document{}, err
	}
	if item.UpdatedAt, err = parseTime(updated); err != nil {
		return domain.Document{}, err
	}
	return item, nil
}

func (r *Documents) ListByCase(ctx context.Context, caseID string) ([]domain.Document, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,case_id,name,classification,status,source_checksum,head_version_id,
        version,created_at,updated_at FROM documents WHERE case_id=? ORDER BY created_at,id`, caseID)
	if err != nil {
		return nil, fmt.Errorf("list case documents: %w", err)
	}
	defer rows.Close()
	items := make([]domain.Document, 0)
	for rows.Next() {
		var item domain.Document
		var head *string
		var created, updated string
		if err := rows.Scan(&item.ID, &item.CaseID, &item.Name, &item.Classification, &item.Status,
			&item.SourceChecksum, &head, &item.Version, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan case document: %w", err)
		}
		if head != nil {
			item.HeadVersionID = *head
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

func (r *Documents) UpdateState(ctx context.Context, id string, expectedVersion int64, from, to domain.DocumentStatus, headVersionID string, now string) error {
	if err := domain.ValidateDocumentTransition(from, to); err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE documents SET status=?,head_version_id=COALESCE(?,head_version_id),
        version=version+1,updated_at=? WHERE id=? AND version=? AND status=?`, to, nullableString(headVersionID), now, id, expectedVersion, from)
	if err != nil {
		return fmt.Errorf("update document state: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read document update result: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Documents) ApplyReviewDecision(ctx context.Context, id string, expectedVersion int64, from, to domain.DocumentStatus, reviewedVersionID string, now string) error {
	if err := domain.ValidateDocumentTransition(from, to); err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE documents SET status=?,head_version_id=?,version=version+1,updated_at=?
        WHERE id=? AND status=?`, to, reviewedVersionID, now, id, from)
	if err != nil {
		return fmt.Errorf("apply document review decision: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read document review result: %w", err)
	}
	if changed != 1 {
		return &domain.ConflictError{Resource: "document review " + reviewedVersionID, Reason: "review state changed"}
	}
	_ = expectedVersion
	return nil
}

func (r *Documents) SetHead(ctx context.Context, id string, expectedVersion int64, versionID string, expectedHead string, now string) error {
	query := `UPDATE documents SET head_version_id=?,version=version+1,updated_at=? WHERE id=? AND version=?`
	args := []any{versionID, now, id, expectedVersion}
	if expectedHead == "" {
		query += " AND head_version_id IS NULL"
	} else {
		query += " AND head_version_id=?"
		args = append(args, expectedHead)
	}
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("set document head: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read document head update: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Documents) WithdrawByCase(ctx context.Context, caseID string, now string) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE documents SET status='withdrawn',version=version+1,updated_at=?
        WHERE case_id=? AND status NOT IN ('delivered','withdrawn')`, now, caseID)
	if err != nil {
		return 0, fmt.Errorf("withdraw case documents: %w", mapError(err))
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read withdrawn document count: %w", err)
	}
	return count, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
