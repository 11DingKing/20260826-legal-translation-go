package domain

import (
	"errors"
	"testing"
	"time"
)

func TestRoleAllowsBusinessActions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		role   Role
		action Action
		want   bool
	}{
		{RoleCoordinator, ActionCaseCreate, true},
		{RoleCoordinator, ActionCaseAssign, true},
		{RoleCoordinator, ActionTranslate, false},
		{RoleTranslator, ActionTranslate, true},
		{RoleTranslator, ActionReview, false},
		{RoleLegalReviewer, ActionReview, true},
		{RoleLegalReviewer, ActionDestroy, false},
		{RoleDomainExpert, ActionCaseRead, true},
		{RoleDomainExpert, ActionCaseAssign, false},
		{RoleComplianceAdmin, ActionDestroy, true},
		{RoleComplianceAdmin, ActionAuditRead, true},
		{Role("unknown"), ActionCaseRead, false},
	}
	for _, test := range tests {
		if got := RoleAllows(test.role, test.action); got != test.want {
			t.Errorf("RoleAllows(%s,%s) = %v, want %v", test.role, test.action, got, test.want)
		}
	}
}

func TestCanAccessCaseCombinesRoleMembershipAndClearance(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		principal Principal
		member    bool
		level     Confidentiality
		action    Action
		wantErr   bool
	}{
		{name: "coordinator member", principal: Principal{Role: RoleCoordinator}, member: true, level: ConfidentialityConfidential, action: ActionCaseAssign},
		{name: "coordinator missing membership", principal: Principal{Role: RoleCoordinator}, member: false, level: ConfidentialityInternal, action: ActionCaseRead, wantErr: true},
		{name: "coordinator clearance too low", principal: Principal{Role: RoleCoordinator}, member: true, level: ConfidentialityRestricted, action: ActionCaseRead, wantErr: true},
		{name: "translator action denied", principal: Principal{Role: RoleTranslator}, member: true, level: ConfidentialityInternal, action: ActionReview, wantErr: true},
		{name: "reviewer restricted", principal: Principal{Role: RoleLegalReviewer}, member: true, level: ConfidentialityRestricted, action: ActionReview},
		{name: "admin bypasses membership", principal: Principal{Role: RoleComplianceAdmin}, member: false, level: ConfidentialityRestricted, action: ActionDestroy},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := CanAccessCase(test.principal, test.member, test.level, test.action)
			if test.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("CanAccessCase() error = %v, want ErrForbidden", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("CanAccessCase() unexpected error: %v", err)
			}
		})
	}
}

func TestUserAndSessionValidation(t *testing.T) {
	t.Parallel()
	user := User{ID: "usr_1", Email: "translator@example.invalid", DisplayName: "Translator",
		Role: RoleTranslator, Active: true, Capacity: 3, Timezone: "Asia/Shanghai"}
	if err := user.Validate(); err != nil {
		t.Fatalf("valid user rejected: %v", err)
	}
	mutations := []func(*User){
		func(u *User) { u.ID = "" },
		func(u *User) { u.Email = "invalid" },
		func(u *User) { u.DisplayName = " " },
		func(u *User) { u.Role = "invalid" },
		func(u *User) { u.Capacity = -1 },
		func(u *User) { u.Timezone = "Invalid/Zone" },
	}
	for index, mutate := range mutations {
		copy := user
		mutate(&copy)
		if !errors.Is(copy.Validate(), ErrInvalid) {
			t.Errorf("mutation %d did not return ErrInvalid", index)
		}
	}
	now := time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC)
	session := Session{ExpiresAt: now.Add(time.Hour)}
	if err := session.Usable(now); err != nil {
		t.Fatalf("active session rejected: %v", err)
	}
	if err := session.Usable(session.ExpiresAt); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired session error = %v, want ErrExpired", err)
	}
	revokedAt := now
	session.RevokedAt = &revokedAt
	if err := session.Usable(now); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked session error = %v, want ErrUnauthorized", err)
	}
}

func TestAssignmentOverlapAndValidation(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)
	item := Assignment{CaseID: "cas_1", DocumentID: "doc_1", AssigneeID: "usr_1",
		AssignmentRole: AssignmentTranslator, StartsAt: start, EndsAt: start.Add(2 * time.Hour), Status: AssignmentActive}
	if err := item.Validate(); err != nil {
		t.Fatalf("valid assignment rejected: %v", err)
	}
	if !item.Overlaps(start.Add(time.Hour), start.Add(3*time.Hour)) {
		t.Fatal("overlapping interval was not detected")
	}
	if item.Overlaps(item.EndsAt, item.EndsAt.Add(time.Hour)) {
		t.Fatal("touching interval should not overlap")
	}
	item.Status = AssignmentCompleted
	if item.Overlaps(start, start.Add(time.Hour)) {
		t.Fatal("completed assignment should not conflict")
	}
	item.Status = AssignmentActive
	item.EndsAt = item.StartsAt
	if !errors.Is(item.Validate(), ErrInvalid) {
		t.Fatal("zero-length assignment should be invalid")
	}
}
