package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/madamgy/recipie/internal/models"
)

func TestRecordedConcernHoldsBeforeEveryMealSelection(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	general, err := Run(ctx, pool, models.ChildProfile{AgeMonths: 36})
	if err != nil || len(general.Recipes) == 0 {
		t.Fatalf("general control: %v recipes=%d", err, len(general.Recipes))
	}
	rows, err := pool.Query(ctx, `SELECT meal_category FROM meal_category_target ORDER BY meal_category_id`)
	if err != nil {
		t.Fatal(err)
	}
	meals := []string{""}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		meals = append(meals, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	for _, age := range []int{0, 36, 216, 240} {
		for _, meal := range meals {
			for _, raw := range []bool{false, true} {
				cp := models.ChildProfile{AgeMonths: age, MealType: meal, RecordedSwallowingConcern: raw}
				if !raw {
					cp.ClinicalFlags = map[string]string{models.SwallowingConcernField: "Yes"}
				}
				got, err := Run(ctx, pool, cp)
				if err != nil || got.RecipeHold == nil || got.Recipes == nil || len(got.Recipes) != 0 {
					t.Fatalf("age=%d meal=%s raw=%t: %+v %v", age, meal, raw, got, err)
				}
				if len(got.Steps) != 1 || got.Steps[0].Execution != "not_run_due_to_hold" || got.Steps[0].CandidatesIn != -1 || got.Steps[0].CandidatesOut != -1 {
					t.Fatalf("hold pretended to select candidates: %+v", got.Steps)
				}
			}
		}
	}
	_, err = Run(ctx, pool, models.ChildProfile{AgeMonths: 36, RecordedSwallowingConcern: true, ClinicalFlags: map[string]string{"NOT_A_PROVIDER_FIELD": "Yes"}})
	if !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("invalid clinical key lost: %v", err)
	}
}

func TestHeldInputPreservesIndependentValidation(t *testing.T) {
	pool := testPool(t)
	for _, tc := range []struct {
		name string
		set  func(*models.ChildProfile)
	}{
		{"special care", func(p *models.ChildProfile) { p.SpecialCareCondition = "NOT_A_REAL_CONDITION" }},
		{"marker", func(p *models.ChildProfile) { p.ClinicalMarker = "NOT_A_MARKER" }},
		{"cuisine", func(p *models.ChildProfile) { p.CuisineCode = "NOT_A_CUISINE" }},
		{"diet", func(p *models.ChildProfile) { p.DietType = "NOT_A_DIET" }},
		{"confirmed allergen", func(p *models.ChildProfile) { p.Allergens = []string{"NOT_AN_ALLERGEN"} }},
		{"clinical field", func(p *models.ChildProfile) { p.ClinicalFlags = map[string]string{"NOT_A_FIELD": "Yes"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, held := range []bool{false, true} {
				p := models.ChildProfile{AgeMonths: 36, RecordedSwallowingConcern: held}
				tc.set(&p)
				if _, err := Run(context.Background(), pool, p); !errors.Is(err, ErrInvalidProfile) {
					t.Fatalf("held=%t: %v", held, err)
				}
			}
		})
	}
	for _, held := range []bool{false, true} {
		p := models.ChildProfile{AgeMonths: 36, RecordedSwallowingConcern: held, SuspectedAllergens: []string{"NOT_AN_ALLERGEN"}, RegionCulture: "West Bengal / East India", CuisineCode: "IGNORED_WHEN_REGION_PRESENT"}
		if _, err := Run(context.Background(), pool, p); err != nil {
			t.Fatalf("accepted distinctions changed, held=%t: %v", held, err)
		}
	}
}
