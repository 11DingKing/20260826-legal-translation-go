package worker

import (
	"context"
	"errors"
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

func TestFailedDeadlineEscalationRemainsRetryable(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "deadline-delivery.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	jobs := repository.NewJobs(db.SQL())
	job := domain.Job{ID: "job_private_deadline", Kind: "deadline_escalation", ObjectID: "cas_private_deadline",
		Payload: `{"case_id":"cas_private_deadline"}`, Status: domain.JobPending, MaxAttempts: 3,
		RunAfter: clk.Now(), CreatedAt: clk.Now(), UpdatedAt: clk.Now()}
	if err := jobs.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue deadline job: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner, err := NewRunner(db, clk, logger, Config{Poll: time.Millisecond, Lease: time.Minute,
		Concurrency: 1, Owner: "private-deadline-worker"}, map[string]Handler{
		"deadline_escalation": HandlerFunc(func(context.Context, domain.Job) error {
			return errors.New("cross-region notification unavailable")
		}),
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	worked, processErr := runner.ProcessOne(ctx, "private-deadline-worker-0")
	stored, readErr := jobs.ByID(ctx, job.ID)
	if readErr != nil {
		t.Fatalf("read processed job: %v", readErr)
	}
	var retryAttempts int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM retry_attempts WHERE job_id=?`, job.ID).Scan(&retryAttempts); err != nil {
		t.Fatalf("count retry attempts: %v", err)
	}
	if processErr != nil || !worked || stored.Status != domain.JobRetry || stored.LeaseOwner != "" || retryAttempts != 1 {
		t.Fatalf("failed deadline delivery result worked=%v error=%v status=%s owner=%q retries=%d",
			worked, processErr, stored.Status, stored.LeaseOwner, retryAttempts)
	}
}
