package domain

var caseTransitions = map[CaseStatus]map[CaseStatus]bool{
	CaseAccepted: {
		CaseAssigned:  true,
		CaseWithdrawn: true,
	},
	CaseAssigned: {
		CaseTranslating: true,
		CaseWithdrawn:   true,
	},
	CaseTranslating: {
		CaseLegalReview: true,
		CaseWithdrawn:   true,
	},
	CaseLegalReview: {
		CaseTranslating:        true,
		CaseClientConfirmation: true,
		CaseWithdrawn:          true,
	},
	CaseClientConfirmation: {
		CaseLegalReview: true,
		CaseDelivered:   true,
		CaseWithdrawn:   true,
	},
	CaseDelivered: {
		CaseArchived: true,
	},
	CaseArchived: {
		CaseDestroyed: true,
	},
}

func ValidateCaseTransition(from, to CaseStatus) error {
	if from == to {
		return nil
	}
	if caseTransitions[from][to] {
		return nil
	}
	return &StateError{Entity: "case", From: string(from), To: string(to), Reason: "transition is not allowed"}
}

var documentTransitions = map[DocumentStatus]map[DocumentStatus]bool{
	DocumentPending: {
		DocumentAssigned:  true,
		DocumentWithdrawn: true,
	},
	DocumentAssigned: {
		DocumentTranslating: true,
		DocumentWithdrawn:   true,
	},
	DocumentTranslating: {
		DocumentReview:    true,
		DocumentWithdrawn: true,
	},
	DocumentReview: {
		DocumentTranslating: true,
		DocumentApproved:    true,
		DocumentWithdrawn:   true,
	},
	DocumentApproved: {
		DocumentDelivered: true,
	},
}

func ValidateDocumentTransition(from, to DocumentStatus) error {
	if from == to {
		return nil
	}
	if documentTransitions[from][to] {
		return nil
	}
	return &StateError{Entity: "document", From: string(from), To: string(to), Reason: "transition is not allowed"}
}

func ValidateVersionTransition(from, to VersionStatus) error {
	allowed := false
	switch from {
	case VersionDraft:
		allowed = to == VersionPendingReview
	case VersionPendingReview:
		allowed = to == VersionApproved || to == VersionChangesRequested
	case VersionChangesRequested:
		allowed = to == VersionPendingReview
	case VersionApproved:
		allowed = to == VersionDelivered
	}
	if from == to || allowed {
		return nil
	}
	return &StateError{Entity: "translation_version", From: string(from), To: string(to), Reason: "transition is not allowed"}
}
