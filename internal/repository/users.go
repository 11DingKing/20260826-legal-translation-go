package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Users struct{ db storage.Querier }

func NewUsers(db storage.Querier) *Users       { return &Users{db: db} }
func (r *Users) With(q storage.Querier) *Users { return &Users{db: q} }

func (r *Users) Create(ctx context.Context, user domain.User) error {
	if err := user.Validate(); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO users(
        id,email,display_name,role,password_hash,active,capacity,timezone,version,created_at,updated_at
    ) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, user.ID, strings.ToLower(user.Email), user.DisplayName, user.Role,
		user.PasswordHash, user.Active, user.Capacity, user.Timezone, user.Version, timestamp(user.CreatedAt), timestamp(user.UpdatedAt))
	if err != nil {
		return fmt.Errorf("create user: %w", mapError(err))
	}
	return nil
}

func (r *Users) ByID(ctx context.Context, id string) (domain.User, error) {
	return r.scan(r.db.QueryRowContext(ctx, `SELECT id,email,display_name,role,password_hash,active,capacity,timezone,version,created_at,updated_at
        FROM users WHERE id = ?`, id))
}

func (r *Users) ByEmail(ctx context.Context, email string) (domain.User, error) {
	return r.scan(r.db.QueryRowContext(ctx, `SELECT id,email,display_name,role,password_hash,active,capacity,timezone,version,created_at,updated_at
        FROM users WHERE email = ?`, strings.ToLower(strings.TrimSpace(email))))
}

func (r *Users) UpdateCapacity(ctx context.Context, userID string, expectedVersion int64, capacity int, now string) error {
	if capacity < 0 {
		return &domain.FieldError{Field: "capacity", Problem: "cannot be negative"}
	}
	result, err := r.db.ExecContext(ctx, `UPDATE users SET capacity=?,version=version+1,updated_at=? WHERE id=? AND version=?`, capacity, now, userID, expectedVersion)
	if err != nil {
		return fmt.Errorf("update user capacity: %w", mapError(err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read capacity update result: %w", err)
	}
	if changed != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func (r *Users) CountActiveAssignments(ctx context.Context, userID string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assignments WHERE assignee_id=? AND status='active'`, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active assignments: %w", err)
	}
	return count, nil
}

func (r *Users) scan(row *sql.Row) (domain.User, error) {
	var user domain.User
	var active bool
	var created, updated string
	err := row.Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role, &user.PasswordHash, &active,
		&user.Capacity, &user.Timezone, &user.Version, &created, &updated)
	if err != nil {
		return domain.User{}, fmt.Errorf("scan user: %w", mapError(err))
	}
	user.Active = active
	user.CreatedAt, err = parseTime(created)
	if err != nil {
		return domain.User{}, err
	}
	user.UpdatedAt, err = parseTime(updated)
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}
