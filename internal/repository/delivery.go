package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Delivery struct{ db storage.Querier }

func NewDelivery(db storage.Querier) *Delivery       { return &Delivery{db: db} }
func (r *Delivery) With(q storage.Querier) *Delivery { return &Delivery{db: q} }

func (r *Delivery) CreateReceipt(ctx context.Context, item domain.ClientReceipt) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO client_receipts(id,case_id,version_id,accepted_by,receipt_digest,accepted_at,created_by)
        VALUES(?,?,?,?,?,?,?)`, item.ID, item.CaseID, item.VersionID, item.AcceptedBy, item.ReceiptDigest,
		timestamp(item.AcceptedAt), item.CreatedBy)
	if err != nil {
		return fmt.Errorf("create client receipt: %w", mapError(err))
	}
	return nil
}

func (r *Delivery) ReceiptByCase(ctx context.Context, caseID string) (domain.ClientReceipt, error) {
	var item domain.ClientReceipt
	var accepted string
	err := r.db.QueryRowContext(ctx, `SELECT id,case_id,version_id,accepted_by,receipt_digest,accepted_at,created_by
        FROM client_receipts WHERE case_id=?`, caseID).Scan(&item.ID, &item.CaseID, &item.VersionID,
		&item.AcceptedBy, &item.ReceiptDigest, &accepted, &item.CreatedBy)
	if err != nil {
		return domain.ClientReceipt{}, fmt.Errorf("find client receipt: %w", mapError(err))
	}
	item.AcceptedAt, err = parseTime(accepted)
	if err != nil {
		return domain.ClientReceipt{}, err
	}
	return item, nil
}

func (r *Delivery) MarkDocumentsDelivered(ctx context.Context, caseID string, now string) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE documents SET status='delivered',version=version+1,updated_at=?
        WHERE case_id=? AND status='approved'`, now, caseID)
	if err != nil {
		return 0, fmt.Errorf("mark documents delivered: %w", mapError(err))
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read delivered document count: %w", err)
	}
	return count, nil
}

func (r *Delivery) MarkVersionsDelivered(ctx context.Context, caseID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE translation_versions SET status='delivered' WHERE id IN
        (SELECT head_version_id FROM documents WHERE case_id=?) AND status='approved'`, caseID)
	if err != nil {
		return fmt.Errorf("mark versions delivered: %w", mapError(err))
	}
	return nil
}

func (r *Delivery) CreateDestructionCertificate(ctx context.Context, item domain.DestructionCertificate) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO destruction_certificates(id,case_id,approved_by,certificate_digest,destroyed_at,details)
        VALUES(?,?,?,?,?,?)`, item.ID, item.CaseID, item.ApprovedBy, item.CertificateDigest, timestamp(item.DestroyedAt), item.Details)
	if err != nil {
		return fmt.Errorf("create destruction certificate: %w", mapError(err))
	}
	return nil
}

func (r *Delivery) PurgeCaseArtifacts(ctx context.Context, caseID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM client_receipts WHERE case_id=?`, caseID); err != nil {
		return fmt.Errorf("purge client receipt: %w", mapError(err))
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM documents WHERE case_id=?`, caseID)
	if err != nil {
		return fmt.Errorf("purge case documents: %w", mapError(err))
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read purged document count: %w", err)
	}
	if removed == 0 {
		return &domain.ConflictError{Resource: "case artifacts", Reason: "no documents were available for destruction"}
	}
	return nil
}
