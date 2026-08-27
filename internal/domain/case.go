package domain

import (
	"strings"
	"time"
)

type Confidentiality string

const (
	ConfidentialityInternal     Confidentiality = "internal"
	ConfidentialityConfidential Confidentiality = "confidential"
	ConfidentialityRestricted   Confidentiality = "restricted"
)

func (c Confidentiality) Valid() bool {
	return c == ConfidentialityInternal || c == ConfidentialityConfidential || c == ConfidentialityRestricted
}

func (c Confidentiality) Rank() int {
	switch c {
	case ConfidentialityRestricted:
		return 3
	case ConfidentialityConfidential:
		return 2
	case ConfidentialityInternal:
		return 1
	default:
		return 0
	}
}

type CaseStatus string

const (
	CaseAccepted           CaseStatus = "accepted"
	CaseAssigned           CaseStatus = "assigned"
	CaseTranslating        CaseStatus = "translating"
	CaseLegalReview        CaseStatus = "legal_review"
	CaseClientConfirmation CaseStatus = "client_confirmation"
	CaseDelivered          CaseStatus = "delivered"
	CaseArchived           CaseStatus = "archived"
	CaseDestroyed          CaseStatus = "destroyed"
	CaseWithdrawn          CaseStatus = "withdrawn"
)

type Case struct {
	ID                   string          `json:"id"`
	ClientReference      string          `json:"client_reference"`
	Title                string          `json:"title"`
	SourceLanguage       string          `json:"source_language"`
	TargetLanguage       string          `json:"target_language"`
	JurisdictionTimezone string          `json:"jurisdiction_timezone"`
	Confidentiality      Confidentiality `json:"confidentiality"`
	Status               CaseStatus      `json:"status"`
	DeadlineAt           time.Time       `json:"deadline_at"`
	ChangeWindowEndsAt   time.Time       `json:"change_window_ends_at"`
	RetentionUntil       *time.Time      `json:"retention_until,omitempty"`
	CoordinatorID        string          `json:"coordinator_id"`
	Version              int64           `json:"version"`
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

func (c Case) Validate(now time.Time) error {
	if strings.TrimSpace(c.ClientReference) == "" {
		return &FieldError{Field: "client_reference", Problem: "required"}
	}
	if strings.TrimSpace(c.Title) == "" {
		return &FieldError{Field: "title", Problem: "required"}
	}
	if c.SourceLanguage == "" || c.TargetLanguage == "" || c.SourceLanguage == c.TargetLanguage {
		return &FieldError{Field: "languages", Problem: "source and target must differ"}
	}
	if !c.Confidentiality.Valid() {
		return &FieldError{Field: "confidentiality", Problem: "unsupported level"}
	}
	if _, err := time.LoadLocation(c.JurisdictionTimezone); err != nil {
		return &FieldError{Field: "jurisdiction_timezone", Problem: "unknown IANA timezone"}
	}
	if !c.DeadlineAt.After(now) {
		return &FieldError{Field: "deadline_at", Problem: "must be in the future"}
	}
	if c.ChangeWindowEndsAt.After(c.DeadlineAt) {
		return &FieldError{Field: "change_window_ends_at", Problem: "cannot exceed deadline"}
	}
	if c.CoordinatorID == "" {
		return &FieldError{Field: "coordinator_id", Problem: "required"}
	}
	return nil
}

func (c Case) CanChange(now time.Time) bool {
	return now.Before(c.ChangeWindowEndsAt) && c.Status != CaseDelivered && c.Status != CaseArchived && c.Status != CaseDestroyed
}

func (c Case) Terminal() bool {
	return c.Status == CaseDestroyed || c.Status == CaseWithdrawn
}

type CaseFilter struct {
	Status         CaseStatus
	CoordinatorID  string
	MemberID       string
	DeadlineBefore *time.Time
	Limit          int
	Offset         int
	SortDescending bool
}

func (f *CaseFilter) Normalize() {
	if f.Limit <= 0 {
		f.Limit = 25
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
}
