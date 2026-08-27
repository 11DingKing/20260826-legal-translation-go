package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type IdempotencyRecord struct {
	Scope        string
	Key          string
	Method       string
	Path         string
	RequestHash  string
	ResponseCode int
	ResponseBody []byte
	ResourceID   string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

type Idempotency struct{ db storage.Querier }

func NewIdempotency(db storage.Querier) *Idempotency       { return &Idempotency{db: db} }
func (r *Idempotency) With(q storage.Querier) *Idempotency { return &Idempotency{db: q} }

func (r *Idempotency) Reserve(ctx context.Context, record IdempotencyRecord) (bool, IdempotencyRecord, error) {
	_, err := r.db.ExecContext(ctx, `INSERT INTO idempotency_keys(scope,key,method,path,request_hash,expires_at,created_at)
        VALUES(?,?,?,?,?,?,?)`, record.Scope, record.Key, record.Method, record.Path, record.RequestHash,
		timestamp(record.ExpiresAt), timestamp(record.CreatedAt))
	if err == nil {
		return true, record, nil
	}
	if !errors.Is(mapError(err), domain.ErrConflict) {
		return false, IdempotencyRecord{}, fmt.Errorf("reserve idempotency key: %w", mapError(err))
	}
	existing, readErr := r.Get(ctx, record.Scope, record.Key, record.Method, record.Path)
	if readErr != nil {
		return false, IdempotencyRecord{}, readErr
	}
	if existing.RequestHash != record.RequestHash {
		return false, existing, domain.ErrIdempotency
	}
	return false, existing, nil
}

func (r *Idempotency) Complete(ctx context.Context, scope, key, method, path string, code int, body []byte, resourceID string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE idempotency_keys SET response_code=?,response_body=?,resource_id=?
        WHERE scope=? AND key=? AND method=? AND path=? AND response_code IS NULL`, code, body, resourceID, scope, key, method, path)
	if err != nil {
		return fmt.Errorf("complete idempotency key: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read idempotency completion: %w", err)
	}
	if changed != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (r *Idempotency) Get(ctx context.Context, scope, key, method, path string) (IdempotencyRecord, error) {
	var item IdempotencyRecord
	var code sql.NullInt64
	var resource sql.NullString
	var expires, created string
	err := r.db.QueryRowContext(ctx, `SELECT scope,key,method,path,request_hash,response_code,response_body,resource_id,
        expires_at,created_at FROM idempotency_keys WHERE scope=? AND key=? AND method=? AND path=?`, scope, key, method, path).
		Scan(&item.Scope, &item.Key, &item.Method, &item.Path, &item.RequestHash, &code, &item.ResponseBody,
			&resource, &expires, &created)
	if err != nil {
		return IdempotencyRecord{}, fmt.Errorf("get idempotency key: %w", mapError(err))
	}
	if code.Valid {
		item.ResponseCode = int(code.Int64)
	}
	if resource.Valid {
		item.ResourceID = resource.String
	}
	if item.ExpiresAt, err = parseTime(expires); err != nil {
		return IdempotencyRecord{}, err
	}
	if item.CreatedAt, err = parseTime(created); err != nil {
		return IdempotencyRecord{}, err
	}
	return item, nil
}

func (r *Idempotency) PurgeExpired(ctx context.Context, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE expires_at<=?`, timestamp(now))
	if err != nil {
		return 0, fmt.Errorf("purge idempotency keys: %w", mapError(err))
	}
	return result.RowsAffected()
}
