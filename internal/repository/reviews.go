package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Reviews struct{ db storage.Querier }

func NewReviews(db storage.Querier) *Reviews       { return &Reviews{db: db} }
func (r *Reviews) With(q storage.Querier) *Reviews { return &Reviews{db: q} }

func (r *Reviews) Create(ctx context.Context, item domain.Review) error {
	if item.Decision != domain.ReviewApproved && item.Decision != domain.ReviewChangesRequested {
		return &domain.FieldError{Field: "decision", Problem: "unsupported review decision"}
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO reviews(id,version_id,reviewer_id,decision,notes,created_at)
        VALUES(?,?,?,?,?,?)`, item.ID, item.VersionID, item.ReviewerID, item.Decision, item.Notes, timestamp(item.CreatedAt))
	if err != nil {
		return fmt.Errorf("create review: %w", mapError(err))
	}
	return nil
}

func (r *Reviews) Approved(ctx context.Context, versionID string) (bool, error) {
	var approved int
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM reviews WHERE version_id=? AND decision='approved')`, versionID).Scan(&approved)
	if err != nil {
		return false, fmt.Errorf("check version approval: %w", err)
	}
	return approved == 1, nil
}

func (r *Reviews) Count(ctx context.Context, versionID string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM reviews WHERE version_id=?`, versionID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count version reviews: %w", err)
	}
	return count, nil
}
