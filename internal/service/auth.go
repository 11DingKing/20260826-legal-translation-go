package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Auth struct {
	db         *storage.Database
	clock      clock.Clock
	ttlSeconds int64
	repos      Repositories
	audit      *AuditWriter
}

type LoginResult struct {
	Token     string           `json:"token"`
	ExpiresAt time.Time        `json:"expires_at"`
	User      domain.User      `json:"user"`
	Principal domain.Principal `json:"-"`
}

func (s *Auth) BootstrapAdmin(ctx context.Context, email, password string) (domain.User, error) {
	existing, err := s.repos.Users.ByEmail(ctx, email)
	if err == nil {
		if existing.Role != domain.RoleComplianceAdmin {
			return domain.User{}, &domain.ConflictError{Resource: "bootstrap user", Reason: "email belongs to another role"}
		}
		return existing, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return domain.User{}, err
	}
	id, err := security.NewID("usr")
	if err != nil {
		return domain.User{}, err
	}
	now := s.clock.Now()
	user := domain.User{ID: id, Email: strings.ToLower(email), DisplayName: "Compliance Administrator",
		Role: domain.RoleComplianceAdmin, PasswordHash: hash, Active: true, Capacity: 100, Timezone: "UTC",
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Users.With(tx).Create(ctx, user); err != nil {
			return err
		}
		_, err := s.audit.Append(ctx, tx, AuditInput{ActorID: user.ID, ObjectType: "user", ObjectID: user.ID,
			Action: "bootstrap_admin", Result: "success", RequestID: "startup", Details: map[string]any{"email": user.Email}, At: now})
		return err
	}); err != nil {
		return domain.User{}, fmt.Errorf("bootstrap administrator: %w", err)
	}
	return user, nil
}

func (s *Auth) CreateUser(ctx context.Context, actor domain.Principal, user domain.User, password, requestID string) (domain.User, error) {
	if actor.Role != domain.RoleComplianceAdmin {
		return domain.User{}, domain.ErrForbidden
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return domain.User{}, err
	}
	if user.ID == "" {
		user.ID, err = security.NewID("usr")
		if err != nil {
			return domain.User{}, err
		}
	}
	now := s.clock.Now()
	user.Email = strings.ToLower(strings.TrimSpace(user.Email))
	user.PasswordHash = hash
	user.Active = true
	user.Version = 1
	user.CreatedAt, user.UpdatedAt = now, now
	if err := user.Validate(); err != nil {
		return domain.User{}, err
	}
	err = s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Users.With(tx).Create(ctx, user); err != nil {
			return err
		}
		_, err := s.audit.Append(ctx, tx, AuditInput{ActorID: actor.UserID, ObjectType: "user", ObjectID: user.ID,
			Action: "user_create", Result: "success", RequestID: requestID, Details: map[string]any{"role": user.Role}, At: now})
		return err
	})
	return user, err
}

func (s *Auth) Login(ctx context.Context, email, password, requestID string) (LoginResult, error) {
	user, err := s.repos.Users.ByEmail(ctx, email)
	if err != nil || !user.Active || !security.VerifyPassword(user.PasswordHash, password) {
		return LoginResult{}, domain.ErrUnauthorized
	}
	plain, hash, err := security.NewToken()
	if err != nil {
		return LoginResult{}, err
	}
	id, err := security.NewID("ses")
	if err != nil {
		return LoginResult{}, err
	}
	now := s.clock.Now()
	ttl := time.Duration(s.ttlSeconds) * time.Second
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	session := domain.Session{ID: id, UserID: user.ID, TokenHash: hash, ExpiresAt: now.Add(ttl), CreatedAt: now, LastSeenAt: now}
	if err := s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if err := s.repos.Sessions.With(tx).Create(ctx, session); err != nil {
			return err
		}
		_, err := s.audit.Append(ctx, tx, AuditInput{ActorID: user.ID, ObjectType: "session", ObjectID: session.ID,
			Action: "login", Result: "success", RequestID: requestID, Details: map[string]any{"expires_at": session.ExpiresAt}, At: now})
		return err
	}); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: plain, ExpiresAt: session.ExpiresAt, User: user,
		Principal: domain.Principal{UserID: user.ID, SessionID: session.ID, Role: user.Role, Email: user.Email}}, nil
}

func (s *Auth) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	if strings.TrimSpace(token) == "" {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	tokenHash := security.HashToken(token)
	session, err := s.repos.Sessions.ByTokenHash(ctx, tokenHash)
	if err != nil {
		// When the identity store is unavailable, we cannot verify whether the
		// token has been revoked or expired, so access must be denied rather
		// than served from a stale cache. Surface the unavailability so the
		// caller can distinguish it from a genuine authentication failure.
		if errors.Is(err, domain.ErrUnavailable) {
			return domain.Principal{}, domain.ErrUnavailable
		}
		return domain.Principal{}, domain.ErrUnauthorized
	}
	now := s.clock.Now()
	if err := session.Usable(now); err != nil {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	user, err := s.repos.Users.ByID(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrUnavailable) {
			return domain.Principal{}, domain.ErrUnavailable
		}
		return domain.Principal{}, domain.ErrUnauthorized
	}
	if !user.Active {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	if err := s.repos.Sessions.Touch(ctx, session.ID, now); err != nil {
		return domain.Principal{}, fmt.Errorf("touch authenticated session: %w", err)
	}
	return domain.Principal{UserID: user.ID, SessionID: session.ID, Role: user.Role, Email: user.Email}, nil
}

func (s *Auth) Logout(ctx context.Context, principal domain.Principal, requestID string) error {
	now := s.clock.Now()
	return s.db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		revoked, err := s.repos.Sessions.With(tx).Revoke(ctx, principal.SessionID, now)
		if err != nil {
			return err
		}
		if !revoked {
			return domain.ErrUnauthorized
		}
		_, err = s.audit.Append(ctx, tx, AuditInput{ActorID: principal.UserID, ObjectType: "session", ObjectID: principal.SessionID,
			Action: "logout", Result: "success", RequestID: requestID, Details: map[string]any{"revoked": true}, At: now})
		return err
	})
}
