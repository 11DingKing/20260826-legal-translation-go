package domain

import "time"

type DocumentStatus string

const (
	DocumentPending     DocumentStatus = "pending"
	DocumentAssigned    DocumentStatus = "assigned"
	DocumentTranslating DocumentStatus = "translating"
	DocumentReview      DocumentStatus = "review"
	DocumentApproved    DocumentStatus = "approved"
	DocumentDelivered   DocumentStatus = "delivered"
	DocumentWithdrawn   DocumentStatus = "withdrawn"
)

type Document struct {
	ID             string          `json:"id"`
	CaseID         string          `json:"case_id"`
	Name           string          `json:"name"`
	Classification Confidentiality `json:"classification"`
	Status         DocumentStatus  `json:"status"`
	SourceChecksum string          `json:"source_checksum"`
	HeadVersionID  string          `json:"head_version_id,omitempty"`
	Version        int64           `json:"version"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type SourceKind string

const (
	SourceHuman      SourceKind = "human"
	SourceAIAssisted SourceKind = "ai_assisted"
)

type VersionStatus string

const (
	VersionDraft            VersionStatus = "draft"
	VersionPendingReview    VersionStatus = "pending_review"
	VersionChangesRequested VersionStatus = "changes_requested"
	VersionApproved         VersionStatus = "approved"
	VersionDelivered        VersionStatus = "delivered"
)

type TranslationVersion struct {
	ID              string        `json:"id"`
	DocumentID      string        `json:"document_id"`
	ParentVersionID string        `json:"parent_version_id,omitempty"`
	Sequence        int64         `json:"sequence"`
	Content         string        `json:"content"`
	ContentChecksum string        `json:"content_checksum"`
	SourceKind      SourceKind    `json:"source_kind"`
	SourceLabel     string        `json:"source_label"`
	Status          VersionStatus `json:"status"`
	CreatedBy       string        `json:"created_by"`
	CreatedAt       time.Time     `json:"created_at"`
}

func (v TranslationVersion) Validate() error {
	if v.DocumentID == "" {
		return &FieldError{Field: "document_id", Problem: "required"}
	}
	if v.Content == "" {
		return &FieldError{Field: "content", Problem: "required"}
	}
	if v.SourceKind != SourceHuman && v.SourceKind != SourceAIAssisted {
		return &FieldError{Field: "source_kind", Problem: "unsupported source"}
	}
	if v.SourceKind == SourceAIAssisted && v.SourceLabel == "" {
		return &FieldError{Field: "source_label", Problem: "AI assisted content requires provenance"}
	}
	if v.CreatedBy == "" {
		return &FieldError{Field: "created_by", Problem: "required"}
	}
	return nil
}

type ReviewDecision string

const (
	ReviewApproved         ReviewDecision = "approved"
	ReviewChangesRequested ReviewDecision = "changes_requested"
)

type Review struct {
	ID         string         `json:"id"`
	VersionID  string         `json:"version_id"`
	ReviewerID string         `json:"reviewer_id"`
	Decision   ReviewDecision `json:"decision"`
	Notes      string         `json:"notes"`
	CreatedAt  time.Time      `json:"created_at"`
}

type ClientReceipt struct {
	ID            string    `json:"id"`
	CaseID        string    `json:"case_id"`
	VersionID     string    `json:"version_id"`
	AcceptedBy    string    `json:"accepted_by"`
	ReceiptDigest string    `json:"receipt_digest"`
	AcceptedAt    time.Time `json:"accepted_at"`
	CreatedBy     string    `json:"created_by"`
}
