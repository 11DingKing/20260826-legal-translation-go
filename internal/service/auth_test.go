package service

import (
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func TestLoginAuthenticateLogoutAndExpiry(t *testing.T) {
	f := newFixture(t)
	login, err := f.services.Auth.Login(f.ctx, f.coordinator.Email, fixturePassword, "req-login")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	if login.Token == "" || login.User.ID != f.coordinator.ID || login.Principal.SessionID == "" {
		t.Fatalf("unexpected login result: %+v", login)
	}
	identity, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if err != nil {
		t.Fatalf("Authenticate() error: %v", err)
	}
	if identity.UserID != f.coordinator.ID || identity.Role != domain.RoleCoordinator {
		t.Fatalf("unexpected principal: %+v", identity)
	}
	if err := f.services.Auth.Logout(f.ctx, identity, "req-logout"); err != nil {
		t.Fatalf("Logout() error: %v", err)
	}
	if _, err := f.services.Auth.Authenticate(f.ctx, login.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("authentication after logout error = %v, want ErrUnauthorized", err)
	}
	if err := f.services.Auth.Logout(f.ctx, identity, "req-second-logout"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("second logout error = %v, want ErrUnauthorized", err)
	}

	expiring, err := f.services.Auth.Login(f.ctx, f.translator.Email, fixturePassword, "req-expiring-login")
	if err != nil {
		t.Fatalf("second Login() error: %v", err)
	}
	f.clock.Advance(61 * time.Minute)
	if _, err := f.services.Auth.Authenticate(f.ctx, expiring.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired token error = %v, want ErrUnauthorized", err)
	}
}

func TestLogoutRollsBackRevocationWhenAuditFails(t *testing.T) {
	f := newFixture(t)
	login, err := f.services.Auth.Login(f.ctx, f.coordinator.Email, fixturePassword, "req-login")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	identity, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if err != nil {
		t.Fatalf("Authenticate() error: %v", err)
	}
	// Simulate the audit ledger temporarily refusing writes.
	if _, err := f.db.SQL().ExecContext(f.ctx, `DROP TABLE audit_events`); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}
	if err := f.services.Auth.Logout(f.ctx, identity, "req-logout"); err == nil {
		t.Fatal("Logout() with audit ledger down succeeded; want failure surfaced")
	}
	// Revocation must roll back with the audit write so the two stay consistent:
	// the token remains usable and the caller can retry the logout.
	if _, err := f.services.Auth.Authenticate(f.ctx, login.Token); err != nil {
		t.Fatalf("Authenticate() after failed logout error = %v, want token still valid", err)
	}
}

func TestLoginDoesNotRevealCredentialFailureCause(t *testing.T) {
	f := newFixture(t)
	tests := []struct {
		email    string
		password string
	}{
		{email: "missing@example.invalid", password: fixturePassword},
		{email: f.coordinator.Email, password: "incorrect-password-value"},
		{email: "", password: ""},
	}
	for _, test := range tests {
		if _, err := f.services.Auth.Login(f.ctx, test.email, test.password, "req-failed-login"); !errors.Is(err, domain.ErrUnauthorized) {
			t.Errorf("Login(%q) error = %v, want ErrUnauthorized", test.email, err)
		}
	}
}

func TestOnlyComplianceAdminCanCreateUsers(t *testing.T) {
	f := newFixture(t)
	_, err := f.services.Auth.CreateUser(f.ctx, f.principal(f.coordinator), domain.User{Email: "blocked@example.invalid",
		DisplayName: "Blocked", Role: domain.RoleTranslator, Capacity: 1, Timezone: "UTC"}, fixturePassword, "req-blocked")
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("non-admin CreateUser() error = %v, want ErrForbidden", err)
	}
	_, err = f.services.Auth.CreateUser(f.ctx, f.principal(f.admin), domain.User{Email: "bad-zone@example.invalid",
		DisplayName: "Bad Zone", Role: domain.RoleTranslator, Capacity: 1, Timezone: "Not/AZone"}, fixturePassword, "req-invalid")
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("invalid user CreateUser() error = %v, want ErrInvalid", err)
	}
}

func TestBootstrapAdminIsIdempotentButRejectsRoleCollision(t *testing.T) {
	f := newFixture(t)
	again, err := f.services.Auth.BootstrapAdmin(f.ctx, f.admin.Email, fixturePassword)
	if err != nil {
		t.Fatalf("second BootstrapAdmin() error: %v", err)
	}
	if again.ID != f.admin.ID {
		t.Fatalf("second bootstrap returned different ID: first=%s second=%s", f.admin.ID, again.ID)
	}
	if _, err := f.services.Auth.BootstrapAdmin(f.ctx, f.coordinator.Email, fixturePassword); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("role collision error = %v, want ErrConflict", err)
	}
}
