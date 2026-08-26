package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Term struct {
	ID             string    `json:"id"`
	SourceTerm     string    `json:"source_term"`
	TargetTerm     string    `json:"target_term"`
	SourceLanguage string    `json:"source_language"`
	TargetLanguage string    `json:"target_language"`
	Jurisdiction   string    `json:"jurisdiction"`
	ApprovedBy     string    `json:"approved_by,omitempty"`
	Version        int64     `json:"version"`
	CreatedAt      time.Time `json:"created_at"`
}

type Terminology struct{ db storage.Querier }

func NewTerminology(db storage.Querier) *Terminology       { return &Terminology{db: db} }
func (r *Terminology) With(q storage.Querier) *Terminology { return &Terminology{db: q} }

func (r *Terminology) Create(ctx context.Context, term Term) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO terminology_entries(id,source_term,target_term,source_language,
        target_language,jurisdiction,approved_by,version,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, term.ID,
		term.SourceTerm, term.TargetTerm, term.SourceLanguage, term.TargetLanguage, term.Jurisdiction,
		nullableString(term.ApprovedBy), term.Version, timestamp(term.CreatedAt))
	if err != nil {
		return fmt.Errorf("create terminology entry: %w", mapError(err))
	}
	return nil
}

func (r *Terminology) AddToCase(ctx context.Context, caseID, termID, actorID string, required bool, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO case_terms(case_id,term_id,required,added_by,added_at) VALUES(?,?,?,?,?)
        ON CONFLICT(case_id,term_id) DO UPDATE SET required=excluded.required,added_by=excluded.added_by,
        added_at=excluded.added_at`, caseID, termID, required, actorID, timestamp(now))
	if err != nil {
		return fmt.Errorf("add terminology to case: %w", mapError(err))
	}
	return nil
}

func (r *Terminology) ListForCase(ctx context.Context, caseID string) ([]Term, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.id,t.source_term,t.target_term,t.source_language,t.target_language,
        t.jurisdiction,COALESCE(t.approved_by,''),t.version,t.created_at FROM terminology_entries t
        JOIN case_terms c ON c.term_id=t.id WHERE c.case_id=? ORDER BY t.source_term`, caseID)
	if err != nil {
		return nil, fmt.Errorf("list case terminology: %w", err)
	}
	defer rows.Close()
	items := make([]Term, 0)
	for rows.Next() {
		var item Term
		var created string
		if err := rows.Scan(&item.ID, &item.SourceTerm, &item.TargetTerm, &item.SourceLanguage, &item.TargetLanguage,
			&item.Jurisdiction, &item.ApprovedBy, &item.Version, &created); err != nil {
			return nil, fmt.Errorf("scan terminology entry: %w", err)
		}
		if item.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
