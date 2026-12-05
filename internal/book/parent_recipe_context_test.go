package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/bookmasters"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func recipeContextFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	set.Book1.Metadata.GenerationDate = set.AsOf
	set.Book2.Metadata.GenerationDate = set.AsOf
	s.DateOfBirth = set.AsOf.AddDate(-3, 0, 0)
	set.Book1.Child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
	set.Book2.Child.DateOfBirth = set.Book1.Child.DateOfBirth
	child, _, err := s.ToChildProfile(set.AsOf)
	if err != nil || child.AgeMonths != 36 || set.Book1.Child.AgeMonths != child.AgeMonths || set.Book2.Child.AgeMonths != child.AgeMonths {
		t.Fatalf("inconsistent recipe context fixture ages: %v", err)
	}
	card := set.Book2.MealSections[0].Recipes[0]
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	return s, set
}

func TestRecipeSourceContextSeparateFromSelection(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprintf("reason=%t", selected), func(t *testing.T) {
			s, set := recipeContextFixture(t)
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
			options := parentFixtureOptions(t, s, set, native, 2)
			beforeDoc, _ := json.Marshal(doc)
			beforeOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
			if err := RenderReaderHTML(&reader, doc, options); err != nil {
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
			afterDoc, _ := json.Marshal(doc)
			afterOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
			if !bytes.Equal(before, after) || !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeOptions, afterOptions) {
				t.Fatal("source card, document or reader context changed")
			}
		})
	}
}

func TestParentIngredientIndexNamesWithoutOccurrenceNumbers(t *testing.T) {
	s, set := recipeContextFixture(t)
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
	options := parentFixtureOptions(t, s, set, native, 2)
	beforeOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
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
	afterOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) || !bytes.Equal(beforeOptions, afterOptions) {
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
	s, set := recipeContextFixture(t)
	doc, native := beverageGapDocument(t, s, set)
	options := parentFixtureOptions(t, s, set, native, 2)
	beforeOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	raw, _ := json.Marshal(doc)
	promise := parentBook2MasterText["p47"].Source
	master, _, err := bookmasters.Read(2, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(growthLogXMLText(t, string(growthLogZipMember(t, master, "word/document.xml"))), promise) {
		t.Fatal("source promise missing")
	}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, options); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, output.String()))
	if strings.Contains(text, "400-beverage") || strings.Contains(text, "No eligible selected beverage records or dedicated source master support") {
		t.Fatal("promise survived or honest gaps lost")
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(raw, after) {
		t.Fatal("raw master changed")
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "master/book2/en/v1/p47", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: promise + " changed"}}}}})
	drifted, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var direct bookdocx.ReaderDocument
	if err := json.Unmarshal(drifted, &direct); err != nil {
		t.Fatal(err)
	}
	const want = "parent Book 2 source changed at master/book2/en/v1/p47"
	if err := prepareParentBook2Prose(&direct); err == nil || err.Error() != want {
		t.Fatalf("changed source promise missed its source guard: %v", err)
	}
	output.Reset()
	if err := RenderReaderHTML(&output, doc, options); err == nil || err.Error() != want || output.Len() != 0 {
		t.Fatalf("changed source promise escaped its guard: %v", err)
	}
	afterOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	if !bytes.Equal(beforeOptions, afterOptions) {
		t.Fatal("beverage promise rendering changed the reader context")
	}
	cellDoc, _ := beverageGapDocument(t, s, set)
	changed := false
	for _, node := range cellDoc.Nodes {
		if node.Table == nil {
			continue
		}
		for ri := range node.Table.Rows {
			for ci := range node.Table.Rows[ri].Cells {
				for pi := range node.Table.Rows[ri].Cells[ci] {
					p := &node.Table.Rows[ri].Cells[ci][pi]
					if p.SourceSlot == "master/book2/en/v1/t1/r8/c3/p1" {
						p.Runs[0].Text += " changed"
						changed = true
					}
				}
			}
		}
	}
	if !changed {
		cellDoc.Nodes = append(cellDoc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "master/book2/en/v1/t1/r8/c3/p1", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: parentBook2MasterText["t1/r8/c3/p1"].Source + " changed"}}}}})
	}
	output.Reset()
	const cellError = "parent Book 2 source changed at master/book2/en/v1/t1/r8/c3/p1"
	if err := RenderReaderHTML(&output, cellDoc, options); err == nil || err.Error() != cellError || output.Len() != 0 {
		t.Fatalf("changed contents produced parent output: %v", err)
	}
}
