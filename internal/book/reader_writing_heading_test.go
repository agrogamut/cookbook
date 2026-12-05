package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestReaderWritingHeadingNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, long := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/long=%t", language, long), func(t *testing.T) {
				var rows [][]string
				if long {
					for i := range 40 {
						rows = append(rows, []string{fmt.Sprintf("ROW-%02d", i), "", "", ""})
					}
				}
				blocks := nativeWritingHeading("When you cooked this", nativeWritingTable([]string{"Tried on", "Amount accepted", "Response", "Parent note"}, rows, 2))
				before, _ := json.Marshal(blocks)
				var body strings.Builder
				readerBlocks(&body, blocks, "B2-48", readerTestLocale(t, language))
				_, pages := readerNativePDF(t, language, `<div style="height:225mm">PRECEDING</div><table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
				found := false
				for _, page := range pages {
					text := strings.Join(strings.Fields(page), " ")
					if strings.Contains(text, "When you cooked this") {
						found = true
						if !strings.Contains(text, "Tried on") || (long && !strings.Contains(text, "ROW-")) {
							t.Fatal("writing label separated from its form")
						}
					}
					if strings.Contains(text, "ROW-") && !strings.Contains(text, "When you cooked this") {
						t.Fatal("form continuation lost writing label")
					}
				}
				if !found {
					t.Fatal("writing label missing")
				}
				want := 8
				if long {
					want = 120
					for i := range 40 {
						if strings.Count(strings.Join(pages, " "), fmt.Sprintf("ROW-%02d", i)) != 1 {
							t.Fatal("writing row lost or duplicated")
						}
					}
				}
				if strings.Count(body.String(), `class="write-line"`) != want {
					t.Fatal("writing cells changed")
				}
				after, _ := json.Marshal(blocks)
				if !bytes.Equal(before, after) {
					t.Fatal("writing form source mutated")
				}
			})
		}
	}
}

func TestReaderParentProvenanceNames(t *testing.T) {
	stored, set := pairReferenceFixture(t)
	card := &set.Book2.MealSections[0].Recipes[0]
	card.RecipeID, card.Title, card.ReviewStatus = "MG-R-00285", "Exact recipe title", "Exact status"
	set.Book2.SelectionRuns = []SelectionRun{selectionRun("", models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}})}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("selected provenance reference: %v", omissions)
	}
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("selected provenance fixture: %v", err)
	}
	before, _ := json.Marshal(set)
	native := NativeBindings(stored, set)
	boundBefore, _ := json.Marshal(native.Books)
	pair := native.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 || pair.References[0] != set.RecipeReferences[0].Pointer {
		t.Fatalf("selected provenance pair: %+v", pair)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	for _, request := range native.Books {
		if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
			t.Fatalf("book%d provenance pair: %v", request.Book, err)
		}
	}
	blocks := native.Books[1].Modules["B2-56"].Blocks
	if len(blocks) == 0 {
		t.Fatal("raw provenance record is missing")
	}
	head := blocks[0]
	if head.Role != "provenance-heading" || head.Paragraph == nil || parentBook2Runs(head.Paragraph.Runs) != card.RecipeID {
		t.Fatal("raw provenance heading lost its source identity")
	}
	rawBlocks, err := json.Marshal(blocks)
	if err != nil || !strings.Contains(string(rawBlocks), "Source review status: Exact status") {
		t.Fatal("raw provenance lost the recorded source status")
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	rawBefore, _ := json.Marshal(doc)
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	if records := compactHTMLNodes(t, out.String(), func(n *html.Node) bool { return compactClass(n, "reader-provenance") }); len(records) != 0 {
		t.Fatalf("parent output exposed %d provenance records", len(records))
	}
	sections := compactHTMLNodes(t, out.String(), func(n *html.Node) bool { return n.Data == "section" && compactAttr(n, "data-module") == "B2-56" })
	for _, section := range sections {
		if strings.Contains(compactNodeText(section), "Source review status: Exact status") {
			t.Fatal("signoff exposed the removed provenance section")
		}
	}
	if !strings.Contains(readerVisibleText(t, out.String()), card.Title) {
		t.Fatal("parent output lost the selected recipe name")
	}
	if strings.Contains(compactNodeText(parseParentHTML(t, out.String())), card.RecipeID) {
		t.Fatal("private recipe code leaked")
	}
	t.Run("unknown-provenance-identity", func(t *testing.T) {
		var changed bookdocx.ReaderDocument
		if err := json.Unmarshal(rawBefore, &changed); err != nil {
			t.Fatal(err)
		}
		copyTestOmissionAuthority(t, doc, changed)
		found := 0
		for _, node := range changed.Nodes {
			if node.Module != nil && node.Module.Code == "B2-56" {
				node.Module.Content.Blocks[0].Paragraph.Runs[0].Text = "MG-R-UNRESOLVED"
				found++
			}
		}
		if found != 1 {
			t.Fatalf("provenance destination count: %d", found)
		}
		const want = `parent page blocked at B2-56/block/0: unresolved code "MG-R-UNRESOLVED"`
		if _, err := PrepareParentReader(changed, options); err == nil || err.Error() != want {
			t.Fatalf("direct provenance guard: got %v, want %q", err, want)
		}
		var rejected bytes.Buffer
		if err := RenderReaderHTML(&rejected, changed, options); err == nil || err.Error() != want || rejected.Len() != 0 {
			t.Fatalf("public provenance guard: got %v and %d bytes, want %q and zero bytes", err, rejected.Len(), want)
		}
	})
	after, _ := json.Marshal(set)
	rawAfter, _ := json.Marshal(doc)
	boundAfter, _ := json.Marshal(native.Books)
	if !bytes.Equal(before, after) || !bytes.Equal(rawBefore, rawAfter) || !bytes.Equal(boundBefore, boundAfter) {
		t.Fatal("provenance rendering changed the source model or document")
	}
}
