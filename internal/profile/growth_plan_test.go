package profile

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRecordedGrowthPlanValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		plan    *GrowthPlan
		invalid bool
	}{
		{"absent", nil, false},
		{"explicit clear", &GrowthPlan{}, false},
		{"plan only", &GrowthPlan{Plan: "Record the next measurement at the visit.", RecordedBy: "Recorded author", Source: "Consultation note"}, false},
		{"date only", &GrowthPlan{TargetDate: "2028-02-29", RecordedBy: "Recorded author", Source: "Follow-up note"}, false},
		{"attribution missing", &GrowthPlan{Target: "Recorded goal"}, true},
		{"source missing", &GrowthPlan{Plan: "Recorded plan", RecordedBy: "Author"}, true},
		{"author missing", &GrowthPlan{Plan: "Recorded plan", Source: "Note"}, true},
		{"metadata without content", &GrowthPlan{RecordedBy: "Author", Source: "Note"}, true},
		{"invalid date", &GrowthPlan{TargetDate: "2027-02-29", RecordedBy: "Author", Source: "Note"}, true},
		{"year zero", &GrowthPlan{TargetDate: "0000-01-01", RecordedBy: "Author", Source: "Note"}, true},
		{"oversized", &GrowthPlan{Target: strings.Repeat("x", 601), RecordedBy: "Author", Source: "Note"}, true},
		{"nul", &GrowthPlan{Plan: "x\x00", RecordedBy: "Author", Source: "Note"}, true},
		{"xml control", &GrowthPlan{Plan: "x\x01", RecordedBy: "Author", Source: "Note"}, true},
		{"recorded unicode", &GrowthPlan{Plan: "ওজন\nপরিকল্পনা", RecordedBy: "নাম", Source: "নথি"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.plan.Validate()
			if (err != nil) != tc.invalid || err != nil && !errors.Is(err, ErrInvalidProfile) {
				t.Fatalf("validation error = %v", err)
			}
		})
	}
}

func TestRecordedGrowthPlanCannotSelectNutritionTarget(t *testing.T) {
	s := Stored{DateOfBirth: date("2023-01-01")}
	before, notes, err := s.ToChildProfile(date("2026-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	s.GrowthPlan = &GrowthPlan{Target: "NT05", Plan: "Recorded follow-up", RecordedBy: "Author", Source: "Note"}
	after, afterNotes, err := s.ToChildProfile(date("2026-01-01"))
	if err != nil || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(notes, afterNotes) {
		t.Fatalf("recorded plan affected engine input: %v", err)
	}
}
