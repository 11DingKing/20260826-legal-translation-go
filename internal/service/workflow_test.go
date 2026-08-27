package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type fixture struct {
	ctx         context.Context
	db          *storage.Database
	clock       *clock.Fake
	services    Services
	admin       domain.User
	coordinator domain.User
	translator  domain.User
	reviewer    domain.User
	expert      domain.User
}

const fixturePassword = "legal-fixture-password"

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatalf("storage.Open() error: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("database close error: %v", err)
		}
	})
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("database migrate error: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	services := New(db, clk, int64(time.Hour/time.Second))
	admin, err := services.Auth.BootstrapAdmin(ctx, "admin@example.invalid", fixturePassword)
	if err != nil {
		t.Fatalf("BootstrapAdmin() error: %v", err)
	}
	f := &fixture{ctx: ctx, db: db, clock: clk, services: services, admin: admin}
	adminPrincipal := f.principal(admin)
	f.coordinator = f.createUser(t, adminPrincipal, "coordinator@example.invalid", "Coordinator", domain.RoleCoordinator, 8, "Europe/London")
	f.translator = f.createUser(t, adminPrincipal, "translator@example.invalid", "Translator", domain.RoleTranslator, 2, "Asia/Shanghai")
	f.reviewer = f.createUser(t, adminPrincipal, "reviewer@example.invalid", "Reviewer", domain.RoleLegalReviewer, 4, "Europe/London")
	f.expert = f.createUser(t, adminPrincipal, "expert@example.invalid", "Expert", domain.RoleDomainExpert, 4, "UTC")
	return f
}

func (f *fixture) createUser(t *testing.T, actor domain.Principal, email, name string, role domain.Role, capacity int, timezone string) domain.User {
	t.Helper()
	user, err := f.services.Auth.CreateUser(f.ctx, actor, domain.User{Email: email, DisplayName: name,
		Role: role, Capacity: capacity, Timezone: timezone}, fixturePassword, "req-create-"+string(role))
	if err != nil {
		t.Fatalf("CreateUser(%s) error: %v", role, err)
	}
	return user
}

func (f *fixture) principal(user domain.User) domain.Principal {
	return domain.Principal{UserID: user.ID, Role: user.Role, Email: user.Email, SessionID: "test-session-" + user.ID}
}

func (f *fixture) createCase(t *testing.T, documents []DocumentInput, key string) CreatedCase {
	t.Helper()
	result, err := f.services.Cases.Create(f.ctx, f.principal(f.coordinator), CreateCaseInput{
		ClientReference: "CLIENT-" + key, Title: "Treaty evidence " + key, SourceLanguage: "zh-CN",
		TargetLanguage: "en-GB", JurisdictionTimezone: "Europe/London", Confidentiality: domain.ConfidentialityConfidential,
		DeadlineAt: f.clock.Now().Add(72 * time.Hour), ChangeWindowEndsAt: f.clock.Now().Add(24 * time.Hour),
		Documents: documents,
	}, RequestMeta{RequestID: "req-case-" + key, IdempotencyKey: key, Method: "POST", Path: "/v1/cases"})
	if err != nil {
		t.Fatalf("Cases.Create() error: %v", err)
	}
	return result
}

func standardDocument(name string) DocumentInput {
	return DocumentInput{Name: name, Classification: domain.ConfidentialityConfidential,
		SourceChecksum: security.ContentDigest("source", name)}
}

