package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type workerFixture struct {
	db    *storage.Database
	clock *clock.Fake
	jobs  *repository.Jobs
}

func newWorkerFixture(t *testing.T) *workerFixture {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatalf("storage.Open() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate() error: %v", err)
	}
	return &workerFixture{db: db, clock: clock.NewFake(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)),
		jobs: repository.NewJobs(db.SQL())}
}

func (f *workerFixture) enqueue(t *testing.T, id, kind string, attempts int) domain.Job {
	t.Helper()
	job := domain.Job{ID: id, Kind: kind, ObjectID: "cas_1", Payload: `{}`, Status: domain.JobPending,
		MaxAttempts: attempts, RunAfter: f.clock.Now(), CreatedAt: f.clock.Now(), UpdatedAt: f.clock.Now()}
	if err := f.jobs.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("Jobs.Enqueue() error: %v", err)
	}
	return job
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestProcessOneCompletesSuccessfulPersistentJob(t *testing.T) {
	fixture := newWorkerFixture(t)
	fixture.enqueue(t, "job_success", "success", 3)
	called := 0
	runner, err := NewRunner(fixture.db, fixture.clock, testLogger(), Config{Poll: time.Millisecond,
		Lease: time.Second, Concurrency: 1, Owner: "worker-test"}, map[string]Handler{
		"success": HandlerFunc(func(ctx context.Context, job domain.Job) error {
			called++
			if job.Attempts != 1 || job.LeaseOwner != "worker-test-0" {
				t.Fatalf("claimed job = %+v", job)
			}
			return nil
		}),
	})
	if err != nil {
		t.Fatalf("NewRunner() error: %v", err)
	}
	worked, err := runner.ProcessOne(context.Background(), "worker-test-0")
	if err != nil || !worked {
		t.Fatalf("ProcessOne() = worked %v error %v", worked, err)
	}
	if called != 1 {
		t.Fatalf("handler calls = %d, want 1", called)
	}
	stored, err := fixture.jobs.ByID(context.Background(), "job_success")
	if err != nil {
		t.Fatalf("Jobs.ByID() error: %v", err)
	}
	if stored.Status != domain.JobSucceeded || stored.LeaseOwner != "" || stored.Attempts != 1 {
		t.Fatalf("stored successful job = %+v", stored)
	}
}

