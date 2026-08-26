package service

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
)

func TestReviewRejectsConcurrentDocumentHeadAdvance(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("concurrent-review.pdf")}, "review-head-race")
	document := created.Documents[0]
	start := f.clock.Now().Add(time.Hour)
	if _, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: document.ID, AssigneeID: f.translator.ID, AssignmentRole: domain.AssignmentTranslator,
			StartsAt: start, EndsAt: start.Add(8 * time.Hour)}, RequestMeta{RequestID: "req-review-race-translator"}); err != nil {
		t.Fatalf("assign translator: %v", err)
	}
	if _, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: document.ID, AssigneeID: f.reviewer.ID, AssignmentRole: domain.AssignmentLegalReviewer,
			StartsAt: start.Add(8 * time.Hour), EndsAt: start.Add(16 * time.Hour)}, RequestMeta{RequestID: "req-review-race-reviewer"}); err != nil {
		t.Fatalf("assign reviewer: %v", err)
	}
	document, _ = f.services.Queries.repos.Documents.ByID(f.ctx, document.ID)
	first, err := f.services.Translations.Submit(f.ctx, f.principal(f.translator), document.ID,
		SubmitVersionInput{Content: "first reviewed draft", SourceKind: domain.SourceHuman,
			ExpectedDocumentVer: document.Version, ExpectedDocumentHead: document.HeadVersionID}, RequestMeta{RequestID: "req-review-race-first"})
	if err != nil {
		t.Fatalf("submit first version: %v", err)
	}

	concurrentID := "ver_private_concurrent"
	if _, err := f.db.SQL().Exec(`INSERT INTO translation_versions(id,document_id,parent_version_id,sequence,content,
		content_checksum,source_kind,source_label,status,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		concurrentID, document.ID, first.ID, 2, "new concurrent draft", security.ContentDigest("new concurrent draft"),
		domain.SourceHuman, "", domain.VersionPendingReview, f.translator.ID, f.clock.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("seed concurrent version: %v", err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER advance_head_during_review AFTER INSERT ON reviews BEGIN
		UPDATE documents SET head_version_id='%s',version=version+1 WHERE id='%s'; END`, concurrentID, document.ID)
	if _, err := f.db.SQL().Exec(trigger); err != nil {
		t.Fatalf("create concurrency trigger: %v", err)
	}

	_, err = f.services.Reviews.Decide(f.ctx, f.principal(f.reviewer), first.ID,
		ReviewInput{Decision: domain.ReviewApproved, Notes: "legal citations checked"}, RequestMeta{RequestID: "req-review-race-decide"})
	if !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("stale review error = %v, want ErrVersionConflict", err)
	}

	var reviewCount int
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM reviews WHERE version_id=?`, first.ID).Scan(&reviewCount); err != nil {
		t.Fatalf("count stale reviews: %v", err)
	}
	currentDocument, err := f.services.Queries.repos.Documents.ByID(f.ctx, document.ID)
	if err != nil {
		t.Fatalf("reload document: %v", err)
	}
	first, err = f.services.Queries.repos.Versions.ByID(f.ctx, first.ID)
	if err != nil {
		t.Fatalf("reload first version: %v", err)
	}
	caseItem, err := f.services.Queries.repos.Cases.ByID(f.ctx, created.Case.ID)
	if err != nil {
		t.Fatalf("reload case: %v", err)
	}
	if reviewCount != 0 || currentDocument.HeadVersionID != first.ID || currentDocument.Status != domain.DocumentReview ||
		first.Status != domain.VersionPendingReview || caseItem.Status != domain.CaseLegalReview {
		t.Fatalf("stale review persisted count=%d document=%+v first=%+v case=%+v", reviewCount, currentDocument, first, caseItem)
	}
}
