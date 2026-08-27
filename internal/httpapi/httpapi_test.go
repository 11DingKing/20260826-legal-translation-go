package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type httpFixture struct {
	db      *storage.Database
	handler http.Handler
	clock   *clock.Fake
}

func newHTTPFixture(t *testing.T) *httpFixture {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatalf("storage.Open() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate() error: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC))
	services := service.New(db, clk, int64(time.Hour/time.Second))
	if _, err := services.Auth.BootstrapAdmin(ctx, "admin@example.invalid", "http-fixture-password"); err != nil {
		t.Fatalf("BootstrapAdmin() error: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &httpFixture{db: db, handler: New(db, services, logger).Handler(), clock: clk}
}

func request(t *testing.T, handler http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch value := body.(type) {
		case string:
			reader = strings.NewReader(value)
		default:
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("json.Marshal(request) error: %v", err)
			}
			reader = bytes.NewReader(raw)
		}
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func loginToken(t *testing.T, fixture *httpFixture) string {
	t.Helper()
	response := request(t, fixture.handler, http.MethodPost, "/v1/auth/login", map[string]string{
		"email": "admin@example.invalid", "password": "http-fixture-password",
	}, map[string]string{"X-Request-ID": "req-login-http"})
	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", response.Code, response.Body.String())
	}
	var result struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if result.Token == "" {
		t.Fatal("login response omitted token")
	}
	return result.Token
}

func TestHealthReadinessAndRequestIDContracts(t *testing.T) {
	fixture := newHTTPFixture(t)
	health := request(t, fixture.handler, http.MethodGet, "/healthz", nil, nil)
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"alive"`) {
		t.Fatalf("health response status=%d body=%s", health.Code, health.Body.String())
	}
	if id := health.Header().Get("X-Request-ID"); !strings.HasPrefix(id, "req_") {
		t.Fatalf("generated request ID = %q", id)
	}
	ready := request(t, fixture.handler, http.MethodGet, "/readyz", nil, map[string]string{"X-Request-ID": "client-request-77"})
	if ready.Code != http.StatusOK || !strings.Contains(ready.Body.String(), `"schema_version":3`) {
		t.Fatalf("ready response status=%d body=%s", ready.Code, ready.Body.String())
	}
	if got := ready.Header().Get("X-Request-ID"); got != "client-request-77" {
		t.Fatalf("response request ID = %q, want client value", got)
	}
	if err := fixture.db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	unready := request(t, fixture.handler, http.MethodGet, "/readyz", nil, nil)
	if unready.Code != http.StatusServiceUnavailable || !strings.Contains(unready.Body.String(), `"ready":false`) {
		t.Fatalf("unready response status=%d body=%s", unready.Code, unready.Body.String())
	}
}

func TestAuthenticationHTTPContractIncludesRevocation(t *testing.T) {
	fixture := newHTTPFixture(t)
	unauthorized := request(t, fixture.handler, http.MethodGet, "/v1/auth/me", nil, nil)
	if unauthorized.Code != http.StatusUnauthorized || !strings.Contains(unauthorized.Body.String(), `"code":"unauthorized"`) {
		t.Fatalf("unauthorized response status=%d body=%s", unauthorized.Code, unauthorized.Body.String())
	}
	malformed := request(t, fixture.handler, http.MethodPost, "/v1/auth/login", `{"email":"admin@example.invalid","password":"x","extra":true}`, nil)
	if malformed.Code != http.StatusBadRequest || !strings.Contains(malformed.Body.String(), "unknown field") {
		t.Fatalf("malformed login status=%d body=%s", malformed.Code, malformed.Body.String())
	}
	wrong := request(t, fixture.handler, http.MethodPost, "/v1/auth/login", map[string]string{
		"email": "admin@example.invalid", "password": "wrong-password-value",
	}, nil)
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d body=%s", wrong.Code, wrong.Body.String())
	}
	token := loginToken(t, fixture)
	headers := map[string]string{"Authorization": "Bearer " + token}
	me := request(t, fixture.handler, http.MethodGet, "/v1/auth/me", nil, headers)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"role":"compliance_admin"`) {
		t.Fatalf("me response status=%d body=%s", me.Code, me.Body.String())
	}
	logout := request(t, fixture.handler, http.MethodPost, "/v1/auth/logout", nil, headers)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", logout.Code, logout.Body.String())
	}
	revoked := request(t, fixture.handler, http.MethodGet, "/v1/auth/me", nil, headers)
	if revoked.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status=%d body=%s", revoked.Code, revoked.Body.String())
	}
}

