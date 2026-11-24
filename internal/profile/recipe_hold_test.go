package profile

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/models"
)

func TestRecordedSwallowingHoldPreservesHistory(t *testing.T) {
	asOf := date("2026-11-24")
	onset := asOf.AddDate(0, 0, -8)
	expiry := 7
	for _, tc := range []struct {
		name       string
		conditions []ClinicalCondition
		wantHold   bool
		wantActive string
	}{
		{"absent", nil, false, ""},
		{"no", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "No"}}, false, "No"},
		{"other condition", []ClinicalCondition{{TriggerField: "Severe_Food_Aversion", FlagValue: "Yes"}}, false, ""},
		{"case insensitive", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "yEs"}}, true, "yEs"},
		{"expired", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}, true, ""},
		{"unknown timing", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute"}}, true, "Yes"},
		{"conflicting rows", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}, {TriggerField: models.SwallowingConcernField, FlagValue: "No"}}, true, "No"},
		{"no substring", []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "yesterday"}}, false, "yesterday"},
	} {
		for _, months := range []int{0, 36, 216, 240} {
			t.Run(tc.name+"/"+asOf.AddDate(0, -months, 0).Format("2006-01-02"), func(t *testing.T) {
				s := Stored{ChildID: "SYNTHETIC-HOLD", DateOfBirth: asOf.AddDate(0, -months, 0), Conditions: tc.conditions}
				cp, _, err := s.ToChildProfile(asOf)
				if err != nil {
					t.Fatal(err)
				}
				if (cp.RecipeHold() != nil) != tc.wantHold || cp.ClinicalFlags[models.SwallowingConcernField] != tc.wantActive {
					t.Fatalf("hold=%v active=%v", cp.RecipeHold(), cp.ClinicalFlags)
				}
				if cp.ChildID != s.ChildID {
					t.Fatal("loaded identity lost")
				}
			})
		}
	}
	for _, days := range []int{7, 8} {
		onset := asOf.Add(-time.Duration(days) * 24 * time.Hour)
		s := Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Conditions: []ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}, {TriggerField: "Fever", FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}}
		cp, _, err := s.ToChildProfile(asOf)
		if err != nil {
			t.Fatal(err)
		}
		if cp.RecipeHold() == nil || (cp.ClinicalFlags["Fever"] != "") != (days == 7) {
			t.Fatalf("expiry boundary %d: %+v", days, cp)
		}
	}
}

func TestHoldSignalCannotBeDecodedFromCaller(t *testing.T) {
	var cp models.ChildProfile
	if err := json.Unmarshal([]byte(`{"recorded_swallowing_concern":true,"RecordedSwallowingConcern":true}`), &cp); err != nil {
		t.Fatal(err)
	}
	if cp.RecipeHold() != nil {
		t.Fatal("caller set internal history")
	}
	var s Stored
	if err := json.Unmarshal([]byte(`{"LinkedSwallowingConcern":true}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.HasRecordedSwallowingConcern() {
		t.Fatal("caller set linked history")
	}
	cp.ClinicalFlags = map[string]string{models.SwallowingConcernField: "Yes", "prescribed_plan": "true"}
	if cp.RecipeHold() == nil {
		t.Fatal("arbitrary plan flag waived hold")
	}
}

func TestExpiredConditionNotesDistinguishRetainedConcern(t *testing.T) {
	asOf := date("2026-11-24")
	onset, expiry := asOf.AddDate(0, 0, -8), 7
	for _, tc := range []struct {
		field, value string
		wantHold     bool
	}{
		{models.SwallowingConcernField, "Yes", true},
		{models.SwallowingConcernField, "yEs", true},
		{models.SwallowingConcernField, "No", false},
		{"Acute_Diarrhoea", "Yes", false},
	} {
		t.Run(tc.field+"/"+tc.value, func(t *testing.T) {
			condition := ClinicalCondition{TriggerField: tc.field, FlagValue: tc.value, Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}
			s := Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Conditions: []ClinicalCondition{condition}}
			cp, notes, err := s.ToChildProfile(asOf)
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != 1 || !strings.Contains(notes[0], "entered 8 days ago, past its 7-day window; it is no longer applied to active clinical flags") || strings.Contains(notes[0], "or feeding notes") {
				t.Fatalf("inaccurate expiry explanation: %v", notes)
			}
			for _, explanation := range []string{"recorded swallowing concern remains", "recipe review hold", "recorded-concern source guidance are unaffected by this expiry"} {
				if strings.Contains(notes[0], explanation) != tc.wantHold {
					t.Errorf("retained concern explanation %q: %s", explanation, notes[0])
				}
			}
			if len(cp.ClinicalFlags) != 0 || (cp.RecipeHold() != nil) != tc.wantHold || !reflect.DeepEqual(s.Conditions, []ClinicalCondition{condition}) {
				t.Fatalf("expiry changed active flags, hold, or recorded history: %+v, %+v", cp, s.Conditions)
			}
		})
	}
}
