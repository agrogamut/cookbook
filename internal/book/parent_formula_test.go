package book

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func TestParentDerivedFormulaPreservesCalculationAndValues(t *testing.T) {
	const source = "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected"
	migration, err := os.ReadFile("../db/migrations/0010_recipe_nutrition_recomputed.up.sql")
	if err != nil || !bytes.Contains(migration, []byte("'"+source+"'::text AS formula")) {
		t.Fatalf("derived formula source changed: %v", err)
	}
	for _, formula := range []string{source, strings.TrimSuffix(source, " over ingredient_nutrition_corrected")} {
		s, set := pairReferenceFixture(t)
		card := &set.Book2.MealSections[0].Recipes[0]
		card.Title = "Recorded recipe"
		card.Nutrition = &RecipeNutrition{
			EnergyKcal: "296", ProteinG: "13.7", IronMg: "6.0", CalciumMg: "253", BasisG: "175 g", Coverage: 0.54, CoveragePct: 54, Formula: formula,
		}
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
		var omissions []string
		set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
		if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
			t.Fatalf("fixture references: %v", omissions)
		}
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
			t.Fatal(err)
		}
		native := NativeBindings(s, set)
		pair := native.PairedReferenceExpectation()
		if pair.State != "available" || len(pair.References) != 1 {
			t.Fatalf("selected pair unavailable: %+v", pair)
		}
		doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
		if err != nil {
			t.Fatal(err)
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
		if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
			t.Fatal(err)
		}
		before, _ := json.Marshal(options)
		beforePair, _ := json.Marshal(options.PairedReferences)
		beforeDoc, _ := json.Marshal(doc)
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
		afterPair, _ := json.Marshal(options.PairedReferences)
		afterDoc, _ := json.Marshal(doc)
		if !bytes.Equal(before, after) || !bytes.Equal(beforePair, afterPair) || !bytes.Equal(beforeDoc, afterDoc) || card.Nutrition.Formula != formula {
			t.Fatal("internal source formula or nutrition changed")
		}
	}
}

func TestParentUnknownFormulaAndRecordedFormulaStayBlocked(t *testing.T) {
	s, set := pairReferenceFixture(t)
	card := &set.Book2.MealSections[0].Recipes[0]
	card.Nutrition = &RecipeNutrition{EnergyKcal: "296", ProteinG: "13.7", IronMg: "6.0", CalciumMg: "253", BasisG: "175 g", Coverage: 0.54, CoveragePct: 54, Formula: "sum(quantity_g / 100 * ingredient value per 100 g)"}
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatal(err)
	}
	native := NativeBindings(s, set)
	pair := native.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 {
		t.Fatalf("selected pair unavailable: %+v", pair)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	positive, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	var valid bytes.Buffer
	if err := RenderReaderHTML(&valid, positive, options); err != nil || valid.Len() == 0 {
		t.Fatalf("valid formula control failed: %v", err)
	}
	for _, change := range []string{"unknown formula", "recorded formula"} {
		t.Run(change, func(t *testing.T) {
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			changed := 0
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B2-09" || len(node.Module.Content.Entries) != 1 {
					continue
				}
				entry := &node.Module.Content.Entries[0]
				if change == "recorded formula" {
					entry.Blocks = append(entry.Blocks, nativeTable([]string{"Clinician note", "sum(quantity_g / 100 * ingredient value per 100 g)"}))
					changed++
					continue
				}
				for _, block := range entry.Blocks {
					if block.Table == nil {
						continue
					}
					for _, row := range block.Table.Rows {
						if len(row) == 2 && row[0] == "Derived formula" {
							row[1] = "sum(quantity_g / 50 * ingredient value per 100 g)"
							changed++
						}
					}
				}
			}
			if changed != 1 {
				t.Fatalf("mutated %d intended formula locations", changed)
			}
			if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
				t.Fatal(err)
			}
			_, directErr := PrepareParentReader(doc, options)
			var out bytes.Buffer
			publicErr := RenderReaderHTML(&out, doc, options)
			for _, err := range []error{directErr, publicErr} {
				if err == nil || !strings.Contains(err.Error(), "B2-09/entry/") || !strings.Contains(err.Error(), "unresolved code \"quantity_g\"") {
					t.Fatalf("wrong formula guard: %v", err)
				}
				if change == "recorded formula" && !strings.Contains(err.Error(), "/recorded/row/0/column/1") {
					t.Fatalf("recorded formula was not checked as a recorded value: %v", err)
				}
			}
			if out.Len() != 0 {
				t.Fatal("blocked formula produced output")
			}
		})
	}
}
