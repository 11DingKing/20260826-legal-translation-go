package service

import (
	"testing"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func TestLogoutAuditFailureKeepsSessionUsable(t *testing.T) {
	f := newFixture(t)
	login, err := f.services.Auth.Login(f.ctx, f.coordinator.Email, fixturePassword, "req-private-logout-login")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	identity, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if err != nil {
		t.Fatalf("initial Authenticate() error: %v", err)
	}
	if _, err := f.db.SQL().Exec(`CREATE TRIGGER reject_private_logout_audit BEFORE INSERT ON audit_events
		WHEN NEW.action='logout' BEGIN SELECT RAISE(ABORT,'audit ledger unavailable'); END`); err != nil {
		t.Fatalf("create logout audit trigger: %v", err)
	}

	if err := f.services.Auth.Logout(f.ctx, identity, "req-private-logout"); err == nil {
		t.Fatal("Logout() succeeded while audit append was rejected")
	}
	afterFailure, err := f.services.Auth.Authenticate(f.ctx, login.Token)
	if err != nil {
		t.Fatalf("Authenticate() after failed logout error: %v", err)
	}
	if afterFailure.UserID != identity.UserID || afterFailure.SessionID != identity.SessionID {
		t.Fatalf("failed logout changed identity: before=%+v after=%+v", identity, afterFailure)
	}
	var revoked *string
	var audits int
	if err := f.db.SQL().QueryRow(`SELECT revoked_at FROM sessions WHERE id=?`, identity.SessionID).Scan(&revoked); err != nil {
		t.Fatalf("read session revocation: %v", err)
	}
	if err := f.db.SQL().QueryRow(`SELECT COUNT(*) FROM audit_events WHERE object_id=? AND action='logout'`, identity.SessionID).Scan(&audits); err != nil {
		t.Fatalf("count logout audits: %v", err)
	}
	if revoked != nil || audits != 0 || afterFailure.Role != domain.RoleCoordinator {
		t.Fatalf("failed logout persisted revoked=%v audits=%d identity=%+v", revoked, audits, afterFailure)
	}
}
