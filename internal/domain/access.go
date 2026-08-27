package domain

type Action string

const (
	ActionCaseCreate    Action = "case.create"
	ActionCaseRead      Action = "case.read"
	ActionCaseAssign    Action = "case.assign"
	ActionTranslate     Action = "document.translate"
	ActionReview        Action = "version.review"
	ActionClientConfirm Action = "case.client_confirm"
	ActionArchive       Action = "case.archive"
	ActionDestroy       Action = "case.destroy"
	ActionAuditRead     Action = "audit.read"
)

func RoleAllows(role Role, action Action) bool {
	switch role {
	case RoleComplianceAdmin:
		return true
	case RoleCoordinator:
		return action == ActionCaseCreate || action == ActionCaseRead || action == ActionCaseAssign || action == ActionClientConfirm || action == ActionArchive
	case RoleTranslator:
		return action == ActionCaseRead || action == ActionTranslate
	case RoleLegalReviewer:
		return action == ActionCaseRead || action == ActionReview
	case RoleDomainExpert:
		return action == ActionCaseRead
	default:
		return false
	}
}

func RoleClearance(role Role) Confidentiality {
	switch role {
	case RoleComplianceAdmin, RoleLegalReviewer:
		return ConfidentialityRestricted
	case RoleCoordinator, RoleTranslator:
		return ConfidentialityConfidential
	case RoleDomainExpert:
		return ConfidentialityInternal
	default:
		return ""
	}
}

func CanAccessCase(principal Principal, member bool, level Confidentiality, action Action) error {
	if !RoleAllows(principal.Role, action) {
		return &PermissionError{Action: string(action), Reason: "role does not allow action"}
	}
	if principal.Role != RoleComplianceAdmin && !member {
		return &PermissionError{Action: string(action), Reason: "actor is not a case member"}
	}
	if RoleClearance(principal.Role).Rank() < level.Rank() {
		return &PermissionError{Action: string(action), Reason: "clearance is below case confidentiality"}
	}
	return nil
}
