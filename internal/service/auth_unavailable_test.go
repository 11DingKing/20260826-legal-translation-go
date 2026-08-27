package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
)

// lockedDriver is a database/sql driver whose connection fails every query
// with "database is locked", which storage.MapError translates into
// domain.ErrUnavailable. It lets Authenticate be exercised against an
// identity store that has gone down without depending on a real SQLite file.
type lockedDriver struct{}

type lockedConn struct{}

func (lockedConn) Prepare(string) (driver.Stmt, error) { return nil, errLocked }
func (lockedConn) Close() error                        { return nil }
func (lockedConn) Begin() (driver.Tx, error)           { return nil, errLocked }
func (lockedConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, errLocked
}

func (lockedDriver) Open(string) (driver.Conn, error) { return lockedConn{}, nil }

var errLocked = errors.New("database is locked")

func TestAuthenticateRejectsTokenWhenIdentityStoreUnavailable(t *testing.T) {
	f := newFixture(t)
	login, err := f.services.Auth.Login(f.ctx, f.coordinator.Email, fixturePassword, "req-login")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	// Sanity check: the token authenticates while the store is healthy.
	if _, err := f.services.Auth.Authenticate(f.ctx, login.Token); err != nil {
		t.Fatalf("Authenticate() on healthy store error: %v", err)
	}

	// Simulate the session database failing after the token has been used.
	var db *sql.DB
	sql.Register("locked-sessions", &lockedDriver{})
	db, err = sql.Open("locked-sessions", "")
	if err != nil {
		t.Fatalf("sql.Open() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f.services.Auth.repos.Sessions = repository.NewSessions(db)

	_, err = f.services.Auth.Authenticate(f.ctx, login.Token)
	if !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("Authenticate() with unavailable store error = %v, want ErrUnavailable", err)
	}
}
