package httpapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
)

func TestCancelledTranslationRequestDoesNotPersistWorkflow(t *testing.T) {
	fixture := newHTTPFixture(t)
	services := service.New(fixture.db, fixture.clock, int64(time.Hour/time.Second))
	login, err := services.Auth.Login(context.Background(), "admin@example.invalid", "http-fixture-password", "req-private-login")
	if err != nil {
		t.Fatalf("login admin: %v", err)
	}
	created, err := services.Cases.Create(context.Background(), login.Principal, service.CreateCaseInput{
		ClientReference: "CANCELLED-HTTP-1", Title: "Cancelled submission", SourceLanguage: "zh-CN", TargetLanguage: "en-GB",
		JurisdictionTimezone: "Europe/London", Confidentiality: domain.ConfidentialityRestricted,
		DeadlineAt: fixture.clock.Now().Add(48 * time.Hour), ChangeWindowEndsAt: fixture.clock.Now().Add(12 * time.Hour),
		Documents: []service.DocumentInput{{Name: "cancelled.pdf", Classification: domain.ConfidentialityRestricted, SourceChecksum: "private-source"}},
	}, service.RequestMeta{RequestID: "req-private-case", IdempotencyKey: "private-cancelled-case", Method: "POST", Path: "/v1/cases"})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	document := created.Documents[0]
	if _, err := fixture.db.SQL().Exec(`UPDATE documents SET status='assigned' WHERE id=?`, document.ID); err != nil {
		t.Fatalf("open document for translation: %v", err)
	}

	body := bytes.NewBufferString(`{"content":"translation after disconnect","source_kind":"human","source_label":"","expected_document_head":"","expected_document_version":1}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/documents/"+document.ID+"/versions", body)
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("documentID", document.ID)
	cancelled, cancel := context.WithCancel(req.Context())
	cancel()
	req = req.WithContext(withPrincipal(withRequestID(cancelled, "req-cancelled-workflow"), login.Principal))
	recorder := httptest.NewRecorder()
	server := New(fixture.db, services, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.submitVersion(recorder, req)

	if recorder.Code != 499 {
		t.Fatalf("cancelled submission status=%d body=%s, want 499", recorder.Code, recorder.Body.String())
	}
	var versions int
	var status string
	var head *string
	if err := fixture.db.SQL().QueryRow(`SELECT COUNT(*) FROM translation_versions WHERE document_id=?`, document.ID).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if err := fixture.db.SQL().QueryRow(`SELECT status,head_version_id FROM documents WHERE id=?`, document.ID).Scan(&status, &head); err != nil {
		t.Fatalf("read document: %v", err)
	}
	if versions != 0 || status != string(domain.DocumentAssigned) || head != nil {
		t.Fatalf("cancelled request persisted versions=%d status=%s head=%v", versions, status, head)
	}
}