func TestCompleteCaseLifecyclePersistsEveryInvariant(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("statement.pdf")}, "full-lifecycle")
	caseItem := created.Case
	document := created.Documents[0]

	translatorAssignment, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), caseItem.ID,
		AssignInput{DocumentID: document.ID, AssigneeID: f.translator.ID, AssignmentRole: domain.AssignmentTranslator,
			StartsAt: f.clock.Now().Add(time.Hour), EndsAt: f.clock.Now().Add(12 * time.Hour)},
		RequestMeta{RequestID: "req-assign-translator"})
	if err != nil {
		t.Fatalf("translator assignment error: %v", err)
	}
	if translatorAssignment.Assignment.Status != domain.AssignmentActive || len(translatorAssignment.Preempted) != 0 {
		t.Fatalf("unexpected translator assignment: %+v", translatorAssignment)
	}
	document, err = f.services.Queries.repos.Documents.ByID(f.ctx, document.ID)
	if err != nil {
		t.Fatalf("reload assigned document: %v", err)
	}
	if document.Status != domain.DocumentAssigned || document.Version != 2 {
		t.Fatalf("assigned document = %+v, want assigned version 2", document)
	}

	reviewerAssignment, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), caseItem.ID,
		AssignInput{DocumentID: document.ID, AssigneeID: f.reviewer.ID, AssignmentRole: domain.AssignmentLegalReviewer,
			StartsAt: f.clock.Now().Add(12 * time.Hour), EndsAt: f.clock.Now().Add(24 * time.Hour)},
		RequestMeta{RequestID: "req-assign-reviewer"})
	if err != nil {
		t.Fatalf("reviewer assignment error: %v", err)
	}
	if reviewerAssignment.Assignment.AssignmentRole != domain.AssignmentLegalReviewer {
		t.Fatalf("unexpected reviewer assignment: %+v", reviewerAssignment)
	}

	version, err := f.services.Translations.Submit(f.ctx, f.principal(f.translator), document.ID,
		SubmitVersionInput{Content: "Translated legal statement", SourceKind: domain.SourceAIAssisted,
			SourceLabel: "internal-llm/model-2026-08", ExpectedDocumentVer: document.Version,
			ExpectedDocumentHead: document.HeadVersionID}, RequestMeta{RequestID: "req-submit"})
	if err != nil {
		t.Fatalf("Translations.Submit() error: %v", err)
	}
	if version.Status != domain.VersionPendingReview || version.Sequence != 1 || version.SourceLabel == "" {
		t.Fatalf("unexpected submitted version: %+v", version)
	}
	document, err = f.services.Queries.repos.Documents.ByID(f.ctx, document.ID)
	if err != nil {
		t.Fatalf("reload submitted document: %v", err)
	}
	if document.Status != domain.DocumentReview || document.HeadVersionID != version.ID {
		t.Fatalf("document after submit = %+v", document)
	}

	review, err := f.services.Reviews.Decide(f.ctx, f.principal(f.reviewer), version.ID,
		ReviewInput{Decision: domain.ReviewApproved, Notes: "Terminology and citations verified"},
		RequestMeta{RequestID: "req-review"})
	if err != nil {
		t.Fatalf("Reviews.Decide() error: %v", err)
	}
	if review.Decision != domain.ReviewApproved || review.ReviewerID != f.reviewer.ID {
		t.Fatalf("unexpected review: %+v", review)
	}
	caseItem, err = f.services.Queries.repos.Cases.ByID(f.ctx, caseItem.ID)
	if err != nil {
		t.Fatalf("reload reviewed case: %v", err)
	}
	if caseItem.Status != domain.CaseClientConfirmation {
		t.Fatalf("case status after all approvals = %s", caseItem.Status)
	}

	receipt, err := f.services.Delivery.Confirm(f.ctx, f.principal(f.coordinator), caseItem.ID,
		ConfirmDeliveryInput{VersionID: version.ID, AcceptedBy: "Client Legal Director"},
		RequestMeta{RequestID: "req-confirm"})
	if err != nil {
		t.Fatalf("Delivery.Confirm() error: %v", err)
	}
	if receipt.ReceiptDigest == "" || receipt.CaseID != caseItem.ID {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	caseItem, _ = f.services.Queries.repos.Cases.ByID(f.ctx, caseItem.ID)
	if caseItem.Status != domain.CaseDelivered {
		t.Fatalf("case status after confirmation = %s", caseItem.Status)
	}

	retentionUntil := f.clock.Now().Add(30 * 24 * time.Hour)
	caseItem, err = f.services.Retention.Archive(f.ctx, f.principal(f.coordinator), caseItem.ID,
		retentionUntil, caseItem.Version, RequestMeta{RequestID: "req-archive"})
	if err != nil {
		t.Fatalf("Retention.Archive() error: %v", err)
	}
	if caseItem.Status != domain.CaseArchived || caseItem.RetentionUntil == nil || !caseItem.RetentionUntil.Equal(retentionUntil) {
		t.Fatalf("unexpected archived case: %+v", caseItem)
	}
	f.clock.Advance(31 * 24 * time.Hour)
	certificate, err := f.services.Retention.Destroy(f.ctx, f.principal(f.admin), caseItem.ID,
		DestroyInput{ExpectedVersion: caseItem.Version, ApprovalRef: "APPROVAL-2026-77", Details: "Cryptographic deletion verified"},
		RequestMeta{RequestID: "req-destroy"})
	if err != nil {
		t.Fatalf("Retention.Destroy() error: %v", err)
	}
	if certificate.CertificateDigest == "" || certificate.ApprovedBy != f.admin.ID {
		t.Fatalf("unexpected destruction certificate: %+v", certificate)
	}
	caseItem, _ = f.services.Queries.repos.Cases.ByID(f.ctx, caseItem.ID)
	if caseItem.Status != domain.CaseDestroyed {
		t.Fatalf("case status after destruction = %s", caseItem.Status)
	}

	events, err := f.services.Queries.AuditTrail(f.ctx, f.principal(f.admin), caseItem.ID, "req-audit")
	if err != nil {
		t.Fatalf("AuditTrail() error: %v", err)
	}
	if len(events) < 8 {
		t.Fatalf("audit event count = %d, want at least 8", len(events))
	}
	if err := security.VerifyAuditChain(events); err != nil {
		t.Fatalf("persisted audit chain invalid: %v", err)
	}
}