func TestCaseHTTPCreateReplayListAndRead(t *testing.T) {
	fixture := newHTTPFixture(t)
	token := loginToken(t, fixture)
	headers := map[string]string{
		"Authorization":   "Bearer " + token,
		"Idempotency-Key": "http-case-1",
		"X-Request-ID":    "req-http-case",
	}
	body := map[string]any{
		"client_reference":      "HTTP-CLIENT-1",
		"title":                 "Cross-border legal opinion",
		"source_language":       "zh-CN",
		"target_language":       "en-GB",
		"jurisdiction_timezone": "Europe/London",
		"confidentiality":       "restricted",
		"deadline_at":           fixture.clock.Now().Add(48 * time.Hour),
		"change_window_ends_at": fixture.clock.Now().Add(12 * time.Hour),
		"documents":             []map[string]any{{"name": "opinion.pdf", "classification": "restricted", "source_checksum": "abc123"}},
	}
	created := request(t, fixture.handler, http.MethodPost, "/v1/cases", body, headers)
	if created.Code != http.StatusCreated {
		t.Fatalf("create case status=%d body=%s", created.Code, created.Body.String())
	}
	var result struct {
		Case struct {
			ID string `json:"id"`
		} `json:"case"`
		Replayed bool `json:"replayed"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if result.Case.ID == "" || result.Replayed {
		t.Fatalf("unexpected create result: %+v", result)
	}
	replayed := request(t, fixture.handler, http.MethodPost, "/v1/cases", body, headers)
	if replayed.Code != http.StatusOK || !strings.Contains(replayed.Body.String(), `"replayed":true`) {
		t.Fatalf("replay status=%d body=%s", replayed.Code, replayed.Body.String())
	}
	list := request(t, fixture.handler, http.MethodGet, "/v1/cases?limit=10&sort=deadline_desc", nil, headers)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"total":1`) {
		t.Fatalf("list status=%d body=%s", list.Code, list.Body.String())
	}
	read := request(t, fixture.handler, http.MethodGet, "/v1/cases/"+result.Case.ID, nil, headers)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "opinion.pdf") {
		t.Fatalf("read status=%d body=%s", read.Code, read.Body.String())
	}
}

func TestHTTPErrorMappingStableCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{err: &domain.FieldError{Field: "title", Problem: "required"}, status: 400, code: "invalid_request"},
		{err: domain.ErrUnauthorized, status: 401, code: "unauthorized"},
		{err: domain.ErrForbidden, status: 403, code: "forbidden"},
		{err: domain.ErrNotFound, status: 404, code: "not_found"},
		{err: domain.ErrConflict, status: 409, code: "conflict"},
		{err: domain.ErrVersionConflict, status: 409, code: "version_conflict"},
		{err: domain.ErrCapacity, status: 409, code: "capacity_exceeded"},
		{err: domain.ErrUnavailable, status: 503, code: "dependency_unavailable"},
	}
	for _, test := range tests {
		status, code, message := mapError(test.err)
		if status != test.status || code != test.code || message == "" {
			t.Errorf("mapError(%v) = %d/%s/%q, want %d/%s/nonempty", test.err, status, code, message, test.status, test.code)
		}
	}
}
