package book

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestNavigationRejectsPartialRecipeCoverage(t *testing.T) {
	for _, damage := range []string{"source", "meal", "title", "ordinal"} {
		t.Run(damage, func(t *testing.T) {
			_, set := pairReferenceFixture(t)
			card := set.Book2.MealSections[0].Recipes[0]
			card.Number = 2
			meal := MealSection{Title: "Dinner", Recipes: []RecipeCard{card}}
			switch damage {
			case "source":
				meal.Recipes[0].RecipeVersion = ""
			case "meal":
				meal.Title = "Unmapped source meal"
			case "title":
				meal.Title = "Breakfast"
			case "ordinal":
				meal.Recipes[0].Number = 1
			}
			set.Book2.MealSections = append(set.Book2.MealSections, meal)
			set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
			set.Book1.Sections = []Section{recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections))}
			expected := PairedReferenceExpectation{State: "available"}
			for _, ref := range set.RecipeReferences {
				expected.References = append(expected.References, ref.Pointer)
			}
			documents, manifests := navigationTestPair()
			for i := range manifests {
				manifests[i].PairKey, manifests[i].References = "", expected.References
			}
			if err := freezeNavigationPair(set, documents, &manifests, expected); err == nil || !strings.Contains(err.Error(), "coverage is incomplete") {
				t.Fatalf("partial paired coverage accepted: %v", err)
			}
			out, err := RenderLegacyPair(context.Background(), set, expected)
			if err == nil || !strings.Contains(err.Error(), "coverage is incomplete") || !reflect.DeepEqual(out, [2]LegacyPairResult{}) {
				t.Fatalf("public legacy pair did not reject before rendering: %v", err)
			}
			set.Book2.RotationPlan = &RotationPlan{Days: []RotationDay{{Meals: map[string]string{"Recorded meal": card.RecipeID}}}}
			if _, err := set.Book2.NavigationRotation(); err == nil || !strings.Contains(err.Error(), "coverage is incomplete") {
				t.Fatalf("rotation discarded an unresolved selected occurrence: %v", err)
			}
		})
	}
}

func TestNavigationLegacyChapterRejectsPartialReferences(t *testing.T) {
	_, set := pairReferenceFixture(t)
	second := set.Book2.MealSections[0].Recipes[0]
	second.Number, second.Title, second.RecipeVersion = 2, "Synthetic unresolved dish", ""
	set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, second)
	index := ChapterRecipeIndex(set.Book2.MealSections)
	if len(index) != 1 || len(index[0].References) != 1 || len(index[0].RecipeIDs) != 2 {
		t.Fatal("fixture must contain a partial chapter reference list")
	}
	set.Book1.Sections = []Section{recipeLinkIndexSection(index)}
	var rendered bytes.Buffer
	err := RenderHTMLWithBook1SourceContract(&rendered, Kind1, set.Book1.Metadata, set.Book1, Book1SourceLegacyUnbound)
	if err == nil || !strings.Contains(err.Error(), "chapter recipe references are incomplete") || rendered.Len() != 0 {
		t.Fatalf("partial chapter silently lost a recipe: %v", err)
	}
	index[0].References = nil
	if refs, err := index[0].NavigationReferences(); err != nil || len(refs) != 0 {
		t.Fatalf("unbound standalone chapter lost its unavailable-page fallback: %v", err)
	}
}

func TestNavigationLegacyMealRetainsUnboundDish(t *testing.T) {
	_, set := pairReferenceFixture(t)
	set.Book1.Sections = []Section{{
		BlockID: "B1-006", TemplateID: "B1-STAGE-01", Title: "Meal plan",
		Stage:          &StagePage{Facet: "schedule", Current: &AgeStage{StageName: "Recorded stage"}},
		WeeklyMealPlan: []MealPlanCategory{{Title: "Breakfast", Rows: []MealPlanRow{{Dish: "Recorded dish", Serving: "Recorded serving"}}}},
	}}
	var rendered bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&rendered, Kind1, set.Book1.Metadata, set.Book1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Recorded dish", "Recorded serving"} {
		if !strings.Contains(rendered.String(), text) {
			t.Fatalf("standalone meal projection lost %q", text)
		}
	}
	if strings.Contains(rendered.String(), "page not available") || strings.Contains(rendered.String(), "Book 2, p.") {
		t.Fatal("unbound meal retained an unavailable page suffix")
	}
	set.Book2.MealSections[0].Recipes[0].Serving = "Recorded serving"
	set.Book1.Sections[0].WeeklyMealPlan = WeeklyMealPlanFromSections(set.Book2.MealSections)
	rendered.Reset()
	if err := RenderHTMLWithBook1SourceContract(&rendered, Kind1, set.Book1.Metadata, set.Book1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "Book 2, p.") {
		t.Fatal("bound source lost the paired page field before finalization")
	}
	standalone, _, err := standaloneLegacyNavigation(rendered.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	title := set.RecipeReferences[0].Pointer.Title
	cells := compactHTMLNodes(t, string(standalone), func(n *html.Node) bool {
		section := navigationAncestor(n, "section")
		return n.Type == html.ElementNode && n.Data == "td" && navigationNodeText(n) == title && section != nil && navigationAttr(section, "id") == set.Book1.Sections[0].NavigationTarget()
	})
	if len(cells) != 1 || navigationNodeText(navigationAncestor(cells[0], "tr")) != title+" Recorded serving" {
		t.Fatal("standalone meal did not retain only its recorded recipe and serving text")
	}
	before := navigationTestElement(t, rendered.Bytes(), "data-navigation-fixed", "B1-LETTER-01")
	after := navigationTestElement(t, standalone, "data-navigation-fixed", "B1-LETTER-01")
	if !strings.Contains(navigationNodeText(before), "Not available") || navigationNodeText(before) != navigationNodeText(after) {
		t.Fatal("standalone meal navigation changed the unrelated letter gap")
	}
}

