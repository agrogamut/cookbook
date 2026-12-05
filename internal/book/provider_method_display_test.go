package book

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/xlsx"
	"golang.org/x/net/html"
)

func methodDisplaySource(t *testing.T) (providerMethodErrata, *xlsx.Sheet) {
	t.Helper()
	var source providerMethodErrata
	if err := json.Unmarshal(providerMethodErrataJSON, &source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../" + source.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	if nativeHash(string(data)) != source.WorkbookSHA256 {
		t.Fatal("method source workbook changed")
	}
	sheet, err := xlsx.Load("../../"+source.Workbook, source.Sheet, 4)
	if err != nil {
		t.Fatal(err)
	}
	return source, sheet
}

func TestProviderMethodDisplayExactSourceCorpus(t *testing.T) {
	source, sheet := methodDisplaySource(t)
	if len(sheet.Rows) != 1000 || len(source.Rows) != 93 {
		t.Fatal("method source scope changed")
	}
	corrected := 0
	for i, row := range sheet.Rows {
		id, raw := row[sheet.Index("recipe_id")], row[sheet.Index("preparation_method_full")]
		card := RecipeCard{RecipeID: id, RecipeVersion: source.RecipeVersion, Source: "provider", Serving: row[sheet.Index("serving_size_g")] + " g", MethodSteps: splitMethodSteps(raw)}
		before, _ := json.Marshal(card)
		display, err := parentRecipeMethod(card)
		if err != nil {
			t.Fatal(err)
		}
		rule, pinned := source.Rows[id]
		if pinned {
			corrected++
			if rule.Row != i+5 || nativeHash(raw) != rule.RawSHA256 || len(card.MethodSteps) != 1 || !display.Numbered {
				t.Fatalf("source identity mismatch: %s", id)
			}
			shown := display.Steps[0]
			if len(shown) != len(raw) || shown[:rule.ByteOffset] != raw[:rule.ByteOffset] || shown[rule.ByteOffset+1:] != raw[rule.ByteOffset+1:] || shown[rule.ByteOffset] != '5' {
				t.Fatalf("changed nonordinal content: %s", id)
			}
			_, markers := methodCorpusOracle(shown)
			if len(markers) != 5 {
				t.Fatalf("corrected sequence invalid: %s", id)
			}
			if !reflect.DeepEqual(splitMethodSteps(raw), []string{raw}) {
				t.Fatal("general parser no longer rejects duplicate sequence")
			}
		} else if !reflect.DeepEqual(display.Steps, card.MethodSteps) || display.Numbered {
			t.Fatalf("unpinned method changed: %s", id)
		}
		if display.Qualification != sourcePortionQualification {
			t.Fatalf("source prerequisite qualification missing: %s", id)
		}
		after, _ := json.Marshal(card)
		if !bytes.Equal(before, after) {
			t.Fatal("raw source method changed")
		}
	}
	if corrected != 93 {
		t.Fatalf("corrected %d source rows", corrected)
	}
}

