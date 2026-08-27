package service

import (
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
)

func TestCertificateFailurePreservesArchivedArtifacts(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("destroy-evidence.pdf")}, "destroy-certificate-failure")
	document := created.Documents[0]
	versionID := "ver_private_destroy"
	now := f.clock.Now().UTC().Format(time.RFC3339Nano)
	retention := f.clock.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	if _, err := f.db.SQL().Exec(`INSERT INTO translation_versions(id,document_id,sequence,content,content_checksum,source_kind,
		source_label,status,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, versionID, document.ID, 1,
		"archived evidence", security.ContentDigest("archived evidence"), domain.SourceHuman, "", domain.VersionDelivered,
		f.translator.ID, now); err != nil {
		t.Fatalf("seed archived version: %v", err)
	}
	if _, err := f.db.SQL().Exec(`UPDATE documents SET status='delivered',head_version_id=?,version=2,updated_at=? WHERE id=?`, versionID, now, document.ID); err != nil {
		t.Fatalf("seed archived document: %v", err)
	}
	if _, err := f.db.SQL().Exec(`UPDATE cases SET status='archived',retention_until=?,version=3,updated_at=? WHERE id=?`, retention, now, created.Case.ID); err != nil {
		t.Fatalf("seed archived case: %v", err)
	}
	if _, err := f.db.SQL().Exec(`INSERT INTO client_receipts(id,case_id,version_id,accepted_by,receipt_digest,accepted_at,created_by)
		VALUES(?,?,?,?,?,?,?)`, "rcp_private_destroy", created.Case.ID, versionID, "Client Counsel", "private-destroy-receipt", now, f.coordinator.ID); err != nil {
		t.Fatalf("seed archived receipt: %v", err)
	}
	if _, err := f.db.SQL().Exec(`CREATE TRIGGER reject_private_certificate BEFORE INSERT ON destruction_certificates
		BEGIN SELECT RAISE(ABORT,'certificate signer unavailable'); END`); err != nil {
		t.Fatalf("create certificate trigger: %v", err)
	}

	_, err := f.services.Retention.Destroy(f.ctx, f.principal(f.admin), created.Case.ID,
		DestroyInput{ExpectedVersion: 3, ApprovalRef: "APPROVAL-PRIVATE", Details: "verified deletion"}, RequestMeta{RequestID: "req-private-destroy"})
	if err == nil {
		t.Fatal("Destroy() succeeded while certificate persistence was rejected")
	}
	var status string
	var documents, versions, receipts, certificates int
	if err := f.db.SQL().QueryRow(`SELECT status FROM cases WHERE id=?`, created.Case.ID).Scan(&status); err != nil {
		t.Fatalf("read case state: %v", err)
	}
	for query, target := range map[string]*int{
		`SELECT COUNT(*) FROM documents WHERE case_id='` + created.Case.ID + `'`:                &documents,
		`SELECT COUNT(*) FROM translation_versions WHERE id='` + versionID + `'`:                &versions,
		`SELECT COUNT(*) FROM client_receipts WHERE case_id='` + created.Case.ID + `'`:          &receipts,
		`SELECT COUNT(*) FROM destruction_certificates WHERE case_id='` + created.Case.ID + `'`: &certificates,
	} {
		if err := f.db.SQL().QueryRow(query).Scan(target); err != nil {
			t.Fatalf("count destruction evidence: %v", err)
		}
	}
	if status != string(domain.CaseArchived) || documents != 1 || versions != 1 || receipts != 1 || certificates != 0 {
		t.Fatalf("certificate failure state=%s documents=%d versions=%d receipts=%d certificates=%d", status, documents, versions, receipts, certificates)
	}
}
