package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Versions struct{ db storage.Querier }

func NewVersions(db storage.Querier) *Versions       { return &Versions{db: db} }
func (r *Versions) With(q storage.Querier) *Versions { return &Versions{db: q} }

func (r *Versions) Create(ctx context.Context, item domain.TranslationVersion) error {
	if err := item.Validate(); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO translation_versions(id,document_id,parent_version_id,sequence,content,
        content_checksum,source_kind,source_label,status,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, item.ID,
		item.DocumentID, nullableString(item.ParentVersionID), item.Sequence, item.Content, item.ContentChecksum, item.SourceKind,
		item.SourceLabel, item.Status, item.CreatedBy, timestamp(item.CreatedAt))
	if err != nil {
		return fmt.Errorf("create translation version: %w", mapError(err))
	}
	return nil
}

func (r *Versions) ByID(ctx context.Context, id string) (domain.TranslationVersion, error) {
	return scanVersion(r.db.QueryRowContext(ctx, `SELECT id,document_id,parent_version_id,sequence,content,content_checksum,
        source_kind,source_label,status,created_by,created_at FROM translation_versions WHERE id=?`, id))
}

func (r *Versions) Head(ctx context.Context, documentID string) (domain.TranslationVersion, error) {
	return scanVersion(r.db.QueryRowContext(ctx, `SELECT id,document_id,parent_version_id,sequence,content,content_checksum,
        source_kind,source_label,status,created_by,created_at FROM translation_versions WHERE document_id=? ORDER BY sequence DESC LIMIT 1`, documentID))
}

func (r *Versions) NextSequence(ctx context.Context, documentID string) (int64, error) {
	var next int64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM translation_versions WHERE document_id=?`, documentID).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("read next version sequence: %w", err)
	}
	return next, nil
}

func (r *Versions) UpdateStatus(ctx context.Context, id string, from, to domain.VersionStatus) error {
	if err := domain.ValidateVersionTransition(from, to); err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE translation_versions SET status=? WHERE id=? AND status=?`, to, id, from)
	if err != nil {
		return fmt.Errorf("update version status: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read version status update: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Versions) CountApprovedByCase(ctx context.Context, caseID string) (approved, total int, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN v.status='approved' OR v.status='delivered' THEN 1 ELSE 0 END),0),COUNT(*)
        FROM documents d LEFT JOIN translation_versions v ON v.id=d.head_version_id WHERE d.case_id=?`, caseID).Scan(&approved, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("count approved case versions: %w", err)
	}
	return approved, total, nil
}

func scanVersion(row rowScanner) (domain.TranslationVersion, error) {
	var item domain.TranslationVersion
	var parent *string
	var created string
	err := row.Scan(&item.ID, &item.DocumentID, &parent, &item.Sequence, &item.Content, &item.ContentChecksum,
		&item.SourceKind, &item.SourceLabel, &item.Status, &item.CreatedBy, &created)
	if err != nil {
		return domain.TranslationVersion{}, fmt.Errorf("scan translation version: %w", mapError(err))
	}
	if parent != nil {
		item.ParentVersionID = *parent
	}
	item.CreatedAt, err = parseTime(created)
	if err != nil {
		return domain.TranslationVersion{}, err
	}
	return item, nil
}