func TestCaseCreationIsIdempotentAndRequestBound(t *testing.T) {
	f := newFixture(t)
	input := CreateCaseInput{ClientReference: "IDEMP-1", Title: "Arbitration notice", SourceLanguage: "fr",
		TargetLanguage: "en", JurisdictionTimezone: "Europe/Paris", Confidentiality: domain.ConfidentialityConfidential,
		DeadlineAt: f.clock.Now().Add(48 * time.Hour), ChangeWindowEndsAt: f.clock.Now().Add(12 * time.Hour),
		Documents: []DocumentInput{standardDocument("notice.pdf")}}
	meta := RequestMeta{RequestID: "req-idem-1", IdempotencyKey: "idem-case-1", Method: "POST", Path: "/v1/cases"}
	first, err := f.services.Cases.Create(f.ctx, f.principal(f.coordinator), input, meta)
	if err != nil {
		t.Fatalf("first create error: %v", err)
	}
	second, err := f.services.Cases.Create(f.ctx, f.principal(f.coordinator), input, meta)
	if err != nil {
		t.Fatalf("replayed create error: %v", err)
	}
	if !second.Replayed || second.Case.ID != first.Case.ID || len(second.Documents) != 1 {
		t.Fatalf("unexpected replay result: first=%+v second=%+v", first, second)
	}
	changed := input
	changed.Title = "Different request under same key"
	if _, err := f.services.Cases.Create(f.ctx, f.principal(f.coordinator), changed, meta); !errors.Is(err, domain.ErrIdempotency) {
		t.Fatalf("changed replay error = %v, want ErrIdempotency", err)
	}
	page, err := f.services.Queries.Cases(f.ctx, f.principal(f.coordinator), domain.CaseFilter{})
	if err != nil {
		t.Fatalf("Queries.Cases() error: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("idempotent creation stored duplicates: %+v", page)
	}
}

func TestCaseCreationRollbackDoesNotConsumeIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	first := f.createCase(t, []DocumentInput{standardDocument("first.pdf")}, "rollback-reference")
	input := CreateCaseInput{ClientReference: first.Case.ClientReference, Title: "Duplicate reference",
		SourceLanguage: "de", TargetLanguage: "en", JurisdictionTimezone: "Europe/Berlin",
		Confidentiality: domain.ConfidentialityConfidential, DeadlineAt: f.clock.Now().Add(48 * time.Hour),
		ChangeWindowEndsAt: f.clock.Now().Add(10 * time.Hour), Documents: []DocumentInput{standardDocument("duplicate.pdf")}}
	meta := RequestMeta{RequestID: "req-rollback", IdempotencyKey: "rolled-back-key", Method: "POST", Path: "/v1/cases"}
	_, err := f.services.Cases.Create(f.ctx, f.principal(f.coordinator), input, meta)
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate reference error = %v, want ErrConflict", err)
	}
	var count int
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM idempotency_keys WHERE key='rolled-back-key'`).Scan(&count); err != nil {
		t.Fatalf("count idempotency key: %v", err)
	}
	if count != 0 {
		t.Fatalf("failed transaction retained %d idempotency rows", count)
	}
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM documents WHERE name='duplicate.pdf'`).Scan(&count); err != nil {
		t.Fatalf("count duplicate document: %v", err)
	}
	if count != 0 {
		t.Fatalf("failed transaction retained %d document rows", count)
	}
}

