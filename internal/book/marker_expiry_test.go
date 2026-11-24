package book

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/profile"
)

func TestExpiredConditionDoesNotDetermineExplicitTarget(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	onset := asOf.AddDate(0, 0, -10)
	window := 3
	s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Conditions: []profile.ClinicalCondition{{TriggerField: "Diarrhoea", FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &window}}}
	cp, notes, err := s.ToChildProfile(asOf)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cp.ClinicalFlags["Diarrhoea"]; ok {
		t.Fatal("expired flag still active")
	}
	if strings.Contains(strings.Join(notes, "\n"), "nutrition target") {
		t.Fatalf("expiry claims to control target: %v", notes)
	}
	cp.ClinicalMarker = "iron_deficiency"
	target, _, err := engine.SelectTarget(ctx, pool, cp)
	if err != nil || target != "NT06" {
		t.Fatalf("explicit target lost: %s %v", target, err)
	}
	set, err := AssembleSet(ctx, pool, s, asOf, WithClinicalMarker(cp.ClinicalMarker))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(set.Book2.Child.NutritionTargetReason, "iron_deficiency") {
		t.Fatal("book lost explicit marker")
	}
}
