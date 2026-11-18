package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/models"
)

func TestFallbackIngredientsRequireCoverage(t *testing.T) {
	pool := testPool(t)
	for _, tc := range []struct {
		group     string
		supported bool
	}{{"", true}, {"Peanut", true}, {"Mustard", true}, {"Tree nuts", false}, {"Penut", false}} {
		for _, suspected := range []bool{false, true} {
			p := models.ChildProfile{}
			if tc.group != "" {
				if suspected {
					p.SuspectedAllergens = []string{tc.group}
				} else {
					p.Allergens = []string{tc.group}
				}
			}
			got, err := SafeIngredients(context.Background(), pool, p)
			if tc.supported {
				if err != nil || len(got) == 0 {
					t.Fatalf("%s supported=%v: %d ingredients, %v", tc.group, suspected, len(got), err)
				}
				for _, ingredient := range got {
					if (tc.group == "Peanut" && ingredient.IngredientID == "ING0063") ||
						(tc.group == "Mustard" && (ingredient.IngredientID == "ING0062" || ingredient.IngredientID == "ING0191")) {
						t.Fatalf("%s retained documented override ingredient %s", tc.group, ingredient.IngredientID)
					}
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.group) || len(got) != 0 {
				t.Fatalf("unsupported %s: %d ingredients, %v", tc.group, len(got), err)
			}
		}
	}
}

func TestIngredientCoverageRequiresActualMatchingRows(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	for _, sql := range []string{
		`DELETE FROM allergen_tag_vocabulary WHERE allergen_group='Milk'`,
		`UPDATE allergen_tag_vocabulary SET corpus_tag='test-no-ingredient-matches' WHERE allergen_group='Milk'`,
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, sql); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		gaps, err := ingredientAllergenScreeningGaps(ctx, tx, []string{"Milk"})
		_ = tx.Rollback(ctx)
		if err != nil || len(gaps) != 1 || gaps[0] != "Milk" {
			t.Fatalf("missing ingredient coverage accepted: %v, %v", gaps, err)
		}
	}
}
