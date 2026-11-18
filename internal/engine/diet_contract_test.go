package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/madamgy/recipie/internal/models"
)

func TestVeganWithoutDietUsesExistingExclusions(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _, err := ageStep(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	var results [][]string
	for _, diet := range []string{"", "Vegetarian"} {
		got, _, err := dietFilter(ctx, pool, models.ChildProfile{Vegan: true, DietType: diet}, ids)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		results = append(results, got)
	}
	if len(results[1]) == 0 || len(results[1]) == len(ids) {
		t.Fatal("fixture must contain both permitted and excluded recipes")
	}
	if !slices.Equal(results[0], results[1]) {
		t.Fatalf("vegan-only returned %d recipes, explicit vegetarian vegan returned %d", len(results[0]), len(results[1]))
	}
	var forbidden int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM engine_candidate r
		WHERE recipe_id = ANY($1) AND (diet_type <> 'Vegetarian' OR EXISTS (
			SELECT 1 FROM engine_candidate_ingredient m WHERE m.recipe_id = r.recipe_id
			AND (m.food_group = ANY($2) OR m.ingredient_allergen_tag ILIKE '%Milk%')))`, results[0], animalFoodGroups).Scan(&forbidden)
	if err != nil || forbidden != 0 {
		t.Fatalf("forbidden recipes = %d, err = %v", forbidden, err)
	}
}
