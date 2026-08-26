package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Sessions struct{ db storage.Querier }

func NewSessions(db storage.Querier) *Sessions       { return &Sessions{db: db} }
func (r *Sessions) With(q storage.Querier) *Sessions { return &Sessions{db: q} }

func (r *Sessions) Create(ctx context.Context, session domain.Session) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO sessions(id,user_id,token_hash,expires_at,revoked_at,created_at,last_seen_at)
        VALUES(?,?,?,?,?,?,?)`, session.ID, session.UserID, session.TokenHash, timestamp(session.ExpiresAt), nil,
		timestamp(session.CreatedAt), timestamp(session.LastSeenAt))
	if err != nil {
		return fmt.Errorf("create session: %w", mapError(err))
	}
	return nil
}

func (r *Sessions) ByTokenHash(ctx context.Context, hash string) (domain.Session, error) {
	var session domain.Session
	var expires, created, seen string
	var revoked sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT id,user_id,token_hash,expires_at,revoked_at,created_at,last_seen_at
        FROM sessions WHERE token_hash=?`, hash).Scan(&session.ID, &session.UserID, &session.TokenHash, &expires, &revoked, &created, &seen)
	if err != nil {
		return domain.Session{}, fmt.Errorf("find session: %w", mapError(err))
	}
	if session.ExpiresAt, err = parseTime(expires); err != nil {
		return domain.Session{}, err
	}
	if session.RevokedAt, err = parseOptionalTime(revoked); err != nil {
		return domain.Session{}, err
	}
	if session.CreatedAt, err = parseTime(created); err != nil {
		return domain.Session{}, err
	}
	if session.LastSeenAt, err = parseTime(seen); err != nil {
		return domain.Session{}, err
	}
	return session, nil
}

func (r *Sessions) Revoke(ctx context.Context, sessionID string, now time.Time) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, timestamp(now), sessionID)
	if err != nil {
		return false, fmt.Errorf("revoke session: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read session revoke result: %w", err)
	}
	return changed == 1, nil
}

func (r *Sessions) RevokeImmediately(ctx context.Context, sessionID string, now time.Time) error {
	revoked, err := r.Revoke(ctx, sessionID, now)
	if err != nil {
		return fmt.Errorf("revoke session immediately: %w", err)
	}
	if !revoked {
		return domain.ErrUnauthorized
	}
	return nil
}

func (r *Sessions) Touch(ctx context.Context, sessionID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at=? WHERE id=? AND revoked_at IS NULL AND expires_at>?`, timestamp(now), sessionID, timestamp(now))
	if err != nil {
		return fmt.Errorf("touch session: %w", mapError(err))
	}
	return nil
}

func (r *Sessions) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<=? OR (revoked_at IS NOT NULL AND revoked_at<=?)`, timestamp(now), timestamp(now.Add(-24*time.Hour)))
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", mapError(err))
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read expired session count: %w", err)
	}
	return count, nil
}
