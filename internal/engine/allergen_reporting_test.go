package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/allergens"
	"github.com/madamgy/recipie/internal/models"
)

func TestAllergenCoverageSurvivesEmptyCandidates(t *testing.T) {
	pool := testPool(t)
	for _, group := range []string{"Tree nuts", "Mustard"} {
		ids, step, gaps, err := allergyFilter(context.Background(), pool, models.ChildProfile{Allergens: []string{group}}, nil)
		if err != nil || len(ids) != 0 || !strings.Contains(step.Note, "no eligible candidates") || strings.Contains(step.Note, "no allergens declared") {
			t.Fatalf("%s: ids=%v step=%+v gaps=%v err=%v", group, ids, step, gaps, err)
		}
		if (len(gaps) == 1 && gaps[0] == group) != (group == "Tree nuts") {
			t.Fatalf("%s: incorrect provider gap %v", group, gaps)
		}
		_, suspected, err := applySuspectedAllergenRank(context.Background(), pool, models.ChildProfile{SuspectedAllergens: []string{group}}, nil)
		if err != nil || strings.Contains(suspected.Note, "no suspected allergens declared") || strings.Contains(suspected.Note, "GAP-017") != (group == "Tree nuts") {
			t.Fatalf("empty suspected reporting: %+v %v", suspected, err)
		}
	}
}

func TestProviderAllergenCoverageRequiresRecipeAssociations(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	for _, removeOil := range []bool{false, true} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if removeOil {
			_, err = tx.Exec(ctx, `DELETE FROM ingredient_allergen_override WHERE ingredient_id='ING0062' AND allergen_group='Mustard'`)
			if err != nil {
				_ = tx.Rollback(ctx)
				t.Fatal(err)
			}
		}
		rows, err := allergens.ProviderEvidence(ctx, tx)
		_ = tx.Rollback(ctx)
		if err != nil {
			t.Fatal(err)
		}
		gaps := []string{}
		for _, c := range rows {
			if c.ProviderRecipeMatches == 0 {
				gaps = append(gaps, c.Group)
			}
			if c.Group == "Mustard" {
				wantRecipes, wantOverrides := 89, 2
				if removeOil {
					wantRecipes, wantOverrides = 0, 1
				}
				if c.CorpusTag != nil || c.ProviderRecipeMatches != wantRecipes || c.IngredientOverrideMatches != wantOverrides || c.UnknownIngredientRows != 317 {
					t.Fatalf("override coverage: %+v", c)
				}
			}
			if (c.Group == "Tree nuts" || c.Group == "Crustacean/Mollusc") && (c.CatalogueTagMatches == 0 || c.FallbackIngredientMatches != 0 || c.ProviderRecipeMatches != 0) {
				t.Fatalf("catalogue tags must not close recipe or fallback gaps: %+v", c)
			}
		}
		want := []string{"Crustacean/Mollusc", "Sulphites", "Tree nuts"}
		if removeOil {
			want = []string{"Crustacean/Mollusc", "Mustard", "Sulphites", "Tree nuts"}
		}
		if !reflect.DeepEqual(gaps, want) {
			t.Fatalf("gaps=%v want=%v", gaps, want)
		}
	}
}

func TestMustardProviderExclusionAndSuspectedDemotion(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var matched, control string
	if err := pool.QueryRow(ctx, `SELECT min(r.recipe_id) FILTER (WHERE EXISTS (SELECT 1 FROM recipe_ingredient_mapping m WHERE m.recipe_id=r.recipe_id AND m.ingredient_id='ING0062')),
	 min(r.recipe_id) FILTER (WHERE NOT EXISTS (SELECT 1 FROM recipe_ingredient_mapping m WHERE m.recipe_id=r.recipe_id AND m.ingredient_id IN ('ING0062','ING0191'))) FROM recipe_master r`).Scan(&matched, &control); err != nil {
		t.Fatal(err)
	}
	ids := []string{matched, control}
	got, step, gaps, err := allergyFilter(ctx, pool, models.ChildProfile{Allergens: []string{"Mustard"}}, ids)
	if err != nil || !reflect.DeepEqual(got, []string{control}) || len(gaps) != 0 || step.CandidatesIn != 2 || step.CandidatesOut != 1 {
		t.Fatalf("documented Mustard override exclusion: %v %+v %v %v", got, step, gaps, err)
	}
	input := []models.RankedRecipe{{RecipeID: matched, RankedScore: 1, AgeInBand: true}, {RecipeID: control, RankedScore: 1, AgeInBand: true}}
	ranked, rankStep, err := applySuspectedAllergenRank(ctx, pool, models.ChildProfile{SuspectedAllergens: []string{"Mustard"}}, input)
	if err != nil || len(ranked) != 2 || rankStep.CandidatesIn != rankStep.CandidatesOut {
		t.Fatalf("suspected exclusion: %v %+v %v", ranked, rankStep, err)
	}
	for _, r := range ranked {
		want := 1.0
		if r.RecipeID == matched {
			want = 0.85
		}
		if r.RankedScore != want {
			t.Fatalf("%s score=%v want=%v", r.RecipeID, r.RankedScore, want)
		}
	}
	if input[0].RankedScore != 1 || input[1].RankedScore != 1 {
		t.Fatal("ranker mutated input")
	}
}
