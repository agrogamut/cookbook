package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/madamgy/recipie/internal/aidraft"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/models"
)

func TestSearchVeganWithoutDietMatchesExplicitVegan(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	var results [][]string
	for _, diet := range []string{"", "Vegetarian"} {
		body, err := json.Marshal(models.ChildProfile{AgeMonths: 36, DietType: diet, Vegan: true, Limit: 10000})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.Search(rec, httptest.NewRequest("POST", "/api/search", bytes.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var result models.EngineResult
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, recipe := range result.Recipes {
			ids = append(ids, recipe.RecipeID)
		}
		slices.Sort(ids)
		results = append(results, ids)
	}
	if len(results[1]) == 0 || !slices.Equal(results[0], results[1]) {
		t.Fatalf("vegan-only returned %d recipes, explicit vegetarian vegan returned %d", len(results[0]), len(results[1]))
	}
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestSearchReturnsRankedRecipesAndSteps(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	body, _ := json.Marshal(models.ChildProfile{AgeMonths: 24})
	req := httptest.NewRequest("POST", "/api/search", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	h.Search(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var result models.EngineResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(result.Recipes) == 0 {
		t.Fatal("expected non-empty result for a no-preference 24mo profile")
	}
	if len(result.Steps) == 0 {
		t.Fatal("expected step accounting in the response")
	}
}

func TestSearchRejectsMissingAge(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	req := httptest.NewRequest("POST", "/api/search", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()

	h.Search(rec, req)

	if rec.Code != 400 {
		t.Fatalf("status = %d, want 400 for a profile with no age", rec.Code)
	}
}

// TestSearchRejectsUnrecognizedAllergenWith400 pins the fix for the final whole-branch
// review's Important #6: an unrecognized allergen is an operator input mistake, not a
// server failure. Before ErrInvalidProfile existed, engine.Run's validation error was
// mapped to a bare 500 indistinguishable from a real database or query failure.
func TestSearchRejectsUnrecognizedAllergenWith400(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	body, _ := json.Marshal(models.ChildProfile{AgeMonths: 24, Allergens: []string{"not-a-real-allergen"}})
	req := httptest.NewRequest("POST", "/api/search", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	h.Search(rec, req)

	if rec.Code != 400 {
		t.Fatalf("status = %d, body = %s, want 400 for an unrecognized allergen", rec.Code, rec.Body.String())
	}
}

// TestSearchResponseNeverCarriesNullRecipes pins a fix found during Task 3's frontend
// TypeScript review: the wire JSON must never carry "recipes":null -- the frontend's
// EngineResult type promises a plain array, and a null would crash the results table
// instead of rendering the empty state.
//
// It used to reach the empty case through the clinical block, which is gone (SP1). The
// hard filters that can still collapse the pool are the confirmed-allergen and diet ones,
// both untouched, so this drives the narrowest profile the engine still supports. The
// assertion is on the absence of null rather than the presence of [], because the pool may
// legitimately be non-empty now and the JSON shape is what this test is about.
func TestSearchResponseNeverCarriesNullRecipes(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	body, _ := json.Marshal(models.ChildProfile{
		AgeMonths: 36, DietType: "Vegetarian", Vegan: true,
		Allergens: []string{"Milk", "Egg", "Peanut", "Soy", "Wheat"},
	})
	req := httptest.NewRequest("POST", "/api/search", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	h.Search(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"recipes":null`)) {
		t.Fatalf("response body must never carry \"recipes\":null: %s", rec.Body.String())
	}
}
