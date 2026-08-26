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

func TestRejectedReceiptLeavesApprovedArtifactsUntouched(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "receipt-atomicity.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repos := NewRepositories(db)
	coordinator := domain.User{ID: "usr_receipt_coordinator", Email: "receipt-coordinator@example.invalid",
		DisplayName: "Receipt Coordinator", Role: domain.RoleCoordinator, PasswordHash: "unused-private-hash",
		Active: true, Capacity: 8, Timezone: "Europe/London", Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := repos.Users.Create(ctx, coordinator); err != nil {
		t.Fatalf("create coordinator: %v", err)
	}
	caseItem := domain.Case{ID: "cas_receipt_atomic", ClientReference: "PRIVATE-RECEIPT-ATOMIC",
		Title: "Signed convention translation", SourceLanguage: "fr-FR", TargetLanguage: "en-GB",
		JurisdictionTimezone: "Europe/London", Confidentiality: domain.ConfidentialityConfidential,
		Status: domain.CaseClientConfirmation, DeadlineAt: now.Add(48 * time.Hour),
		ChangeWindowEndsAt: now.Add(8 * time.Hour), CoordinatorID: coordinator.ID, Version: 7,
		CreatedAt: now, UpdatedAt: now}
	if err := repos.Cases.Create(ctx, caseItem); err != nil {
		t.Fatalf("create case: %v", err)
	}
	if err := repos.Cases.AddMember(ctx, caseItem.ID, coordinator.ID, coordinator.Role, coordinator.ID,
		timestampValue(now), nil); err != nil {
		t.Fatalf("add coordinator membership: %v", err)
	}
	document := domain.Document{ID: "doc_receipt_atomic", CaseID: caseItem.ID, Name: "convention.pdf",
		Classification: domain.ConfidentialityConfidential, Status: domain.DocumentApproved,
		SourceChecksum: security.ContentDigest("private", "receipt-document"), Version: 4,
		CreatedAt: now, UpdatedAt: now}
	if err := repos.Documents.Create(ctx, document); err != nil {
		t.Fatalf("create approved document: %v", err)
	}
	version := domain.TranslationVersion{ID: "ver_receipt_atomic", DocumentID: document.ID, Sequence: 1,
		Content: "Approved bilingual convention", ContentChecksum: security.ContentDigest("private", "receipt-version"),
		SourceKind: domain.SourceHuman, Status: domain.VersionApproved, CreatedBy: coordinator.ID, CreatedAt: now}
	if err := repos.Versions.Create(ctx, version); err != nil {
		t.Fatalf("create approved version: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `UPDATE documents SET head_version_id=? WHERE id=?`, version.ID, document.ID); err != nil {
		t.Fatalf("attach approved head version: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `CREATE TRIGGER reject_private_receipt BEFORE INSERT ON client_receipts
		BEGIN SELECT RAISE(ABORT, 'receipt ledger unavailable'); END`); err != nil {
		t.Fatalf("install receipt failure trigger: %v", err)
	}
	services := New(db, clock.NewFake(now), int64(time.Hour/time.Second))
	principal := domain.Principal{UserID: coordinator.ID, Role: coordinator.Role,
		Email: coordinator.Email, SessionID: "receipt-coordinator-session"}
	_, err = services.Delivery.Confirm(ctx, principal, caseItem.ID,
		ConfirmDeliveryInput{VersionID: version.ID, AcceptedBy: "Client Legal Director"},
		RequestMeta{RequestID: "req-private-receipt"})
	if err == nil {
		t.Fatal("delivery confirmation unexpectedly succeeded without a receipt")
	}
	var receiptCount int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM client_receipts WHERE case_id=?`, caseItem.ID).Scan(&receiptCount); err != nil {
		t.Fatalf("count receipts: %v", err)
	}
	if receiptCount != 0 {
		t.Fatalf("failed confirmation persisted %d receipts", receiptCount)
	}
	var caseStatus, documentStatus, versionStatus string
	if err := db.SQL().QueryRowContext(ctx, `SELECT status FROM cases WHERE id=?`, caseItem.ID).Scan(&caseStatus); err != nil {
		t.Fatalf("read case status: %v", err)
	}
	if err := db.SQL().QueryRowContext(ctx, `SELECT status FROM documents WHERE id=?`, document.ID).Scan(&documentStatus); err != nil {
		t.Fatalf("read document status: %v", err)
	}
	if err := db.SQL().QueryRowContext(ctx, `SELECT status FROM translation_versions WHERE id=?`, version.ID).Scan(&versionStatus); err != nil {
		t.Fatalf("read version status: %v", err)
	}
	if caseStatus != string(domain.CaseClientConfirmation) || documentStatus != string(domain.DocumentApproved) || versionStatus != string(domain.VersionApproved) {
		t.Fatalf("failed confirmation states case=%s document=%s version=%s", caseStatus, documentStatus, versionStatus)
	}
}
