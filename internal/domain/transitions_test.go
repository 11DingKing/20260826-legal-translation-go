package domain

import (
	"errors"
	"testing"
)

func TestCaseTransitionGraph(t *testing.T) {
	t.Parallel()
	allowed := []struct{ from, to CaseStatus }{
		{CaseAccepted, CaseAssigned}, {CaseAccepted, CaseWithdrawn},
		{CaseAssigned, CaseTranslating}, {CaseAssigned, CaseWithdrawn},
		{CaseTranslating, CaseLegalReview}, {CaseTranslating, CaseWithdrawn},
		{CaseLegalReview, CaseTranslating}, {CaseLegalReview, CaseClientConfirmation}, {CaseLegalReview, CaseWithdrawn},
		{CaseClientConfirmation, CaseLegalReview}, {CaseClientConfirmation, CaseDelivered}, {CaseClientConfirmation, CaseWithdrawn},
		{CaseDelivered, CaseArchived}, {CaseArchived, CaseDestroyed},
	}
	for _, edge := range allowed {
		if err := ValidateCaseTransition(edge.from, edge.to); err != nil {
			t.Errorf("expected %s -> %s to be allowed: %v", edge.from, edge.to, err)
		}
	}
	statuses := []CaseStatus{CaseAccepted, CaseAssigned, CaseTranslating, CaseLegalReview,
		CaseClientConfirmation, CaseDelivered, CaseArchived, CaseDestroyed, CaseWithdrawn}
	for _, status := range statuses {
		if err := ValidateCaseTransition(status, status); err != nil {
			t.Errorf("idempotent %s -> %s rejected: %v", status, status, err)
		}
	}
	blocked := []struct{ from, to CaseStatus }{
		{CaseAccepted, CaseDelivered}, {CaseAssigned, CaseArchived}, {CaseTranslating, CaseAccepted},
		{CaseDelivered, CaseLegalReview}, {CaseArchived, CaseDelivered}, {CaseDestroyed, CaseAccepted},
		{CaseWithdrawn, CaseAssigned},
	}
	for _, edge := range blocked {
		err := ValidateCaseTransition(edge.from, edge.to)
		if !errors.Is(err, ErrState) {
			t.Errorf("expected %s -> %s to return ErrState, got %v", edge.from, edge.to, err)
		}
	}
}

func TestDocumentTransitionGraph(t *testing.T) {
	t.Parallel()
	allowed := []struct{ from, to DocumentStatus }{
		{DocumentPending, DocumentAssigned}, {DocumentPending, DocumentWithdrawn},
		{DocumentAssigned, DocumentTranslating}, {DocumentAssigned, DocumentWithdrawn},
		{DocumentTranslating, DocumentReview}, {DocumentTranslating, DocumentWithdrawn},
		{DocumentReview, DocumentTranslating}, {DocumentReview, DocumentApproved}, {DocumentReview, DocumentWithdrawn},
		{DocumentApproved, DocumentDelivered},
	}
	for _, edge := range allowed {
		if err := ValidateDocumentTransition(edge.from, edge.to); err != nil {
			t.Errorf("expected %s -> %s to be allowed: %v", edge.from, edge.to, err)
		}
	}
	blocked := []struct{ from, to DocumentStatus }{
		{DocumentPending, DocumentApproved}, {DocumentAssigned, DocumentDelivered},
		{DocumentReview, DocumentDelivered}, {DocumentDelivered, DocumentReview},
		{DocumentWithdrawn, DocumentAssigned},
	}
	for _, edge := range blocked {
		if err := ValidateDocumentTransition(edge.from, edge.to); !errors.Is(err, ErrState) {
			t.Errorf("expected %s -> %s to return ErrState, got %v", edge.from, edge.to, err)
		}
	}
}

func TestVersionTransitionGraph(t *testing.T) {
	t.Parallel()
	allowed := []struct{ from, to VersionStatus }{
		{VersionDraft, VersionPendingReview},
		{VersionPendingReview, VersionApproved},
		{VersionPendingReview, VersionChangesRequested},
		{VersionChangesRequested, VersionPendingReview},
		{VersionApproved, VersionDelivered},
	}
	for _, edge := range allowed {
		if err := ValidateVersionTransition(edge.from, edge.to); err != nil {
			t.Errorf("expected %s -> %s to be allowed: %v", edge.from, edge.to, err)
		}
	}
	blocked := []struct{ from, to VersionStatus }{
		{VersionDraft, VersionApproved}, {VersionPendingReview, VersionDelivered},
		{VersionChangesRequested, VersionApproved}, {VersionDelivered, VersionDraft},
	}
	for _, edge := range blocked {
		if err := ValidateVersionTransition(edge.from, edge.to); !errors.Is(err, ErrState) {
			t.Errorf("expected %s -> %s to return ErrState, got %v", edge.from, edge.to, err)
		}
	}
}
