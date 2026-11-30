package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func parentIngredientFixture(t *testing.T, language string) (Book2, bookdocx.ReaderDocument, PairedReferenceExpectation) {
	t.Helper()
	b := Book2{Metadata: Metadata{Language: language}, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{
		RecipeID: "MG-R-00285", Title: "Source recipe", Number: 1, Serving: "42.30 g", Source: "provider", RecipeVersion: "synthetic-fixture",
		Ingredients: []IngredientLine{
			{Name: "Amaranth grain", Bengali: "রাজগিরা", Quantity: "0.30 g"},
			{Name: "Potable water [filtered]", Bengali: "পানীয় জল", Quantity: "42 g", SourceID: "WBING0080", SourceOrdinal: 4},
		},
		MethodSteps: []string{"Use [fresh] water."},
	}}}}}
	card := b.MealSections[0].Recipes[0]
	b.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	asOf := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	stored := profile.Stored{ChildID: "synthetic-ingredient-child", DisplayName: "Synthetic ingredient child", DateOfBirth: time.Date(2023, 1, 15, 0, 0, 0, 0, time.UTC), LanguageID: language}
	child := ChildSummary{DisplayName: stored.DisplayName, DateOfBirth: stored.DateOfBirth.Format("2006-01-02"), AgeMonths: 36, AgeLabel: "3 years", Language: language}
	b.Metadata.GenerationDate = asOf
	b.Child = child
	set := Set{ChildID: stored.ChildID, AsOf: asOf, Book1: Book1{Metadata: b.Metadata, Child: child}, Book2: b}
	cp, _, err := stored.ToChildProfile(asOf)
	if err != nil || cp.AgeMonths != 36 || set.Book1.Child != set.Book2.Child || set.Book1.Child.DisplayName != stored.DisplayName || set.Book1.Child.DateOfBirth != stored.DateOfBirth.Format("2006-01-02") {
		t.Fatalf("incoherent selected profile: age=%d err=%v", cp.AgeMonths, err)
	}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(b)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("fixture reference unavailable: %v", omissions)
	}
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid selected fixture: %v", err)
	}
	bindings := NativeBindings(stored, set)
	pair := bindings.PairedReferenceExpectation()
	if language == "en" && (pair.State != "available" || len(pair.References) != 1) || language != "en" && pair.State != "unavailable" {
		t.Fatalf("unexpected pair outcome: %+v", pair)
	}
	titles, err := bookdocx.ModuleTitles(2, language, "v1")
	if err != nil {
		t.Fatal(err)
	}
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2, Language: language}}
	doc.RecipeReferences = append([]bookdocx.RecipeReference(nil), bindings.Books[1].RecipeReferences...)
	for _, code := range []string{"B2-09", "B2-54", "B2-07"} {
		module := bookdocx.ReaderModule{Code: code, Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: titles[code]}}}}}}
		if code != "B2-07" {
			module.Content = bindings.Books[1].Modules[code]
		}
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &module})
	}
	return b, doc, pair
}

