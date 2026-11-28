package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestRecipeSourceContextSeparateFromSelection(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprintf("reason=%t", selected), func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			card := &set.Book2.MealSections[0].Recipes[0]
			card.SelectionReasons = nil
			if selected {
				card.SelectionReasons = []string{"Recorded routine nutrition target"}
			}
			card.NutritionTags = []string{"Clinical tag: Constipation-support option", "Growth target: Calcium adequacy"}
			before, _ := json.Marshal(set)
			native := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			var reader, legacy bytes.Buffer
			if err := RenderReaderHTML(&reader, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
				t.Fatal(err)
			}
			for route, output := range map[string]string{"native": reader.String(), "legacy": legacy.String()} {
				cards := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactClass(n, "recipe") })
				if len(cards) != 1 {
					t.Fatalf("%s: %d cards", route, len(cards))
				}
				text := compactNodeText(cards[0])
				source := strings.Index(text, "Source recipe information")
				if source < 0 {
					t.Fatalf("%s: source context missing", route)
				}
				for _, tag := range []string{"Recipe category: Constipation-support option", "Recipe nutrition focus: Calcium adequacy"} {
					if strings.Count(text, tag) != 1 || strings.Index(text, tag) < source {
						t.Fatalf("%s: misplaced or missing source tag", route)
					}
				}
				if strings.Contains(text, "Clinical tag:") || strings.Contains(text, "Growth target:") {
					t.Fatalf("%s: technical source prefixes remain", route)
				}
				if selected {
					if reason := strings.Index(text, card.SelectionReasons[0]); reason < 0 || reason >= source || !strings.Contains(text[:source], "Chosen because") {
						t.Fatalf("%s: lost selection context", route)
					}
				} else if strings.Contains(text, "Chosen because") {
					t.Fatalf("%s: invented selection reason", route)
				}
			}
			after, _ := json.Marshal(set)
			if !bytes.Equal(before, after) {
				t.Fatal("source card changed")
			}
		})
	}
}

func TestParentIngredientIndexNamesWithoutOccurrenceNumbers(t *testing.T) {
	s, set := pairReferenceFixture(t)
	card := &set.Book2.MealSections[0].Recipes[0]
	card.Ingredients = []IngredientLine{{SourceID: "ING-SYNTHETIC", SourceOrdinal: 4, Name: "Recorded grain (whole)", Quantity: "2 g"}}
	before, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	if !bytes.Contains(raw, []byte(card.RecipeID+" (4)")) {
		t.Fatal("raw occurrence locator missing")
	}
	var rendered bytes.Buffer
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}
	if err := RenderReaderHTML(&rendered, doc, options); err != nil {
		t.Fatal(err)
	}
	modules := compactHTMLNodes(t, rendered.String(), func(n *html.Node) bool { return compactAttr(n, "data-module") == "B2-54" })
	if len(modules) != 1 {
		t.Fatal("ingredient index missing")
	}
	text := compactNodeText(modules[0])
	if !strings.Contains(text, "Recorded grain (whole)") || !strings.Contains(text, card.Title) || strings.Contains(text, "(4)") {
		t.Fatalf("unexpected index: %s", text)
	}
	after, _ := json.Marshal(set)
	afterDoc, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
		t.Fatal("source occurrence was changed")
	}
	line := parentBook2Runs(nativeIngredientIndex(set.Book2)[0].Paragraph.Runs)
	for _, tc := range []struct {
		text, slot string
		options    ReaderOptions
	}{
		{line, "B2-44", options}, {line + " changed", "B2-54", options}, {line, "B2-54", ReaderOptions{}},
	} {
		if got := parentIngredientIndexText(tc.text, tc.options, tc.slot); got != tc.text {
			t.Fatal("unmatched text changed")
		}
	}
}

func TestParentBeveragePromiseOmittedWithGapsPreserved(t *testing.T) {
	s, set := pairReferenceFixture(t)
	doc := beverageGapDocument(t, s, set)
	raw, _ := json.Marshal(doc)
	promise := parentBook2MasterText["p47"].Source
	if !strings.Contains(claimParagraphs(doc)["master/book2/en/v1/p47"], promise) {
		t.Fatal("source promise missing")
	}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, output.String()))
	if strings.Contains(text, promise) || strings.Count(text, "No 400-record collection is claimed.") != 8 {
		t.Fatal("promise survived or honest gaps lost")
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(raw, after) {
		t.Fatal("raw master changed")
	}
	for _, node := range doc.Nodes {
		if node.Paragraph != nil && node.Paragraph.SourceSlot == "master/book2/en/v1/p47" {
			node.Paragraph.Runs[0].Text += " changed"
		}
	}
	output.Reset()
	if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err == nil || output.Len() != 0 {
		t.Fatal("changed source promise escaped guard")
	}
}
