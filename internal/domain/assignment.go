package domain

import "time"

type AssignmentRole string

const (
	AssignmentTranslator    AssignmentRole = "translator"
	AssignmentLegalReviewer AssignmentRole = "legal_reviewer"
	AssignmentDomainExpert  AssignmentRole = "domain_expert"
)

type AssignmentStatus string

const (
	AssignmentActive    AssignmentStatus = "active"
	AssignmentCompleted AssignmentStatus = "completed"
	AssignmentCancelled AssignmentStatus = "cancelled"
)

type Assignment struct {
	ID             string           `json:"id"`
	CaseID         string           `json:"case_id"`
	DocumentID     string           `json:"document_id"`
	AssigneeID     string           `json:"assignee_id"`
	AssignmentRole AssignmentRole   `json:"assignment_role"`
	StartsAt       time.Time        `json:"starts_at"`
	EndsAt         time.Time        `json:"ends_at"`
	Urgent         bool             `json:"urgent"`
	Status         AssignmentStatus `json:"status"`
	Version        int64            `json:"version"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

func (a Assignment) Validate() error {
	if a.CaseID == "" || a.DocumentID == "" || a.AssigneeID == "" {
		return &FieldError{Field: "assignment", Problem: "case, document and assignee are required"}
	}
	if a.AssignmentRole != AssignmentTranslator && a.AssignmentRole != AssignmentLegalReviewer && a.AssignmentRole != AssignmentDomainExpert {
		return &FieldError{Field: "assignment_role", Problem: "unsupported role"}
	}
	if !a.EndsAt.After(a.StartsAt) {
		return &FieldError{Field: "ends_at", Problem: "must be after starts_at"}
	}
	return nil
}

func (a Assignment) Overlaps(start, end time.Time) bool {
	if a.Status != AssignmentActive {
		return false
	}
	return a.StartsAt.Before(end) && start.Before(a.EndsAt)
}
