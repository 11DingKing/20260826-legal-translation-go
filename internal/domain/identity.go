package domain

import (
	"strings"
	"time"
)

type Role string

const (
	RoleCoordinator     Role = "coordinator"
	RoleTranslator      Role = "translator"
	RoleLegalReviewer   Role = "legal_reviewer"
	RoleDomainExpert    Role = "domain_expert"
	RoleComplianceAdmin Role = "compliance_admin"
)

func (r Role) Valid() bool {
	switch r {
	case RoleCoordinator, RoleTranslator, RoleLegalReviewer, RoleDomainExpert, RoleComplianceAdmin:
		return true
	default:
		return false
	}
}

type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"display_name"`
	Role         Role      `json:"role"`
	PasswordHash string    `json:"-"`
	Active       bool      `json:"active"`
	Capacity     int       `json:"capacity"`
	Timezone     string    `json:"timezone"`
	Version      int64     `json:"version"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (u User) Validate() error {
	if u.ID == "" {
		return &FieldError{Field: "id", Problem: "required"}
	}
	if !strings.Contains(u.Email, "@") {
		return &FieldError{Field: "email", Problem: "must be a valid address"}
	}
	if strings.TrimSpace(u.DisplayName) == "" {
		return &FieldError{Field: "display_name", Problem: "required"}
	}
	if !u.Role.Valid() {
		return &FieldError{Field: "role", Problem: "unsupported role"}
	}
	if u.Capacity < 0 {
		return &FieldError{Field: "capacity", Problem: "cannot be negative"}
	}
	if _, err := time.LoadLocation(u.Timezone); err != nil {
		return &FieldError{Field: "timezone", Problem: "unknown IANA timezone"}
	}
	return nil
}

type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
	LastSeenAt time.Time
}

func (s Session) Usable(now time.Time) error {
	if s.RevokedAt != nil {
		return ErrUnauthorized
	}
	if !now.Before(s.ExpiresAt) {
		return ErrExpired
	}
	return nil
}

type Principal struct {
	UserID    string `json:"user_id"`
	SessionID string `json:"session_id"`
	Role      Role   `json:"role"`
	Email     string `json:"email"`
}