func TestUrgentAssignmentPreemptsOrdinaryConflictAtomically(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("ordinary.pdf"), standardDocument("urgent.pdf")}, "urgent")
	start := f.clock.Now().Add(time.Hour)
	first, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: created.Documents[0].ID, AssigneeID: f.translator.ID,
			AssignmentRole: domain.AssignmentTranslator, StartsAt: start, EndsAt: start.Add(6 * time.Hour)},
		RequestMeta{RequestID: "req-ordinary"})
	if err != nil {
		t.Fatalf("ordinary assignment error: %v", err)
	}
	_, err = f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: created.Documents[1].ID, AssigneeID: f.translator.ID,
			AssignmentRole: domain.AssignmentTranslator, StartsAt: start.Add(time.Hour), EndsAt: start.Add(5 * time.Hour)},
		RequestMeta{RequestID: "req-conflict"})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("ordinary overlap error = %v, want ErrConflict", err)
	}
	urgent, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: created.Documents[1].ID, AssigneeID: f.translator.ID,
			AssignmentRole: domain.AssignmentTranslator, StartsAt: start.Add(time.Hour), EndsAt: start.Add(5 * time.Hour), Urgent: true},
		RequestMeta{RequestID: "req-urgent"})
	if err != nil {
		t.Fatalf("urgent assignment error: %v", err)
	}
	if len(urgent.Preempted) != 1 || urgent.Preempted[0].ID != first.Assignment.ID {
		t.Fatalf("urgent result did not identify preempted assignment: %+v", urgent)
	}
	var firstStatus, urgentStatus string
	if err := f.db.SQL().QueryRow(`SELECT status FROM assignments WHERE id=?`, first.Assignment.ID).Scan(&firstStatus); err != nil {
		t.Fatalf("read first assignment status: %v", err)
	}
	if err := f.db.SQL().QueryRow(`SELECT status FROM assignments WHERE id=?`, urgent.Assignment.ID).Scan(&urgentStatus); err != nil {
		t.Fatalf("read urgent assignment status: %v", err)
	}
	if firstStatus != string(domain.AssignmentCancelled) || urgentStatus != string(domain.AssignmentActive) {
		t.Fatalf("assignment statuses first=%s urgent=%s", firstStatus, urgentStatus)
	}
}

// failingAuditAppender delegates to the real writer but returns a persisted
// audit row, then fails on the next Append call. This reproduces the reported
// path where the final audit persistence fails after the document/case state
// has already been mutated within the transaction.
type failingAuditAppender struct {
	real      *AuditWriter
	allow     int
	invoked   int
	failAfter int
	failErr   error
}

func (a *failingAuditAppender) Append(ctx context.Context, q storage.Querier, input AuditInput) (domain.AuditEvent, error) {
	a.invoked++
	if a.invoked > a.failAfter {
		return domain.AuditEvent{}, a.failErr
	}
	return a.real.Append(ctx, q, input)
}

