package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

func TestUrgentAssignmentAuditFailurePreservesExistingSchedule(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "urgent-atomicity.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	services := New(db, clk, int64(time.Hour/time.Second))
	admin, err := services.Auth.BootstrapAdmin(ctx, "atomic-admin@example.invalid", "private-atomic-password")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	adminPrincipal := domain.Principal{UserID: admin.ID, Role: admin.Role, Email: admin.Email, SessionID: "atomic-admin-session"}
	coordinator, err := services.Auth.CreateUser(ctx, adminPrincipal, domain.User{Email: "atomic-coordinator@example.invalid",
		DisplayName: "Atomic Coordinator", Role: domain.RoleCoordinator, Capacity: 8, Timezone: "Europe/London"},
		"private-atomic-password", "req-private-create-coordinator")
	if err != nil {
		t.Fatalf("create coordinator: %v", err)
	}
	translator, err := services.Auth.CreateUser(ctx, adminPrincipal, domain.User{Email: "atomic-translator@example.invalid",
		DisplayName: "Atomic Translator", Role: domain.RoleTranslator, Capacity: 2, Timezone: "Asia/Shanghai"},
		"private-atomic-password", "req-private-create-translator")
	if err != nil {
		t.Fatalf("create translator: %v", err)
	}
	coordinatorPrincipal := domain.Principal{UserID: coordinator.ID, Role: coordinator.Role,
		Email: coordinator.Email, SessionID: "atomic-coordinator-session"}
	created, err := services.Cases.Create(ctx, coordinatorPrincipal, CreateCaseInput{
		ClientReference: "PRIVATE-URGENT-ATOMIC", Title: "Urgent treaty translation", SourceLanguage: "zh-CN",
		TargetLanguage: "en-GB", JurisdictionTimezone: "Europe/London",
		Confidentiality: domain.ConfidentialityConfidential, DeadlineAt: clk.Now().Add(48 * time.Hour),
		ChangeWindowEndsAt: clk.Now().Add(12 * time.Hour), Documents: []DocumentInput{
			{Name: "ordinary.pdf", Classification: domain.ConfidentialityConfidential,
				SourceChecksum: security.ContentDigest("private", "ordinary")},
			{Name: "urgent.pdf", Classification: domain.ConfidentialityConfidential,
				SourceChecksum: security.ContentDigest("private", "urgent")},
		},
	}, RequestMeta{RequestID: "req-private-case", IdempotencyKey: "private-urgent-atomic",
		Method: "POST", Path: "/v1/cases"})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	start := clk.Now().Add(time.Hour)
	ordinary, err := services.Assignments.Assign(ctx, coordinatorPrincipal, created.Case.ID, AssignInput{
		DocumentID: created.Documents[0].ID, AssigneeID: translator.ID, AssignmentRole: domain.AssignmentTranslator,
		StartsAt: start, EndsAt: start.Add(8 * time.Hour),
	}, RequestMeta{RequestID: "req-private-ordinary"})
	if err != nil {
		t.Fatalf("create ordinary assignment: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `CREATE TRIGGER reject_private_urgent_audit BEFORE INSERT ON audit_events
		WHEN NEW.action='assignment_create' AND NEW.request_id='req-private-urgent'
		BEGIN SELECT RAISE(ABORT, 'audit sink unavailable'); END`); err != nil {
		t.Fatalf("install audit failure trigger: %v", err)
	}
	_, err = services.Assignments.Assign(ctx, coordinatorPrincipal, created.Case.ID, AssignInput{
		DocumentID: created.Documents[1].ID, AssigneeID: translator.ID, AssignmentRole: domain.AssignmentTranslator,
		StartsAt: start.Add(time.Hour), EndsAt: start.Add(6 * time.Hour), Urgent: true,
	}, RequestMeta{RequestID: "req-private-urgent"})
	if err == nil {
		t.Fatal("urgent assignment unexpectedly succeeded when audit persistence failed")
	}
	var originalStatus string
	if err := db.SQL().QueryRowContext(ctx, `SELECT status FROM assignments WHERE id=?`, ordinary.Assignment.ID).Scan(&originalStatus); err != nil {
		t.Fatalf("read original assignment: %v", err)
	}
	if originalStatus != string(domain.AssignmentActive) {
		t.Fatalf("original assignment status = %s, want %s", originalStatus, domain.AssignmentActive)
	}
	var urgentAssignments int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM assignments WHERE document_id=?`, created.Documents[1].ID).Scan(&urgentAssignments); err != nil {
		t.Fatalf("count urgent assignments: %v", err)
	}
	if urgentAssignments != 0 {
		t.Fatalf("failed urgent request persisted %d assignments", urgentAssignments)
	}
	var documentStatus string
	if err := db.SQL().QueryRowContext(ctx, `SELECT status FROM documents WHERE id=?`, created.Documents[1].ID).Scan(&documentStatus); err != nil {
		t.Fatalf("read urgent document: %v", err)
	}
	if documentStatus != string(domain.DocumentPending) {
		t.Fatalf("urgent document status = %s, want %s", documentStatus, domain.DocumentPending)
	}
}
