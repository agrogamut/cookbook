package book

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestParentDerivedFormulaPreservesCalculationAndValues(t *testing.T) {
	const source = "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected"
	migration, err := os.ReadFile("../db/migrations/0010_recipe_nutrition_recomputed.up.sql")
	if err != nil || !bytes.Contains(migration, []byte("'"+source+"'::text AS formula")) {
		t.Fatalf("derived formula source changed: %v", err)
	}
	for _, formula := range []string{source, strings.TrimSuffix(source, " over ingredient_nutrition_corrected")} {
		card := RecipeCard{RecipeID: "MG-R-00285", Title: "Recorded recipe", Nutrition: &RecipeNutrition{
			EnergyKcal: "296", ProteinG: "13.7", IronMg: "6.0", CalciumMg: "253", BasisG: "175 g", Coverage: 0.54, CoveragePct: 54, Formula: formula,
		}}
		doc, options := parentDocument(nativeRecipe(card, "Breakfast", 46), card)
		before, _ := json.Marshal(options)
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, options); err != nil {
			t.Fatal(err)
		}
		text := compactNodeText(parseParentHTML(t, out.String()))
		for _, want := range []string{"Nutrition calculation (derived)", parentIngredientFormula, "divided by 100", "per 100 g", "296", "13.7", "6.0", "253", "175 g", "0.54", "54%"} {
			if !strings.Contains(text, want) {
				t.Fatalf("lost derived calculation or recorded value %q", want)
			}
		}
		if strings.Contains(text, "quantity_g") || strings.Contains(text, "ingredient_nutrition_corrected") || strings.Contains(text, "sum(") || strings.Contains(text, "Derived formula") {
			t.Fatal("formula identifiers printed")
		}
		after, _ := json.Marshal(options)
		if !bytes.Equal(before, after) || card.Nutrition.Formula != formula {
			t.Fatal("internal source formula or nutrition changed")
		}
	}
}

func TestParentUnknownFormulaAndRecordedFormulaStayBlocked(t *testing.T) {
	card := RecipeCard{RecipeID: "MG-R-00285", Title: "Recorded recipe", Nutrition: &RecipeNutrition{Formula: "sum(quantity_g / 50 * ingredient value per 100 g)"}}
	doc, options := parentDocument(nativeRecipe(card, "Breakfast", 46), card)
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
		t.Fatalf("unknown formula accepted: %v", err)
	}
	doc.Nodes[0].Module.Content.Entries[0].Blocks = []bookdocx.Block{nativeTable([]string{"Clinician note", "sum(quantity_g / 100 * ingredient value per 100 g)"})}
	if _, err := PrepareParentReader(doc, options); err == nil {
		t.Fatal("recorded note received formula substitution")
	}
}
