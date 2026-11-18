package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
)

func TestNutritionMarkerReferenceMatchesEngineAcceptance(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	rec := httptest.NewRecorder()
	h.ReferenceNutritionMarkers(rec, httptest.NewRequest("GET", "/api/reference/nutrition-markers", nil))
	var keys []string
	if err := json.Unmarshal(rec.Body.Bytes(), &keys); err != nil {
		t.Fatal(err)
	}
	if !slices.IsSorted(keys) || len(keys) != 11 || !slices.Equal(keys, engine.NutritionMarkerKeys()) {
		t.Fatalf("reference keys=%v", keys)
	}
	for _, key := range keys {
		if _, _, err := engine.SelectTarget(context.Background(), h.pool, models.ChildProfile{AgeMonths: 36, ClinicalMarker: key}); err != nil {
			t.Fatalf("offered key %s rejected: %v", key, err)
		}
	}
}
