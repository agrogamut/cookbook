package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestRecipeCoverageConsistentNativeAndLegacy(t *testing.T) {
	for _, tc := range []struct {
		coverage float64
		fully    bool
		percent  int
	}{
		{0, false, 0}, {0.54, false, 54}, {0.806, false, 80},
		{0.995, false, 99}, {0.999, false, 99}, {1, false, 99}, {1, true, 100},
	} {
		t.Run(fmt.Sprintf("fraction=%g/fully=%t", tc.coverage, tc.fully), func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			card := &set.Book2.MealSections[0].Recipes[0]
			energy, protein, iron, calcium, mass := 251.0, 13.7, 4.3, 155.0, 155.0
			formula := "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected"
			card.Nutrition = recipeNutrition(&energy, &protein, &iron, &calcium, &mass, &tc.coverage, &tc.fully, &formula)
			card.SelectionReasons = []string{"Recorded selection reason"}
			card.NutritionTags = nutritionTags("Recorded source category", "Recorded source target", &tc.coverage, &tc.fully)
			if card.Nutrition.Coverage != tc.coverage || card.Nutrition.CoveragePct != tc.percent || card.Nutrition.FullyVerified != tc.fully || card.Nutrition.Formula != formula {
				t.Fatalf("coverage or provenance changed: %+v", card.Nutrition)
			}
			if card.Nutrition.EnergyKcal != "251" || card.Nutrition.ProteinG != "13.7" || card.Nutrition.IronMg != "4.3" || card.Nutrition.CalciumMg != "155" || card.Nutrition.BasisG != "155 g" {
				t.Fatal("nutrient values or mass basis changed")
			}
			wantTag := fmt.Sprintf("Nutrition: %d%% IFCT-verified by mass", tc.percent)
			if tc.fully {
				wantTag = "Nutrition: fully IFCT-verified"
			}
			if !reflect.DeepEqual(card.NutritionTags, []string{"Clinical tag: Recorded source category", "Growth target: Recorded source target", wantTag}) {
				t.Fatalf("source tags or percentage changed: %v", card.NutritionTags)
			}
			set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatal(err)
			}
			before, err := json.Marshal(set)
			if err != nil {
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
			var reader, legacy bytes.Buffer
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
			if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderReaderHTML(&reader, doc, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
				t.Fatal(err)
			}
			for route, output := range map[string]string{"native": reader.String(), "legacy": legacy.String()} {
				cards := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactClass(n, "recipe") })
				if len(cards) != 1 {
					t.Fatalf("%s: got %d recipe cards", route, len(cards))
				}
				visible := compactNodeText(cards[0])
				percent := fmt.Sprintf("%d%%", tc.percent)
				if !strings.Contains(visible, wantTag) || !strings.Contains(strings.Join(strings.Fields(visible), ""), percent) {
					t.Fatalf("%s missing matching panel/tag percentage %s", route, percent)
				}
				if tc.coverage == 0.806 && strings.Contains(visible, "81%") || !tc.fully && strings.Contains(visible, "100%") {
					t.Fatalf("%s contradictory coverage percentage", route)
				}
			}
			after, err := json.Marshal(set)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("rendering mutated source values or recipe identity")
			}
		})
	}
}

func TestRecipeCoverageMissingData(t *testing.T) {
	energy, mass, coverage := 251.0, 155.0, 0.806
	for _, values := range [][3]*float64{{nil, &mass, &coverage}, {&energy, nil, &coverage}, {&energy, &mass, nil}} {
		if got := recipeNutrition(values[0], nil, nil, nil, values[1], values[2], nil, nil); got != nil {
			t.Fatal("missing nutrition source fabricated a panel")
		}
	}
	no := false
	for _, values := range []struct {
		coverage *float64
		fully    *bool
	}{{nil, &no}, {&coverage, nil}, {nil, nil}} {
		if tags := nutritionTags("Recorded source category", "", values.coverage, values.fully); !reflect.DeepEqual(tags, []string{"Clinical tag: Recorded source category"}) {
			t.Fatalf("missing coverage invented a verification tag: %v", tags)
		}
	}
}