// TestUrgentAssignmentFailureKeepsOriginalScheduleIntact reproduces the
// reported defect: when the final audit persistence fails during an urgent
// preempting assignment, the original ordinary assignment must remain active
// and the document/case status must be unchanged.
func TestUrgentAssignmentFailureKeepsOriginalScheduleIntact(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("ordinary.pdf"), standardDocument("urgent.pdf")}, "urgent-fail")
	start := f.clock.Now().Add(time.Hour)
	first, err := f.services.Assignments.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: created.Documents[0].ID, AssigneeID: f.translator.ID,
			AssignmentRole: domain.AssignmentTranslator, StartsAt: start, EndsAt: start.Add(6 * time.Hour)},
		RequestMeta{RequestID: "req-ordinary-fail"})
	if err != nil {
		t.Fatalf("ordinary assignment error: %v", err)
	}
	ordinaryDocBefore, err := f.services.Queries.repos.Documents.ByID(f.ctx, created.Documents[0].ID)
	if err != nil {
		t.Fatalf("reload ordinary document: %v", err)
	}
	urgentDocBefore, err := f.services.Queries.repos.Documents.ByID(f.ctx, created.Documents[1].ID)
	if err != nil {
		t.Fatalf("reload urgent document: %v", err)
	}
	caseBefore, err := f.services.Queries.repos.Cases.ByID(f.ctx, created.Case.ID)
	if err != nil {
		t.Fatalf("reload case: %v", err)
	}

	// Swap the assignment manager for one whose audit appender fails on the
	// urgent request. The ordinary assignment already wrote its audit event,
	// so we count from the urgent call onward.
	failingManager := &AssignmentManager{
		db:     f.services.Assignments.db,
		clock:  f.services.Assignments.clock,
		repos:  f.services.Assignments.repos,
		access: f.services.Assignments.access,
		audit: &failingAuditAppender{real: f.services.Assignments.audit.(*AuditWriter),
			failAfter: 0, failErr: fmt.Errorf("audit persistence failed")},
	}
	f.services.Assignments = failingManager

	_, err = failingManager.Assign(f.ctx, f.principal(f.coordinator), created.Case.ID,
		AssignInput{DocumentID: created.Documents[1].ID, AssigneeID: f.translator.ID,
			AssignmentRole: domain.AssignmentTranslator, StartsAt: start.Add(time.Hour), EndsAt: start.Add(5 * time.Hour), Urgent: true},
		RequestMeta{RequestID: "req-urgent-fail"})
	if err == nil {
		t.Fatalf("urgent assignment unexpectedly succeeded despite audit failure")
	}

	// The original ordinary assignment must remain active (not cancelled).
	ordinaryAfter, err := f.services.Queries.repos.Documents.ByID(f.ctx, created.Documents[0].ID)
	if err != nil {
		t.Fatalf("reload ordinary document after failure: %v", err)
	}
	urgentAfter, err := f.services.Queries.repos.Documents.ByID(f.ctx, created.Documents[1].ID)
	if err != nil {
		t.Fatalf("reload urgent document after failure: %v", err)
	}
	caseAfter, err := f.services.Queries.repos.Cases.ByID(f.ctx, created.Case.ID)
	if err != nil {
		t.Fatalf("reload case after failure: %v", err)
	}

	var firstStatus string
	if err := f.db.SQL().QueryRow(`SELECT status FROM assignments WHERE id=?`, first.Assignment.ID).Scan(&firstStatus); err != nil {
		t.Fatalf("read first assignment status after failure: %v", err)
	}
	if firstStatus != string(domain.AssignmentActive) {
		t.Fatalf("original assignment status = %s, want active after failed urgent insert", firstStatus)
	}

	// No urgent assignment row should have persisted.
	var urgentCount int
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM assignments WHERE case_id=? AND urgent=1`, created.Case.ID).Scan(&urgentCount); err != nil {
		t.Fatalf("count urgent assignments after failure: %v", err)
	}
	if urgentCount != 0 {
		t.Fatalf("failed urgent transaction retained %d urgent assignment rows", urgentCount)
	}

	if ordinaryAfter.Status != ordinaryDocBefore.Status || ordinaryAfter.Version != ordinaryDocBefore.Version {
		t.Fatalf("ordinary document changed after failed insert: before=%+v after=%+v", ordinaryDocBefore, ordinaryAfter)
	}
	if urgentAfter.Status != urgentDocBefore.Status || urgentAfter.Version != urgentDocBefore.Version {
		t.Fatalf("urgent document changed after failed insert: before=%+v after=%+v", urgentDocBefore, urgentAfter)
	}
	if caseAfter.Status != caseBefore.Status || caseAfter.Version != caseBefore.Version {
		t.Fatalf("case changed after failed insert: before=%+v after=%+v", caseBefore, caseAfter)
	}
}
