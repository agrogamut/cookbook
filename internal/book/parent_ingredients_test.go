package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func parentIngredientFixture(t *testing.T, language string) (Book2, bookdocx.ReaderDocument) {
	t.Helper()
	b := Book2{Metadata: Metadata{Language: language}, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{
		RecipeID: "MG-R-00285", Title: "Source recipe", Number: 1, Serving: "42.30 g",
		Ingredients: []IngredientLine{
			{Name: "Amaranth grain", Bengali: "রাজগিরা", Quantity: "0.30 g"},
			{Name: "Potable water [filtered]", Bengali: "পানীয় জল", Quantity: "42 g", SourceID: "WBING0080", SourceOrdinal: 4},
		},
		MethodSteps: []string{"Use [fresh] water."},
	}}}}}
	bindings := NativeBindings(profile.Stored{}, Set{Book1: Book1{Metadata: b.Metadata}, Book2: b})
	titles, err := bookdocx.ModuleTitles(2, language, "v1")
	if err != nil {
		t.Fatal(err)
	}
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2, Language: language}}
	for _, code := range []string{"B2-09", "B2-54", "B2-07"} {
		module := bookdocx.ReaderModule{Code: code, Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: titles[code]}}}}}}
		if code != "B2-07" {
			module.Content = bindings.Books[1].Modules[code]
		}
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &module})
	}
	return b, doc
}

func TestParentIngredientLanguageAndIndexPreserveSource(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			b, doc := parentIngredientFixture(t, language)
			before, _ := json.Marshal([]any{b, doc})
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, ReaderOptions{Book2: &b}); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind2, b.Metadata, &b); err != nil {
				t.Fatal(err)
			}
			for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				text := compactNodeText(parseParentHTML(t, output))
				for _, want := range []string{"Amaranth grain", "Potable water [filtered]", "0.30 g", "42 g", "Use [fresh] water."} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s lost %q", route, want)
					}
				}
				for _, ingredient := range b.MealSections[0].Recipes[0].Ingredients {
					if strings.Contains(text, ingredient.Bengali) != (language != "en") {
						t.Fatalf("%s changed language boundary for %q", route, ingredient.Bengali)
					}
				}
				forbidden := []string{"WBING0080", "MG-R-00285"}
				if language == "en" {
					forbidden = append(forbidden, "Amaranth grain []")
				}
				for _, forbidden := range forbidden {
					if strings.Contains(text, forbidden) {
						t.Fatalf("%s retained %q", route, forbidden)
					}
				}
				indexLabel := "Amaranth grain"
				if language != "en" {
					indexLabel += " []"
				}
				if route == "native" {
					reference := indexLabel + ": Source recipe"
					if !strings.Contains(text, reference) || strings.Contains(text, reference+" (") {
						t.Fatal("ingredient index lost its recipe reference or retained a source position")
					}
				}
			}
			after, _ := json.Marshal([]any{b, doc})
			if !bytes.Equal(before, after) {
				t.Fatal("source model or internal bindings changed")
			}
		})
	}
}

func TestParentIngredientUnknownNamesAndSourceBlocksStayGuarded(t *testing.T) {
	b, doc := parentIngredientFixture(t, "en")
	source := nativeText("Exact supplied wording: পানীয় জল [fresh].")
	source.Source = "pinned-source"
	doc.Nodes[0].Module.Content.Entries[0].Blocks = append(doc.Nodes[0].Module.Content.Entries[0].Blocks, source)
	prepared, err := PrepareParentReader(doc, ReaderOptions{Book2: &b})
	if err != nil {
		t.Fatal(err)
	}
	blocks := prepared.Nodes[0].Module.Content.Entries[0].Blocks
	if got := blocks[len(blocks)-1]; got.Source != source.Source || got.Paragraph.Runs[0].Text != source.Paragraph.Runs[0].Text {
		t.Fatal("source-owned wording changed")
	}
	b.MealSections[0].Recipes[0].Ingredients[0].Name = "Amaranth grain [WBING9999]"
	for _, legacy := range []bool{false, true} {
		var output bytes.Buffer
		if legacy {
			err = RenderHTML(&output, Kind2, b.Metadata, b)
		} else {
			err = RenderReaderHTML(&output, doc, ReaderOptions{Book2: &b})
		}
		if err == nil || output.Len() != 0 || !strings.Contains(err.Error(), "WBING9999") {
			t.Fatalf("unknown ingredient code was accepted: %v", err)
		}
	}
}
