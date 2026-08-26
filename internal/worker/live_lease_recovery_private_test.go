package worker

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

func TestStartupDoesNotStealLiveWorkerLease(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "live-lease.db"))
	if err != nil {
		t.Fatalf("storage.Open() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate() error: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	jobs := repository.NewJobs(db.SQL())
	job := domain.Job{ID: "job_private_live_lease", Kind: "private_probe", ObjectID: "case-private",
		Payload: `{}`, Status: domain.JobPending, MaxAttempts: 5, RunAfter: clk.Now(), CreatedAt: clk.Now(), UpdatedAt: clk.Now()}
	if err := jobs.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue() error: %v", err)
	}
	claimed, err := jobs.Claim(ctx, "owner-a", clk.Now(), time.Hour)
	if err != nil {
		t.Fatalf("owner-a Claim() error: %v", err)
	}
	if claimed.LeaseUntil == nil || !claimed.LeaseUntil.After(clk.Now()) {
		t.Fatalf("owner-a lease is not live: %+v", claimed)
	}

	processed := make(chan struct{}, 1)
	runner, err := NewRunner(db, clk, slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config{Poll: 10 * time.Millisecond, Lease: time.Minute, Concurrency: 1, Owner: "owner-b"},
		map[string]Handler{"private_probe": HandlerFunc(func(context.Context, domain.Job) error { processed <- struct{}{}; return nil })})
	if err != nil {
		t.Fatalf("NewRunner() error: %v", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- runner.Run(runCtx) }()
	select {
	case <-processed:
	case <-time.After(150 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Runner.Run() error: %v", err)
	}
	after, err := jobs.ByID(ctx, job.ID)
	if err != nil {
		t.Fatalf("Jobs.ByID() error: %v", err)
	}
	if after.Status != domain.JobRunning || after.LeaseOwner != "owner-a" || after.Attempts != 1 {
		t.Fatalf("startup stole live lease: status=%s owner=%s attempts=%d", after.Status, after.LeaseOwner, after.Attempts)
	}
}
