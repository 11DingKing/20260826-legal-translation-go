package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Jobs struct{ db storage.Querier }

func NewJobs(db storage.Querier) *Jobs       { return &Jobs{db: db} }
func (r *Jobs) With(q storage.Querier) *Jobs { return &Jobs{db: q} }

func (r *Jobs) Enqueue(ctx context.Context, item domain.Job) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO worker_jobs(id,kind,object_id,payload,status,attempts,max_attempts,
        run_after,lease_owner,lease_until,last_error,created_at,updated_at,heartbeat_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, item.Kind, item.ObjectID, item.Payload, item.Status, item.Attempts, item.MaxAttempts, timestamp(item.RunAfter),
		nullableString(item.LeaseOwner), optionalTimestamp(item.LeaseUntil), nullableString(item.LastError), timestamp(item.CreatedAt),
		timestamp(item.UpdatedAt), optionalTimestamp(item.HeartbeatAt))
	if err != nil {
		return fmt.Errorf("enqueue worker job: %w", mapError(err))
	}
	return nil
}

func (r *Jobs) Claim(ctx context.Context, owner string, now time.Time, lease time.Duration) (domain.Job, error) {
	var candidate string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM worker_jobs WHERE
        ((status IN ('pending','retry') AND run_after<=?) OR (status='running' AND lease_until<=?))
        AND attempts<max_attempts ORDER BY run_after,created_at,id LIMIT 1`, timestamp(now), timestamp(now)).Scan(&candidate)
	if err != nil {
		return domain.Job{}, fmt.Errorf("select claimable job: %w", mapError(err))
	}
	leaseUntil := now.Add(lease)
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status='running',attempts=attempts+1,
        lease_owner=?,lease_until=?,heartbeat_at=?,updated_at=? WHERE id=? AND
        ((status IN ('pending','retry') AND run_after<=?) OR (status='running' AND lease_until<=?))`, owner,
		timestamp(leaseUntil), timestamp(now), timestamp(now), candidate, timestamp(now), timestamp(now))
	if err != nil {
		return domain.Job{}, fmt.Errorf("claim worker job: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return domain.Job{}, fmt.Errorf("read worker claim result: %w", err)
	}
	if changed != 1 {
		return domain.Job{}, domain.ErrConflict
	}
	return r.ByID(ctx, candidate)
}

func (r *Jobs) ByID(ctx context.Context, id string) (domain.Job, error) {
	return scanJob(r.db.QueryRowContext(ctx, `SELECT id,kind,object_id,payload,status,attempts,max_attempts,run_after,
        lease_owner,lease_until,heartbeat_at,last_error,created_at,updated_at FROM worker_jobs WHERE id=?`, id))
}

func (r *Jobs) Heartbeat(ctx context.Context, id, owner string, now time.Time, lease time.Duration) error {
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET heartbeat_at=?,lease_until=?,updated_at=?
        WHERE id=? AND status='running' AND lease_owner=? AND lease_until>?`, timestamp(now), timestamp(now.Add(lease)),
		timestamp(now), id, owner, timestamp(now))
	if err != nil {
		return fmt.Errorf("heartbeat worker job: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read heartbeat result: %w", err)
	}
	if changed != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (r *Jobs) Succeed(ctx context.Context, id, owner string, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status='succeeded',lease_owner=NULL,lease_until=NULL,
        heartbeat_at=?,last_error=NULL,updated_at=? WHERE id=? AND status='running' AND lease_owner=?`, timestamp(now),
		timestamp(now), id, owner)
	if err != nil {
		return fmt.Errorf("complete worker job: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read worker completion result: %w", err)
	}
	if changed != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (r *Jobs) AcknowledgeDelivery(ctx context.Context, id, owner string, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status='succeeded',lease_owner=NULL,lease_until=NULL,
		heartbeat_at=?,last_error=NULL,updated_at=? WHERE id=? AND status='running' AND lease_owner=?`,
		timestamp(now), timestamp(now), id, owner)
	if err != nil {
		return fmt.Errorf("acknowledge worker delivery: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read worker acknowledgement: %w", err)
	}
	if changed != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (r *Jobs) Fail(ctx context.Context, item domain.Job, owner string, failure error, now, retryAt time.Time) (domain.JobStatus, error) {
	status := domain.JobRetry
	var runAfter any = timestamp(retryAt)
	if item.Attempts >= item.MaxAttempts {
		status = domain.JobPermanentFailure
		runAfter = timestamp(now)
	}
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status=?,run_after=?,lease_owner=NULL,lease_until=NULL,
        heartbeat_at=?,last_error=?,updated_at=? WHERE id=? AND status='running' AND lease_owner=?`, status, runAfter,
		timestamp(now), failure.Error(), timestamp(now), item.ID, owner)
	if err != nil {
		return "", fmt.Errorf("fail worker job: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return "", fmt.Errorf("read failed job result: %w", err)
	}
	if changed != 1 {
		return "", domain.ErrConflict
	}
	return status, nil
}

