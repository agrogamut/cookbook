package book

import (
	"context"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func TestAssemblyConstipationSelectionUsesActiveRecordedFlag(t *testing.T) {
	pool := testPool(t)
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	onset := asOf.AddDate(0, 0, -10)
	short, long := 3, 30
	for _, tc := range []struct {
		name       string
		conditions []profile.ClinicalCondition
		want       bool
	}{
		{"active", []profile.ClinicalCondition{{TriggerField: "Constipation_Support", FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &long}}, true},
		{"expired", []profile.ClinicalCondition{{TriggerField: "Constipation_Support", FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &short}}, false},
		{"missing onset", []profile.ClinicalCondition{{TriggerField: "Constipation_Support", FlagValue: "Yes", Class: "acute", ExpiresAfterDays: &short}}, true},
		{"absent", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), LanguageID: "en", Conditions: tc.conditions}
			b, _, err := AssembleBook1(context.Background(), pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			if b.ConstipationSelected != tc.want {
				t.Fatalf("selected = %t, want %t", b.ConstipationSelected, tc.want)
			}
		})
	}
}