func TestNavigationAllNativeRecipeProjectionsRetainOccurrences(t *testing.T) {
	_, set := pairReferenceFixture(t)
	first := set.Book2.MealSections[0].Recipes[0]
	first.Serving = "Recorded serving"
	first.Ingredients = []IngredientLine{{Name: "Synthetic ingredient", SourceID: "ingredient", SourceOrdinal: 1}}
	second := first
	second.Number, second.RecipeVersion = 2, "second-source-version"
	set.Book2.MealSections[0].Recipes[0] = first
	set.Book2.MealSections = append(set.Book2.MealSections, MealSection{Title: "School Tiffin", Recipes: []RecipeCard{second}})
	refs, err := completeNavigationReferences(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	var pointers []bookdocx.RecipeReference
	for _, ref := range refs {
		pointers = append(pointers, ref.Pointer)
	}
	category, err := nativeOccurrenceIndexTable([][]string{{first.RecipeID, first.Title, "Source field", "Source value"}, {second.RecipeID, second.Title, "Source field", "Source value"}}, []RecipeCard{first, second})
	if err != nil {
		t.Fatal(err)
	}
	schedule := Section{Stage: &StagePage{Facet: "schedule", Current: &AgeStage{}}, WeeklyMealPlan: WeeklyMealPlanFromSections(set.Book2.MealSections)}
	for _, projection := range []struct {
		name, code string
		book       int
		blocks     []bookdocx.Block
		want       []bookdocx.RecipeReference
	}{
		{"selected index", "B2-03", 2, nativeRecipeIndex(set.Book2.MealSections, nil), nil},
		{"school tiffin", "B1-22", 1, nativeRecipeIndex(set.Book2.MealSections, []string{"School Tiffin"}), pointers[1:]},
		{"serving", "B2-05", 2, nativeServing(set.Book2), nil},
		{"texture", "B2-28", 2, nativeServing(set.Book2), pointers},
		{"ingredients", "B2-54", 2, nativeIngredientIndex(set.Book2), pointers},
		{"category", "B2-16", 2, []bookdocx.Block{category}, pointers},
		{"meal plan", "B1-19", 1, nativeStageDetails(schedule), pointers},
		{"chapter index", "B1-19", 1, nativeSection(Section{BlockID: "B1-RECIPEINDEX-01", RecipeLinkIndex: ChapterRecipeIndex(set.Book2.MealSections)}), pointers},
	} {
		t.Run(projection.name, func(t *testing.T) {
			doc := bookdocx.ReaderDocument{
				Document: bookdocx.Document{Book: projection.book}, RecipeReferences: pointers,
				Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: projection.code, Content: bookdocx.Module{Blocks: projection.blocks}}}},
			}
			var body strings.Builder
			display := projectRecipeLists(doc)
			readerBlocks(&body, display.Nodes[0].Module.Content.Blocks, projection.code, nil)
			input := []byte("<table><tbody>" + body.String() + "</tbody></table>")
			paired, err := applyNavigationOccurrences(input, doc, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, ref := range projection.want {
				if !strings.Contains(string(paired), `data-navigation-target="`+navigationRecipeID(2, ref)+`"`) {
					t.Fatalf("projection lost selected occurrence %d", ref.Number)
				}
			}
			if projection.book == 1 {
				standalone, err := applyNavigationOccurrences(input, doc, false)
				if err != nil || strings.Contains(string(standalone), "page not available") || strings.Contains(string(standalone), "data-navigation-target=") || strings.Contains(string(standalone), " (Book 2,") {
					t.Fatalf("standalone projection claimed an unmeasured remote page: %v", err)
				}
				before, err := html.Parse(bytes.NewReader(input))
				if err != nil {
					t.Fatal(err)
				}
				after, err := html.Parse(bytes.NewReader(standalone))
				if err != nil || navigationNodeText(before) != navigationNodeText(after) {
					t.Fatalf("standalone projection changed its source text: %v", err)
				}
			}
		})
	}
}
