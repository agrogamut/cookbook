package book

import (
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestNavigationOccurrenceUsesSourceAndPrintedOccurrence(t *testing.T) {
	_, set := pairReferenceFixture(t)
	ref := set.RecipeReferences[0].Pointer
	card := set.Book2.MealSections[0].Recipes[0]
	block := recipeOccurrenceBlock(nativeText(card.Title), card)
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}, RecipeReferences: []bookdocx.RecipeReference{ref}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-28", Content: bookdocx.Module{Blocks: []bookdocx.Block{block}}}}}}
	var rendered strings.Builder
	readerBlocks(&rendered, []bookdocx.Block{block}, "B2-28", nil)
	body := []byte("<table><tbody>" + rendered.String() + "</tbody></table>")
	got, err := applyNavigationOccurrences(body, doc, true)
	if err != nil || !strings.Contains(string(got), `href="#`+navigationRecipeID(2, ref)+`"`) {
		t.Fatalf("typed local reference: %v", err)
	}
	for _, damage := range []string{"source", "number", "missing", "duplicate", "text"} {
		t.Run(damage, func(t *testing.T) {
			changed := doc
			changed.RecipeReferences = append([]bookdocx.RecipeReference(nil), doc.RecipeReferences...)
			input := body
			switch damage {
			case "source":
				changed.RecipeReferences[0].SourceKey += "other"
			case "number":
				changed.RecipeReferences[0].Number++
			case "missing":
				input = []byte("<html></html>")
			case "duplicate":
				input = append(append([]byte(nil), body...), body...)
			case "text":
				input = []byte(strings.ReplaceAll(string(body), `"></span>`, `">changed</span>`))
			}
			if _, err := applyNavigationOccurrences(input, changed, true); err == nil {
				t.Fatal("unproved rendered occurrence accepted")
			}
		})
	}
}

func TestNavigationOccurrenceSurvivesTableLayouts(t *testing.T) {
	_, set := pairReferenceFixture(t)
	card := set.Book2.MealSections[0].Recipes[0]
	ref := set.RecipeReferences[0].Pointer
	for _, layout := range []string{"compact", "long", "writing", "long-writing", "stacked"} {
		t.Run(layout, func(t *testing.T) {
			value := "Source value"
			if strings.Contains(layout, "long") {
				value = strings.Repeat("Long source value. ", 90)
			}
			block, err := nativeOccurrenceIndexTable([][]string{{card.RecipeID, card.Title, "Source field", value}}, []RecipeCard{card})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(layout, "writing") {
				block.Table.Writable = true
			}
			var rendered strings.Builder
			code := "B2-16"
			if layout == "stacked" {
				code = "B1-19"
			}
			readerBlocks(&rendered, []bookdocx.Block{block}, code, nil)
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}, RecipeReferences: []bookdocx.RecipeReference{ref}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: []bookdocx.Block{block}}}}}}
			if _, err := applyNavigationOccurrences([]byte("<table><tbody>"+rendered.String()+"</tbody></table>"), doc, true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNativeReferenceBuildersKeepAllOccurrences(t *testing.T) {
	_, set := pairReferenceFixture(t)
	first := set.Book2.MealSections[0].Recipes[0]
	first.Ingredients = []IngredientLine{{Name: "Synthetic ingredient", SourceID: "ingredient", SourceOrdinal: 1}}
	second := first
	second.Number, second.RecipeVersion = 2, "second-version"
	set.Book2.MealSections[0].Recipes = []RecipeCard{first, second}
	for _, blocks := range [][]bookdocx.Block{nativeRecipeIndex(set.Book2.MealSections, nil), nativeServing(set.Book2), nativeIngredientIndex(set.Book2)} {
		var refs []bookdocx.RecipeOccurrence
		for _, block := range blocks {
			refs = append(refs, block.RecipeOccurrences...)
		}
		refs = uniqueRecipeOccurrences(refs)
		if len(refs) != 2 || refs[0].SourceKey == refs[1].SourceKey || refs[0].Number == refs[1].Number {
			t.Fatal("selected occurrences collapsed in a reference projection")
		}
	}
	rows := [][]string{{first.RecipeID, first.Title, "field", "value"}, {second.RecipeID, second.Title, "field", "value"}}
	block, err := nativeOccurrenceIndexTable(rows, []RecipeCard{first, second})
	if err != nil || block.Table.RecipeOccurrences[1][0] == block.Table.RecipeOccurrences[2][0] {
		t.Fatalf("category sources collapsed: %v", err)
	}
	rows[1][1] = "Changed title"
	if _, err := nativeOccurrenceIndexTable(rows, []RecipeCard{first, second}); err == nil {
		t.Fatal("category row/source mismatch accepted")
	}
}

func TestNavigationLegacyRejectsStaleMealProjection(t *testing.T) {
	_, set := pairReferenceFixture(t)
	set.Book1.Sections = []Section{{WeeklyMealPlan: WeeklyMealPlanFromSections(set.Book2.MealSections)}}
	if err := validateLegacyRecipeProjections(set); err != nil {
		t.Fatal(err)
	}
	set.Book1.Sections[0].WeeklyMealPlan[0].Rows[0].Reference.SourceKey += "other"
	if err := validateLegacyRecipeProjections(set); err == nil {
		t.Fatal("stale meal pointer accepted")
	}
}

func TestNavigationRotationUsesEverySelectedOccurrence(t *testing.T) {
	_, set := pairReferenceFixture(t)
	card := set.Book2.MealSections[0].Recipes[0]
	card.Number = 2
	set.Book2.MealSections = append(set.Book2.MealSections, MealSection{Title: "Dinner", Recipes: []RecipeCard{card}})
	set.Book2.RotationPlan = &RotationPlan{Days: []RotationDay{{Day: "Recorded day", Meals: map[string]string{"Recorded meal": card.RecipeID}}}}
	plan, err := set.Book2.NavigationRotation()
	if err != nil || len(plan.Days[0].References["Recorded meal"]) != 2 {
		t.Fatalf("repeated occurrence lost: %v", err)
	}
	if set.Book2.RotationPlan.Days[0].References != nil {
		t.Fatal("rotation source was changed")
	}
	set.Book2.MealSections[1].Recipes[0].RecipeVersion += "other"
	if _, err := set.Book2.NavigationRotation(); err == nil || !strings.Contains(err.Error(), "multiple sources") {
		t.Fatalf("ambiguous rotation source accepted: %v", err)
	}
}
