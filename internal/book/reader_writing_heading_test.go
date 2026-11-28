package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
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
	b1, b2 := recordedParentBooks()
	b2.MealSections = []MealSection{{Recipes: []RecipeCard{{RecipeID: "MG-R-00285", Title: "Exact recipe title", Source: "provider"}}}}
	doc := recordedParentDocument(2, b1, b2)
	doc.Nodes[0].Module.Code = "B2-56"
	head := nativeText("MG-R-00285")
	head.Role = "provenance-heading"
	doc.Nodes[0].Module.Content.Blocks = []bookdocx.Block{head, nativeText("Source review status: Exact status")}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, ReaderOptions{Book1: &b1, Book2: &b2}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `reader-provenance`) || !strings.Contains(out.String(), "Recipe: Exact recipe title") || !strings.Contains(out.String(), "Source review status: Exact status") {
		t.Fatal("parent name projection lost source-record grouping")
	}
	if strings.Contains(out.String(), "MG-R-00285") {
		t.Fatal("private recipe code leaked")
	}
}
