package domain

import (
	"errors"
	"testing"
	"time"
)

func validCase(now time.Time) Case {
	return Case{ID: "cas_1", ClientReference: "CLIENT-2026-9", Title: "Cross-border evidence",
		SourceLanguage: "zh-CN", TargetLanguage: "en-GB", JurisdictionTimezone: "Europe/London",
		Confidentiality: ConfidentialityConfidential, Status: CaseAccepted, DeadlineAt: now.Add(48 * time.Hour),
		ChangeWindowEndsAt: now.Add(24 * time.Hour), CoordinatorID: "usr_coord", Version: 1,
		CreatedAt: now, UpdatedAt: now}
}

func TestCaseValidate(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.August, 26, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*Case)
		field  string
	}{
		{name: "valid", mutate: func(*Case) {}},
		{name: "reference required", mutate: func(c *Case) { c.ClientReference = " " }, field: "client_reference"},
		{name: "title required", mutate: func(c *Case) { c.Title = "" }, field: "title"},
		{name: "languages required", mutate: func(c *Case) { c.TargetLanguage = c.SourceLanguage }, field: "languages"},
		{name: "classification valid", mutate: func(c *Case) { c.Confidentiality = "secret" }, field: "confidentiality"},
		{name: "timezone valid", mutate: func(c *Case) { c.JurisdictionTimezone = "Mars/Olympus" }, field: "jurisdiction_timezone"},
		{name: "deadline future", mutate: func(c *Case) { c.DeadlineAt = now }, field: "deadline_at"},
		{name: "window before deadline", mutate: func(c *Case) { c.ChangeWindowEndsAt = c.DeadlineAt.Add(time.Second) }, field: "change_window_ends_at"},
		{name: "coordinator required", mutate: func(c *Case) { c.CoordinatorID = "" }, field: "coordinator_id"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			item := validCase(now)
			test.mutate(&item)
			err := item.Validate(now)
			if test.field == "" && err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
			if test.field != "" {
				var fieldError *FieldError
				if !errors.As(err, &fieldError) || fieldError.Field != test.field {
					t.Fatalf("Validate() error = %v, want FieldError for %q", err, test.field)
				}
			}
		})
	}
}

func TestCaseChangeWindowAndTerminal(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.August, 26, 10, 0, 0, 0, time.UTC)
	item := validCase(now)
	if !item.CanChange(now.Add(time.Hour)) {
		t.Fatal("accepted case should allow changes inside window")
	}
	if item.CanChange(item.ChangeWindowEndsAt) {
		t.Fatal("change window should be exclusive at its endpoint")
	}
	for _, status := range []CaseStatus{CaseDelivered, CaseArchived, CaseDestroyed} {
		item.Status = status
		if item.CanChange(now) {
			t.Fatalf("status %s unexpectedly permits changes", status)
		}
	}
	for _, test := range []struct {
		status CaseStatus
		want   bool
	}{
		{CaseAccepted, false}, {CaseDelivered, false}, {CaseDestroyed, true}, {CaseWithdrawn, true},
	} {
		item.Status = test.status
		if got := item.Terminal(); got != test.want {
			t.Errorf("Terminal() for %s = %v, want %v", test.status, got, test.want)
		}
	}
}

func TestCaseFilterNormalize(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		filter     CaseFilter
		wantLimit  int
		wantOffset int
	}{
		{name: "defaults", filter: CaseFilter{}, wantLimit: 25},
		{name: "cap limit", filter: CaseFilter{Limit: 101}, wantLimit: 100},
		{name: "keep values", filter: CaseFilter{Limit: 40, Offset: 3}, wantLimit: 40, wantOffset: 3},
		{name: "negative offset", filter: CaseFilter{Limit: 1, Offset: -10}, wantLimit: 1},
	}
	for _, test := range tests {
		test.filter.Normalize()
		if test.filter.Limit != test.wantLimit || test.filter.Offset != test.wantOffset {
			t.Errorf("%s Normalize() = limit %d offset %d, want %d/%d", test.name,
				test.filter.Limit, test.filter.Offset, test.wantLimit, test.wantOffset)
		}
	}
}

func TestConfidentialityRanksAreStrictlyOrdered(t *testing.T) {
	t.Parallel()
	if !(ConfidentialityInternal.Rank() < ConfidentialityConfidential.Rank() && ConfidentialityConfidential.Rank() < ConfidentialityRestricted.Rank()) {
		t.Fatal("confidentiality ranks are not strictly ordered")
	}
	if Confidentiality("unknown").Valid() || Confidentiality("unknown").Rank() != 0 {
		t.Fatal("unknown confidentiality should be invalid with zero rank")
	}
}
