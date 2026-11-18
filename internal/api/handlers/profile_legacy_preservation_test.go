package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func TestLegacyProfileUpdatePreservesExistingHistory(t *testing.T) {
	r, h := profileRouter(t)
	ctx := context.Background()
	s := profile.Stored{ChildID: "TEST-LEGACY-HISTORY", DateOfBirth: time.Date(2023, 11, 18, 0, 0, 0, 0, time.UTC), CreatedBy: "test",
		Growth:      []profile.GrowthMeasurement{{MeasuredOn: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), MeasuredBy: "original recorder"}},
		Conditions:  []profile.ClinicalCondition{{TriggerField: "Constipation", FlagValue: "Yes", Class: "chronic", EnteredBy: "original recorder"}},
		Preferences: []profile.Preference{{IngredientID: "ING0001", Kind: "accepted", EnteredBy: "original recorder"}},
		Allergens:   []profile.DeclaredAllergen{{Group: "Peanut", Status: "resolved", Source: "clinician_documented", Severity: "systemic", EnteredBy: "original recorder"}},
	}
	if err := profile.Save(ctx, h.pool, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID) })
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/profiles/"+s.ChildID, strings.NewReader(`{"date_of_birth":"2023-11-18","display_name":"Edited identity","created_by":"test"}`)))
	if rec.Code != 200 {
		t.Fatalf("PUT %d: %s", rec.Code, rec.Body.String())
	}
	got, err := profile.Load(ctx, h.pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Growth) != 1 || len(got.Conditions) != 1 || len(got.Preferences) != 1 || len(got.Allergens) != 1 {
		t.Fatalf("legacy base-field PUT erased history: growth=%d conditions=%d preferences=%d allergens=%d", len(got.Growth), len(got.Conditions), len(got.Preferences), len(got.Allergens))
	}
}
