package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func parentIngredientFixture(t *testing.T, language string) (bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	b := Book2{Metadata: Metadata{Language: language}, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{
		RecipeID: "MG-R-00285", Title: "Source recipe", Number: 1, Serving: "42.30 g", Source: "provider", RecipeVersion: "synthetic-fixture",
		Ingredients: []IngredientLine{
			{Name: "Amaranth grain", Bengali: "রাজগিরা", Quantity: "0.30 g"},
			{Name: "Potable water [filtered]", Bengali: "পানীয় জল", Quantity: "42 g", SourceID: "WBING0080", SourceOrdinal: 4},
		},
		MethodSteps: []string{"Use [fresh] water."},
	}}}}}
	return parentCurrentDocument(t, 2, language, b.MealSections)
}

func TestParentIngredientLanguageAndIndexPreserveSource(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			doc, options := parentIngredientFixture(t, language)
			b, pair := options.Book2, options.PairedReferences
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
			if err := RenderHTML(&legacy, Kind2, b.Metadata, b); err != nil {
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
	doc, options := parentIngredientFixture(t, "en")
	b, pair := options.Book2, options.PairedReferences
	source := nativeText("Exact supplied wording: পানীয় জল [fresh].")
	source.Source = "pinned-source"
	entry := parentRecipeEntry(t, doc, "B2-09", "MG-R-00285")
	entry.Blocks = append(entry.Blocks, source)
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	blocks := parentRecipeEntry(t, prepared, "B2-09", "MG-R-00285").Blocks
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
