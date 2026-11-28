package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderRecipeModuleHeadingKeepsFirstEntry(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, precedingMM := range []int{60, 140, 200} {
			t.Run(fmt.Sprintf("%s/%dmm", language, precedingMM), func(t *testing.T) {
				doc := readerFixture(t, 2, language)
				var heading string
				for _, node := range doc.Nodes {
					if node.Module != nil && node.Module.Code == "B2-14" {
						for _, p := range node.Module.Title {
							for _, run := range p.Runs {
								heading += run.Text
							}
						}
						doc.Nodes = []bookdocx.ReaderNode{node}
						break
					}
				}
				if len(doc.Nodes) != 1 || heading == "" {
					t.Fatal("source Dinner module missing")
				}
				const title = "West Bengal Wheat flour (atta) & Masoor dal Stuffed flatbread"
				const method = "Cook the filling with about 50 mL liquid until moist and fully cooked."
				var rows [][]string
				for i := range 36 {
					rows = append(rows, []string{fmt.Sprintf("RECORD-%02d", i+1), ""})
				}
				doc.Nodes[0].Module.Content = bookdocx.Module{Entries: []bookdocx.Entry{{
					Blocks: []bookdocx.Block{nativeText(title), nativeText("Meal: Dinner; region: West Bengal / East India"), nativeText(method), nativeWritingTable([]string{"Date", "Parent note"}, rows, 0)},
				}}}
				before, _ := json.Marshal(doc)
				body := string(readerBody(doc, readerTestLocale(t, language)))
				if strings.Count(body, `class="write-line"`) != 36 {
					t.Fatal("recipe writing fields changed")
				}
				_, pages := readerNativePDF(t, language, fmt.Sprintf(`<div style="height:%dmm">PRECEDING</div>`, precedingMM)+body)
				compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
				headingPage, recipePage := -1, -1
				for i, p := range pages {
					if strings.Contains(compact(p), compact(heading)) && headingPage < 0 {
						headingPage = i
					}
					if strings.Contains(compact(p), compact(title)) && recipePage < 0 {
						recipePage = i
					}
				}
				if headingPage < 0 || headingPage != recipePage {
					t.Fatalf("module heading page=%d, first recipe page=%d: %q", headingPage+1, recipePage+1, pages)
				}
				if precedingMM > 127 && recipePage == 0 {
					t.Fatal("first recipe lost its half-page space reservation")
				}
				if !strings.Contains(compact(strings.Join(pages, "")), compact(method)) {
					t.Fatal("source method lost")
				}
				for i := range 36 {
					if strings.Count(strings.Join(pages, ""), fmt.Sprintf("RECORD-%02d", i+1)) != 1 {
						t.Fatalf("record row %d lost or duplicated", i+1)
					}
				}
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("recipe source changed during pagination")
				}
			})
		}
	}
}