func (r *Jobs) AddRetry(ctx context.Context, item domain.RetryAttempt) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO retry_attempts(id,job_id,attempt,error_message,retry_at,created_at)
        VALUES(?,?,?,?,?,?)`, item.ID, item.JobID, item.Attempt, item.ErrorMessage, optionalTimestamp(item.RetryAt), timestamp(item.CreatedAt))
	if err != nil {
		return fmt.Errorf("record retry attempt: %w", mapError(err))
	}
	return nil
}

func (r *Jobs) CancelByObject(ctx context.Context, kind, objectID string, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status='cancelled',lease_owner=NULL,lease_until=NULL,
        updated_at=? WHERE kind=? AND object_id=? AND status IN ('pending','retry','running')`, timestamp(now), kind, objectID)
	if err != nil {
		return 0, fmt.Errorf("cancel worker jobs: %w", mapError(err))
	}
	return result.RowsAffected()
}

func (r *Jobs) RecoverExpired(ctx context.Context, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE worker_jobs SET status='retry',lease_owner=NULL,lease_until=NULL,
        run_after=?,last_error=COALESCE(last_error,'worker lease expired'),updated_at=?
        WHERE status='running' AND lease_until<=?`, timestamp(now), timestamp(now), timestamp(now))
	if err != nil {
		return 0, fmt.Errorf("recover expired jobs: %w", mapError(err))
	}
	return result.RowsAffected()
}

func scanJob(row rowScanner) (domain.Job, error) {
	var item domain.Job
	var runAfter, created, updated string
	var leaseOwner, leaseUntil, heartbeat, lastError sql.NullString
	err := row.Scan(&item.ID, &item.Kind, &item.ObjectID, &item.Payload, &item.Status, &item.Attempts,
		&item.MaxAttempts, &runAfter, &leaseOwner, &leaseUntil, &heartbeat, &lastError, &created, &updated)
	if err != nil {
		return domain.Job{}, fmt.Errorf("scan worker job: %w", mapError(err))
	}
	if leaseOwner.Valid {
		item.LeaseOwner = leaseOwner.String
	}
	if lastError.Valid {
		item.LastError = lastError.String
	}
	if item.RunAfter, err = parseTime(runAfter); err != nil {
		return domain.Job{}, err
	}
	if item.LeaseUntil, err = parseOptionalTime(leaseUntil); err != nil {
		return domain.Job{}, err
	}
	if item.HeartbeatAt, err = parseOptionalTime(heartbeat); err != nil {
		return domain.Job{}, err
	}
	if item.CreatedAt, err = parseTime(created); err != nil {
		return domain.Job{}, err
	}
	if item.UpdatedAt, err = parseTime(updated); err != nil {
		return domain.Job{}, err
	}
	return item, nil
}
