package book

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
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

func TestEmptyChapterRetainsFallbackCoverageReason(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	cat := testMealCategory(t, 1)
	cleanupAIRecipes(t, pool, cat.ID)
	fake := fakeDrafter{inventFn: func(_ context.Context, r aidraft.InventedRecipeRequest) (aidraft.InventedRecipe, error) {
		return aidraft.InventedRecipe{Name: "Stored coverage control", MethodSteps: []string{"Test method."}, DishFormatID: r.DishFormatArchetypes[0], Ingredients: []aidraft.InventedIngredientLine{{IngredientID: r.AllowedIngredients[0].IngredientID, QuantityG: 50}}}, nil
	}}
	card, err := inventCard(ctx, pool, fake, models.ChildProfile{AgeMonths: 36, DietType: "Non-vegetarian"}, cat, "v1", models.EngineResult{ActiveTarget: "NT00"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_recipe SET meal_category_id='MC-01' WHERE recipe_id=$1`, card.RecipeID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM ai_recipe WHERE recipe_id=$1`, card.RecipeID) })
	config := pool.Config()
	// Connection-local views leave the shared reference fixture unchanged.
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `CREATE TEMP VIEW meal_category_recipe AS SELECT * FROM public.meal_category_recipe WHERE meal_category_id <> 'MC-01'`)
		return err
	}
	isolated, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer isolated.Close()
	calls := 0
	fake.inventFn = func(context.Context, aidraft.InventedRecipeRequest) (aidraft.InventedRecipe, error) {
		calls++
		return aidraft.InventedRecipe{}, aidraft.ErrDraftingUnavailable
	}
	for _, status := range []string{"confirmed", "suspected"} {
		s := storedProfileAged(36)
		s.Allergens = []profile.DeclaredAllergen{{Group: "Tree nuts", Status: status}}
		b, omissions, err := AssembleBook2(ctx, isolated, s, time.Now(), WithDrafter(fake))
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range b.MealSections {
			if section.MealCategoryID == "MC-01" {
				t.Fatal("empty chapter reused a stored fallback despite missing coverage")
			}
		}
		joined := strings.Join(omissions, "\n")
		if calls != 0 || !strings.Contains(joined, "short 10") || !strings.Contains(joined, "ingredient screening unavailable for: Tree nuts") {
			t.Fatalf("%s: calls=%d omissions=%s", status, calls, joined)
		}
		count := 0
		for _, note := range omissions {
			if strings.HasPrefix(note, omissionMealCategory+"MC-01 ") {
				count++
			}
		}
		if count != 1 || len(b.MealSections) == 0 {
			t.Fatalf("category conservation failed: omissions=%d other chapters=%d", count, len(b.MealSections))
		}
	}
}
