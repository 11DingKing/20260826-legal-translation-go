package service

import (
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
)

func TestArchiveQueueFailureRollsBackLifecycle(t *testing.T) {
	f := newFixture(t)
	created := f.createCase(t, []DocumentInput{standardDocument("retention-source.pdf")}, "retention-queue-failure")
	document := created.Documents[0]
	versionID := "ver_private_delivered"
	now := f.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := f.db.SQL().Exec(`INSERT INTO translation_versions(id,document_id,sequence,content,content_checksum,source_kind,
		source_label,status,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, versionID, document.ID, 1,
		"delivered translation", security.ContentDigest("delivered translation"), domain.SourceHuman, "", domain.VersionDelivered,
		f.translator.ID, now); err != nil {
		t.Fatalf("seed delivered version: %v", err)
	}
	if _, err := f.db.SQL().Exec(`UPDATE documents SET status='delivered',head_version_id=?,version=2,updated_at=? WHERE id=?`, versionID, now, document.ID); err != nil {
		t.Fatalf("seed delivered document: %v", err)
	}
	if _, err := f.db.SQL().Exec(`UPDATE cases SET status='delivered',version=2,updated_at=? WHERE id=?`, now, created.Case.ID); err != nil {
		t.Fatalf("seed delivered case: %v", err)
	}
	if _, err := f.db.SQL().Exec(`INSERT INTO client_receipts(id,case_id,version_id,accepted_by,receipt_digest,accepted_at,created_by)
		VALUES(?,?,?,?,?,?,?)`, "rcp_private", created.Case.ID, versionID, "Client Counsel", "private-receipt-digest", now, f.coordinator.ID); err != nil {
		t.Fatalf("seed receipt: %v", err)
	}
	if _, err := f.db.SQL().Exec(`CREATE TRIGGER reject_private_retention BEFORE INSERT ON worker_jobs
		WHEN NEW.kind='retention_due' BEGIN SELECT RAISE(ABORT,'retention queue unavailable'); END`); err != nil {
		t.Fatalf("create retention trigger: %v", err)
	}

	_, err := f.services.Retention.Archive(f.ctx, f.principal(f.coordinator), created.Case.ID,
		f.clock.Now().Add(30*24*time.Hour), 2, RequestMeta{RequestID: "req-private-archive"})
	if err == nil {
		t.Fatal("Archive() succeeded while retention queue rejected the job")
	}
	var status string
	var retention *string
	var jobs, audits int
	if err := f.db.SQL().QueryRow(`SELECT status,retention_until FROM cases WHERE id=?`, created.Case.ID).Scan(&status, &retention); err != nil {
		t.Fatalf("read case after archive failure: %v", err)
	}
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM worker_jobs WHERE kind='retention_due' AND object_id=?`, created.Case.ID).Scan(&jobs); err != nil {
		t.Fatalf("count retention jobs: %v", err)
	}
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM audit_events WHERE case_id=? AND action='case_archive'`, created.Case.ID).Scan(&audits); err != nil {
		t.Fatalf("count archive audits: %v", err)
	}
	if status != string(domain.CaseDelivered) || retention != nil || jobs != 0 || audits != 0 {
		t.Fatalf("failed archive persisted status=%s retention=%v jobs=%d audits=%d", status, retention, jobs, audits)
	}
}
