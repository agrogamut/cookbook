package engine

import (
	"context"
	"testing"

	"github.com/madamgy/recipie/internal/models"
)

func TestSelectTargetAutoActivatesNT01ForComplementaryAge(t *testing.T) {
	pool := testPool(t)
	code, reason, err := SelectTarget(context.Background(), pool, models.ChildProfile{AgeMonths: 8})
	if err != nil {
		t.Fatalf("SelectTarget: %v", err)
	}
	if code != "NT01" {
		t.Fatalf("age 8mo must auto-activate NT01, got %q (%s)", code, reason)
	}
}

func TestSelectTargetFallsBackToNT00(t *testing.T) {
	pool := testPool(t)
	code, _, err := SelectTarget(context.Background(), pool, models.ChildProfile{AgeMonths: 60})
	if err != nil {
		t.Fatalf("SelectTarget: %v", err)
	}
	if code != "NT00" {
		t.Fatalf("60mo with no clinical marker must fall back to NT00, got %q", code)
	}
}

func TestTargetSelectionRequiresAnExplicitMarker(t *testing.T) {
	pool := testPool(t)
	for _, tc := range []struct {
		name    string
		profile models.ChildProfile
		want    string
	}{
		{"flags do not infer a marker", models.ChildProfile{AgeMonths: 36, ClinicalFlags: map[string]string{"Growth_Faltering": "Yes"}}, "NT00"},
		{"vegan does not infer a marker", models.ChildProfile{AgeMonths: 36, Vegan: true}, "NT00"},
		{"explicit marker", models.ChildProfile{AgeMonths: 36, ClinicalMarker: "iron_deficiency"}, "NT06"},
		{"marker below source minimum", models.ChildProfile{AgeMonths: 5, ClinicalMarker: "iron_deficiency"}, "NT00"},
		{"complementary lower boundary", models.ChildProfile{AgeMonths: 6}, "NT01"},
		{"complementary upper boundary", models.ChildProfile{AgeMonths: 23}, "NT01"},
		{"after complementary boundary", models.ChildProfile{AgeMonths: 24}, "NT00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := SelectTarget(context.Background(), pool, tc.profile)
			if err != nil || got != tc.want {
				t.Fatalf("target = %q, want %q, error = %v", got, tc.want, err)
			}
		})
	}
}

func TestRankByTargetOrdersDescending(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, err := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	if err != nil {
		t.Fatalf("inBandIDs: %v", err)
	}
	ranked, step, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	if len(ranked) != step.CandidatesOut || len(ranked) == 0 {
		t.Fatalf("ranker must never empty the pool: got %d recipes", len(ranked))
	}
	for i := 1; i < len(ranked); i++ {
		if ranked[i].RankedScore > ranked[i-1].RankedScore {
			t.Fatalf("recipes not in descending ranked_score order at index %d", i)
		}
	}
}
