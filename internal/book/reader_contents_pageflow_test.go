package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderPageFlowBook2ContentsTail(t *testing.T) {
	defer ShutdownBrowser()
	for _, tc := range []struct {
		precedingMM int
		wantJoined  bool
	}{{0, true}, {30, false}, {100, true}, {160, true}} {
		precedingMM := tc.precedingMM
		t.Run(fmt.Sprintf("%dmm", precedingMM), func(t *testing.T) {
			doc := readerFixture(t, 2, "en")
			start, end := -1, -1
			var source *bookdocx.ReaderTable
			var chapter string
			text := func(p bookdocx.ReaderParagraph) string {
				var s string
				for _, run := range p.Runs {
					s += run.Text
				}
				return s
			}
			for i, node := range doc.Nodes {
				if node.Table != nil && node.Table.ContextParagraphs == 1 && len(node.Table.Rows[0].Cells) == 3 {
					start, source = i-1, node.Table
				}
				if source != nil && node.Paragraph != nil && node.Paragraph.Style == "Heading1" {
					chapter = text(*node.Paragraph)
				}
				if source != nil && node.Module != nil {
					node.Module.Content = bookdocx.Module{Gap: "No recorded profile values were supplied."}
					end = i + 1
					break
				}
			}
			if start < 0 || end <= start || chapter == "" || len(source.Rows) != 10 {
				t.Fatal("complete source contents and first chapter missing")
			}
			doc.Nodes = doc.Nodes[start:end]
			before, _ := json.Marshal(doc)
			body := fmt.Sprintf(`<div style="height:%dmm"></div>`, precedingMM) + string(readerBody(doc, readerTestLocale(t, "en")))
			pdf, _ := readerNativePDF(t, "en", body)
			path := filepath.Join(t.TempDir(), "contents.pdf")
			if err := os.WriteFile(path, pdf, 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := exec.Command("pdftotext", "-raw", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
			pages := strings.Split(strings.TrimSuffix(string(raw), "\f"), "\f")
			last := source.Rows[len(source.Rows)-1].Cells[1][0]
			joined := false
			for _, page := range pages {
				if strings.Contains(compact(page), compact(text(last))) && strings.Contains(compact(page), compact(chapter)) {
					joined = true
				}
			}
			if joined != tc.wantJoined {
				t.Fatalf("contents tail joined=%v, want %v: %q", joined, tc.wantJoined, pages)
			}
			if strings.Count(compact(string(raw)), compact(chapter)) != 1 {
				t.Fatal("following chapter missing or duplicated")
			}
			if !tc.wantJoined {
				lastPage, chapterPage := -1, -1
				for i, page := range pages {
					if strings.Contains(compact(page), compact(text(last))) {
						lastPage = i
					}
					if strings.Contains(compact(page), compact(chapter)) {
						chapterPage = i
					}
				}
				if lastPage < 0 || chapterPage <= lastPage {
					t.Fatal("following chapter did not follow the contents tail")
				}
			}
			for _, row := range source.Rows {
				for _, cell := range row.Cells {
					for _, p := range cell {
						if !strings.Contains(compact(string(raw)), compact(text(p))) {
							t.Fatalf("source contents text missing: %q", text(p))
						}
					}
				}
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("contents source changed during pagination")
			}
		})
	}
}