func TestParentIngredientLanguageAndIndexPreserveSource(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			b, doc, pair := parentIngredientFixture(t, language)
			book1 := Book1{Metadata: b.Metadata, Child: b.Child}
			options := ReaderOptions{Book1: &book1, Book2: &b, ExpectedBook: 2, ExpectedLanguage: language, PairedReferences: &pair}
			if language == "en" {
				if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
					t.Fatalf("invalid selected pair: %v", err)
				}
			}
			before, _ := json.Marshal([]any{options.Book1, options.Book2, pair, doc})
			var native, legacy bytes.Buffer
			route := "native"
			if language != "en" {
				err := RenderReaderHTML(&native, doc, options)
				want := "paired recipe reference outcome is unavailable: Recipe pair references withheld: named reference wording is available only in English."
				if err == nil || err.Error() != want || native.Len() != 0 {
					t.Fatalf("unavailable localized pair: %v, bytes %d", err, native.Len())
				}
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				native.WriteString(string(readerBody(prepared, readerTestLocale(t, language))))
				route = "direct fragment"
			} else {
				if err := RenderReaderHTML(&native, doc, options); err != nil {
					t.Fatal(err)
				}
			}
			if err := RenderHTML(&legacy, Kind2, b.Metadata, &b); err != nil {
				t.Fatal(err)
			}
			for outputRoute, output := range map[string]string{route: native.String(), "legacy": legacy.String()} {
				text := compactNodeText(parseParentHTML(t, output))
				for _, want := range []string{"Amaranth grain", "Potable water [filtered]", "0.30 g", "42 g", "Use [fresh] water."} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s lost %q", outputRoute, want)
					}
				}
				for _, ingredient := range b.MealSections[0].Recipes[0].Ingredients {
					if strings.Contains(text, ingredient.Bengali) != (language != "en") {
						t.Fatalf("%s changed language boundary for %q", outputRoute, ingredient.Bengali)
					}
				}
				forbidden := []string{"WBING0080", "MG-R-00285"}
				if language == "en" {
					forbidden = append(forbidden, "Amaranth grain []")
				}
				for _, forbidden := range forbidden {
					if strings.Contains(text, forbidden) {
						t.Fatalf("%s retained %q", outputRoute, forbidden)
					}
				}
				indexLabel := "Amaranth grain"
				if language != "en" {
					indexLabel += " []"
				}
				if outputRoute != "legacy" {
					reference := indexLabel + ": Source recipe"
					if !strings.Contains(text, reference) || strings.Contains(text, reference+" (") {
						t.Fatal("ingredient index lost its recipe reference or retained a source position")
					}
				}
			}
			after, _ := json.Marshal([]any{options.Book1, options.Book2, pair, doc})
			if !bytes.Equal(before, after) {
				t.Fatal("source model or internal bindings changed")
			}
		})
	}
}

func TestParentIngredientUnknownNamesAndSourceBlocksStayGuarded(t *testing.T) {
	b, doc, pair := parentIngredientFixture(t, "en")
	book1 := Book1{Metadata: b.Metadata, Child: b.Child}
	options := ReaderOptions{Book1: &book1, Book2: &b, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	source := nativeText("Exact supplied wording: পানীয় জল [fresh].")
	source.Source = "pinned-source"
	doc.Nodes[0].Module.Content.Entries[0].Blocks = append(doc.Nodes[0].Module.Content.Entries[0].Blocks, source)
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	blocks := prepared.Nodes[0].Module.Content.Entries[0].Blocks
	if got := blocks[len(blocks)-1]; got.Source != source.Source || got.Paragraph.Runs[0].Text != source.Paragraph.Runs[0].Text {
		t.Fatal("source-owned wording changed")
	}
	b.MealSections[0].Recipes[0].Ingredients[0].Name = "Amaranth grain [WBING9999]"
	before, _ := json.Marshal([]any{options.Book1, options.Book2, pair, doc})
	want := `parent page blocked at MG-R-00285/ingredient/1/name: unresolved code "WBING9999"`
	if _, err := PrepareParentReader(doc, options); err == nil || err.Error() != want {
		t.Fatalf("direct ingredient guard: %v", err)
	}
	for _, legacy := range []bool{false, true} {
		var output bytes.Buffer
		if legacy {
			err = RenderHTML(&output, Kind2, b.Metadata, b)
		} else {
			err = RenderReaderHTML(&output, doc, options)
		}
		if err == nil || output.Len() != 0 || err.Error() != want {
			t.Fatalf("unknown ingredient code was accepted: %v", err)
		}
	}
	after, _ := json.Marshal([]any{options.Book1, options.Book2, pair, doc})
	if !bytes.Equal(before, after) {
		t.Fatal("ingredient rejection changed source or reader context")
	}
}
