package worker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Handler interface {
	Handle(context.Context, domain.Job) error
}

type HandlerFunc func(context.Context, domain.Job) error

func (f HandlerFunc) Handle(ctx context.Context, job domain.Job) error { return f(ctx, job) }

type Runner struct {
	db          *storage.Database
	jobs        *repository.Jobs
	clock       clock.Clock
	logger      *slog.Logger
	poll        time.Duration
	lease       time.Duration
	concurrency int
	owner       string
	handlers    map[string]Handler
}

type Config struct {
	Poll        time.Duration
	Lease       time.Duration
	Concurrency int
	Owner       string
}

func NewRunner(db *storage.Database, clk clock.Clock, logger *slog.Logger, cfg Config, handlers map[string]Handler) (*Runner, error) {
	if cfg.Poll <= 0 || cfg.Lease <= cfg.Poll {
		return nil, errors.New("worker lease must exceed positive poll interval")
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > 32 {
		return nil, errors.New("worker concurrency must be between 1 and 32")
	}
	if cfg.Owner == "" {
		var err error
		cfg.Owner, err = security.NewID("wrk")
		if err != nil {
			return nil, err
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	copyHandlers := make(map[string]Handler, len(handlers))
	for kind, handler := range handlers {
		if kind == "" || handler == nil {
			return nil, errors.New("worker handlers require kind and implementation")
		}
		copyHandlers[kind] = handler
	}
	return &Runner{db: db, jobs: repository.NewJobs(db.SQL()), clock: clk, logger: logger,
		poll: cfg.Poll, lease: cfg.Lease, concurrency: cfg.Concurrency, owner: cfg.Owner, handlers: copyHandlers}, nil
}

func (r *Runner) Run(ctx context.Context) error {
	if _, err := r.jobs.RecoverExpired(ctx, r.clock.Now()); err != nil {
		return fmt.Errorf("recover worker leases: %w", err)
	}
	var wg sync.WaitGroup
	for index := 0; index < r.concurrency; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			r.loop(ctx, fmt.Sprintf("%s-%d", r.owner, index))
		}(index)
	}
	<-ctx.Done()
	wg.Wait()
	return nil
}

func (r *Runner) loop(ctx context.Context, owner string) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			worked, err := r.ProcessOne(ctx, owner)
			if err != nil && !errors.Is(err, domain.ErrNotFound) && !errors.Is(err, domain.ErrConflict) && !errors.Is(err, context.Canceled) {
				r.logger.ErrorContext(ctx, "worker iteration failed", "owner", owner, "error", err)
			}
			delay := r.poll
			if worked {
				delay = 0
			}
			timer.Reset(delay)
		}
	}
}

func (r *Runner) ProcessOne(ctx context.Context, owner string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	job, err := r.jobs.Claim(ctx, owner, r.clock.Now(), r.lease)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrConflict) {
			return false, err
		}
		return false, fmt.Errorf("claim worker job: %w", err)
	}
	delivery := job.Kind == "deadline_escalation" || job.Kind == "retention_due"
	handler, ok := r.handlers[job.Kind]
	if !ok {
		err = fmt.Errorf("no handler registered for job kind %q", job.Kind)
	} else {
		err = handler.Handle(ctx, job)
	}
	now := r.clock.Now()
	if err == nil {
		// Acknowledge delivery only after the handler succeeds. Acknowledging
		// before processing stranded lifecycle jobs in "succeeded" when a
		// transient escalation failure made them unclaimable on restart, since
		// Fail requires status='running'. Now a handler failure falls through to
		// the retry path with a persisted retry record.
		if delivery {
			if finishErr := r.jobs.AcknowledgeDelivery(ctx, job.ID, owner, now); finishErr != nil {
				return true, finishErr
			}
		} else {
			if finishErr := r.jobs.Succeed(ctx, job.ID, owner, now); finishErr != nil {
				return true, finishErr
			}
		}
		r.logger.InfoContext(ctx, "worker job succeeded", "job_id", job.ID, "kind", job.Kind, "attempt", job.Attempts)
		return true, nil
	}
	retryAt := now.Add(backoff(job.Attempts))
	failure := err
	txErr := r.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		jobs := r.jobs.With(tx)
		status, updateErr := jobs.Fail(ctx, job, owner, failure, now, retryAt)
		if updateErr != nil {
			return updateErr
		}
		retryID, idErr := security.NewID("try")
		if idErr != nil {
			return idErr
		}
		attempt := domain.RetryAttempt{ID: retryID, JobID: job.ID, Attempt: job.Attempts,
			ErrorMessage: failure.Error(), CreatedAt: now}
		if status == domain.JobRetry {
			attempt.RetryAt = &retryAt
		}
		return jobs.AddRetry(ctx, attempt)
	})
	if txErr != nil {
		return true, fmt.Errorf("persist worker failure: %w", txErr)
	}
	r.logger.WarnContext(ctx, "worker job failed", "job_id", job.ID, "kind", job.Kind, "attempt", job.Attempts, "error", failure)
	return true, nil
}

func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	return time.Duration(1<<uint(attempt-1)) * time.Second
}
