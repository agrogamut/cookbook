package book

import (
	"context"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/models"
)

func TestFallbackStopsBeforeFreshDraftOrStoredReuseForCoverageGaps(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	cat := testMealCategory(t, 2)
	cleanupAIRecipes(t, pool, cat.ID)
	calls := 0
	fake := fakeDrafter{inventFn: func(_ context.Context, r aidraft.InventedRecipeRequest) (aidraft.InventedRecipe, error) {
		calls++
		return aidraft.InventedRecipe{Name: "Coverage control", MethodSteps: []string{"Test method."}, DishFormatID: r.DishFormatArchetypes[0], Ingredients: []aidraft.InventedIngredientLine{{IngredientID: r.AllowedIngredients[0].IngredientID, QuantityG: 50}}}, nil
	}}
	res := models.EngineResult{ActiveTarget: "NT00", TargetReason: "test"}
	for _, seedStored := range []bool{false, true} {
		if seedStored {
			_, err := inventCard(ctx, pool, fake, models.ChildProfile{AgeMonths: 36, DietType: "Non-vegetarian"}, cat, "v1", res, nil)
			if err != nil || calls != 1 {
				t.Fatalf("positive stored seed: calls=%d, %v", calls, err)
			}
		}
		for _, tc := range []struct {
			group     string
			suspected bool
		}{{"Tree nuts", false}, {"Tree nuts", true}, {"Penut", true}} {
			cp := models.ChildProfile{AgeMonths: 36, DietType: "Non-vegetarian"}
			if tc.suspected {
				cp.SuspectedAllergens = []string{tc.group}
			} else {
				cp.Allergens = []string{tc.group}
			}
			before := calls
			cards, note := topUpInvented(ctx, pool, fake, cp, cat, "v1", res, []RecipeCard{{RecipeID: "existing-corpus-card"}})
			if calls != before || len(cards) != 1 || cards[0].RecipeID != "existing-corpus-card" || !strings.Contains(note, tc.group) || !strings.Contains(note, "short 1") {
				t.Fatalf("stored=%v group=%s: calls=%d cards=%v note=%s", seedStored, tc.group, calls, cards, note)
			}
		}
	}
	for _, group := range []string{"Peanut", "Mustard"} {
		if _, err := inventCard(ctx, pool, fake, models.ChildProfile{AgeMonths: 36, DietType: "Non-vegetarian", Allergens: []string{group}}, cat, "v1", res, nil); err != nil {
			t.Fatalf("supported %s blocked: %v", group, err)
		}
	}
	before := calls
	if _, err := inventCard(ctx, pool, fake, models.ChildProfile{AgeMonths: 23}, cat, "v1", res, nil); err == nil || !strings.Contains(err.Error(), "below 24") || calls != before {
		t.Fatalf("age gate changed: %v", err)
	}
}