func TestProcessOnePersistsRetriesThenPermanentFailure(t *testing.T) {
	fixture := newWorkerFixture(t)
	fixture.enqueue(t, "job_failure", "failure", 2)
	wantFailure := errors.New("remote legal archive unavailable")
	runner, err := NewRunner(fixture.db, fixture.clock, testLogger(), Config{Poll: time.Millisecond,
		Lease: time.Second, Concurrency: 1, Owner: "worker-failure"}, map[string]Handler{
		"failure": HandlerFunc(func(context.Context, domain.Job) error { return wantFailure }),
	})
	if err != nil {
		t.Fatalf("NewRunner() error: %v", err)
	}
	worked, err := runner.ProcessOne(context.Background(), "worker-failure-0")
	if err != nil || !worked {
		t.Fatalf("first ProcessOne() worked=%v error=%v", worked, err)
	}
	first, err := fixture.jobs.ByID(context.Background(), "job_failure")
	if err != nil {
		t.Fatalf("read first failure: %v", err)
	}
	if first.Status != domain.JobRetry || first.Attempts != 1 || first.LastError != wantFailure.Error() {
		t.Fatalf("job after first failure = %+v", first)
	}
	fixture.clock.Advance(backoff(first.Attempts))
	worked, err = runner.ProcessOne(context.Background(), "worker-failure-0")
	if err != nil || !worked {
		t.Fatalf("second ProcessOne() worked=%v error=%v", worked, err)
	}
	second, err := fixture.jobs.ByID(context.Background(), "job_failure")
	if err != nil {
		t.Fatalf("read second failure: %v", err)
	}
	if second.Status != domain.JobPermanentFailure || second.Attempts != 2 || second.LeaseOwner != "" {
		t.Fatalf("job after permanent failure = %+v", second)
	}
	var attempts int
	if err := fixture.db.SQL().QueryRow(`SELECT COUNT(*) FROM retry_attempts WHERE job_id='job_failure'`).Scan(&attempts); err != nil {
		t.Fatalf("count retry attempts: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("retry attempt rows = %d, want 2", attempts)
	}
}

func TestProcessOneWithoutRegisteredHandlerFailsDurably(t *testing.T) {
	fixture := newWorkerFixture(t)
	fixture.enqueue(t, "job_unknown", "unknown", 1)
	runner, err := NewRunner(fixture.db, fixture.clock, testLogger(), Config{Poll: time.Millisecond,
		Lease: time.Second, Concurrency: 1, Owner: "worker-unknown"}, map[string]Handler{})
	if err != nil {
		t.Fatalf("NewRunner() error: %v", err)
	}
	worked, err := runner.ProcessOne(context.Background(), "worker-unknown-0")
	if err != nil || !worked {
		t.Fatalf("ProcessOne() worked=%v error=%v", worked, err)
	}
	stored, err := fixture.jobs.ByID(context.Background(), "job_unknown")
	if err != nil {
		t.Fatalf("read unknown job: %v", err)
	}
	if stored.Status != domain.JobPermanentFailure || !strings.Contains(stored.LastError, "no handler registered") {
		t.Fatalf("unknown job = %+v", stored)
	}
}

func TestRecoverExpiredLeaseMakesJobClaimableAfterRestart(t *testing.T) {
	fixture := newWorkerFixture(t)
	fixture.enqueue(t, "job_recover", "success", 3)
	claimed, err := fixture.jobs.Claim(context.Background(), "dead-worker", fixture.clock.Now(), time.Minute)
	if err != nil {
		t.Fatalf("initial claim error: %v", err)
	}
	if claimed.Status != domain.JobRunning {
		t.Fatalf("claimed status = %s", claimed.Status)
	}
	fixture.clock.Advance(2 * time.Minute)
	count, err := fixture.jobs.RecoverExpired(context.Background(), fixture.clock.Now())
	if err != nil {
		t.Fatalf("RecoverExpired() error: %v", err)
	}
	if count != 1 {
		t.Fatalf("recovered count = %d, want 1", count)
	}
	reclaimed, err := fixture.jobs.Claim(context.Background(), "new-worker", fixture.clock.Now(), time.Minute)
	if err != nil {
		t.Fatalf("reclaim error: %v", err)
	}
	if reclaimed.LeaseOwner != "new-worker" || reclaimed.Attempts != 2 {
		t.Fatalf("reclaimed job = %+v", reclaimed)
	}
}

func TestProcessOneDeliveryFailureStaysRecoverable(t *testing.T) {
	fixture := newWorkerFixture(t)
	fixture.enqueue(t, "job_escalation", "deadline_escalation", 2)
	wantFailure := errors.New("escalation channel temporarily unavailable")
	called := 0
	runner, err := NewRunner(fixture.db, fixture.clock, testLogger(), Config{Poll: time.Millisecond,
		Lease: time.Second, Concurrency: 1, Owner: "worker-escalation"}, map[string]Handler{
		"deadline_escalation": HandlerFunc(func(context.Context, domain.Job) error {
			called++
			return wantFailure
		}),
	})
	if err != nil {
		t.Fatalf("NewRunner() error: %v", err)
	}
	worked, err := runner.ProcessOne(context.Background(), "worker-escalation-0")
	if err != nil || !worked {
		t.Fatalf("ProcessOne() worked=%v error=%v", worked, err)
	}
	stored, err := fixture.jobs.ByID(context.Background(), "job_escalation")
	if err != nil {
		t.Fatalf("read escalation job: %v", err)
	}
	if stored.Status != domain.JobRetry || stored.Attempts != 1 || stored.LeaseOwner != "" ||
		stored.LastError != wantFailure.Error() {
		t.Fatalf("escalation job after failure = %+v", stored)
	}
	var attempts int
	if err := fixture.db.SQL().QueryRow(`SELECT COUNT(*) FROM retry_attempts WHERE job_id='job_escalation'`).Scan(&attempts); err != nil {
		t.Fatalf("count retry attempts: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("retry attempt rows = %d, want 1", attempts)
	}
	fixture.clock.Advance(backoff(stored.Attempts))
	reclaimed, err := fixture.jobs.Claim(context.Background(), "worker-restart", fixture.clock.Now(), time.Minute)
	if err != nil {
		t.Fatalf("reclaim after restart: %v", err)
	}
	if reclaimed.ID != "job_escalation" || reclaimed.Attempts != 2 {
		t.Fatalf("reclaimed job = %+v", reclaimed)
	}
	if called != 1 {
		t.Fatalf("handler calls = %d, want 1", called)
	}
}

func TestNewRunnerValidatesConfiguration(t *testing.T) {
	fixture := newWorkerFixture(t)
	tests := []Config{
		{Poll: 0, Lease: time.Second, Concurrency: 1},
		{Poll: time.Second, Lease: time.Second, Concurrency: 1},
		{Poll: time.Millisecond, Lease: time.Second, Concurrency: 0},
		{Poll: time.Millisecond, Lease: time.Second, Concurrency: 33},
	}
	for _, cfg := range tests {
		if _, err := NewRunner(fixture.db, fixture.clock, testLogger(), cfg, map[string]Handler{}); err == nil {
			t.Errorf("NewRunner(%+v) unexpectedly succeeded", cfg)
		}
	}
	if _, err := NewRunner(fixture.db, fixture.clock, testLogger(), Config{Poll: time.Millisecond,
		Lease: time.Second, Concurrency: 1}, map[string]Handler{"": HandlerFunc(func(context.Context, domain.Job) error { return nil })}); err == nil {
		t.Fatal("NewRunner() accepted empty handler kind")
	}
}

func TestBackoffIsBoundedExponential(t *testing.T) {
	t.Parallel()
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: -1, want: time.Second},
		{attempt: 0, want: time.Second},
		{attempt: 1, want: time.Second},
		{attempt: 2, want: 2 * time.Second},
		{attempt: 3, want: 4 * time.Second},
		{attempt: 8, want: 128 * time.Second},
		{attempt: 20, want: 128 * time.Second},
	}
	for _, test := range tests {
		if got := backoff(test.attempt); got != test.want {
			t.Errorf("backoff(%d) = %v, want %v", test.attempt, got, test.want)
		}
	}
}
