package service

import (
	"errors"
	"testing"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func TestAuthenticationFailsClosedWhenSessionStoreUnavailable(t *testing.T) {
	f := newFixture(t)
	login, err := f.services.Auth.Login(f.ctx, f.coordinator.Email, fixturePassword, "req-private-cache-login")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	first, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if err != nil || first.UserID != f.coordinator.ID {
		t.Fatalf("initial Authenticate() principal=%+v error=%v", first, err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatalf("close session store: %v", err)
	}

	afterFailure, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Authenticate() after store failure principal=%+v error=%v, want ErrUnauthorized", afterFailure, err)
	}
	if afterFailure.UserID != "" || afterFailure.SessionID != "" || afterFailure.Role != "" {
		t.Fatalf("session store failure returned cached identity: %+v", afterFailure)
	}
}