func TestProviderMethodDisplayNativeAndLegacy(t *testing.T) {
	source, sheet := methodDisplaySource(t)
	s, set := pairReferenceFixture(t)
	card := &set.Book2.MealSections[0].Recipes[0]
	row := sheet.Rows[289-5]
	card.RecipeID, card.Title = row[sheet.Index("recipe_id")], row[sheet.Index("recipe_name")]
	card.RecipeVersion, card.Source = source.RecipeVersion, "provider"
	card.Serving = row[sheet.Index("serving_size_g")] + " g"
	card.MethodSteps = splitMethodSteps(row[sheet.Index("preparation_method_full")])
	set.Book2.SelectionRuns = []SelectionRun{selectionRun("", models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}})}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("selected method reference: %v", omissions)
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("selected method fixture: %v", err)
	}
	before, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	pair := native.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 || pair.References[0] != set.RecipeReferences[0].Pointer {
		t.Fatalf("selected method pair: %+v", pair)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	rawDoc, _ := json.Marshal(doc)
	if !bytes.Contains(rawDoc, []byte(card.MethodSteps[0])) {
		t.Fatal("raw native method lost")
	}
	var reader, legacy bytes.Buffer
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	for _, request := range native.Books {
		if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
			t.Fatalf("book%d method pair: %v", request.Book, err)
		}
	}
	if err := RenderReaderHTML(&reader, doc, options); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
		t.Fatal(err)
	}
	want, err := parentRecipeMethod(*card)
	if err != nil {
		t.Fatal(err)
	}
	for route, output := range map[string]string{"native": reader.String(), "legacy": legacy.String()} {
		cards := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactClass(n, "recipe") })
		if len(cards) != 1 {
			t.Fatalf("%s: recipe count %d", route, len(cards))
		}
		text := compactNodeText(cards[0])
		if !strings.Contains(text, want.Steps[0]) || strings.Contains(text, card.MethodSteps[0]) || strings.Count(text, sourcePortionQualification) != 1 || !strings.Contains(text, "100 mL") || !strings.Contains(text, "serve the prescribed portion under adult supervision.") {
			t.Fatalf("%s: method correction or source qualification missing", route)
		}
	}
	after, _ := json.Marshal(set)
	afterDoc, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !bytes.Equal(rawDoc, afterDoc) {
		t.Fatal("render mutated source or selected record")
	}
	for _, tc := range []struct {
		name   string
		change func(*ReaderOptions)
		want   string
	}{
		{"missing-identity", func(o *ReaderOptions) { o.ExpectedBook = 0 }, "reader output does not match its expected book and language"},
		{"missing-pair", func(o *ReaderOptions) { o.PairedReferences = nil }, "paired recipe reference outcome is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := options
			tc.change(&changed)
			var rejected bytes.Buffer
			if err := RenderReaderHTML(&rejected, doc, changed); err == nil || err.Error() != tc.want || rejected.Len() != 0 {
				t.Fatalf("method context guard: got %v and %d bytes, want %q and zero bytes", err, rejected.Len(), tc.want)
			}
		})
	}
	for _, mutate := range []func(*RecipeCard){
		func(c *RecipeCard) { c.RecipeVersion = "changed" },
		func(c *RecipeCard) { c.Source = "case_source" },
		func(c *RecipeCard) { c.RecipeID = "MG-R-00001" },
		func(c *RecipeCard) { c.SourceCandidateID = "different-source" },
		func(c *RecipeCard) { c.MethodSteps = []string{c.MethodSteps[0] + " changed"} },
	} {
		changed := *card
		mutate(&changed)
		view, err := parentRecipeMethod(changed)
		if err != nil || view.Numbered || !reflect.DeepEqual(view.Steps, changed.MethodSteps) {
			t.Fatal("unpinned source method altered")
		}
	}
	for _, holdBook := range []int{1, 2} {
		copy := doc
		if err := json.Unmarshal(rawDoc, &copy); err != nil {
			t.Fatal(err)
		}
		copyTestOmissionAuthority(t, doc, copy)
		opts := options
		b1, b2 := *options.Book1, *options.Book2
		opts.Book1, opts.Book2 = &b1, &b2
		if holdBook == 1 {
			b1.RecipeHold = &models.RecipeHold{}
		} else {
			b2.RecipeHold = &models.RecipeHold{}
		}
		if err := prepareParentRecipeDisplay(&copy, opts); err != nil {
			t.Fatal(err)
		}
		held, _ := json.Marshal(copy)
		if !bytes.Equal(rawDoc, held) {
			t.Fatal("held projection bypassed")
		}
	}
	for _, node := range doc.Nodes {
		if node.Module != nil {
			for i := range node.Module.Content.Entries {
				node.Module.Content.Entries[i].SourceKey = "different-source-key"
			}
		}
	}
	beforeMismatch, _ := json.Marshal(doc)
	if err := prepareParentRecipeDisplay(&doc, options); err != nil {
		t.Fatal(err)
	}
	afterMismatch, _ := json.Marshal(doc)
	if !bytes.Equal(beforeMismatch, afterMismatch) {
		t.Fatal("different source-qualified entry altered")
	}
}
