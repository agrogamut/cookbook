package bookdocx

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestSuppressedModulesRemoveOutputRows(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, book := range []int{1, 2} {
			t.Run(fmt.Sprintf("%d/%s", book, language), func(t *testing.T) {
				req := request(t, book, language)
				m, err := Bindings(book, language, "v1")
				if err != nil {
					t.Fatal(err)
				}
				for _, binding := range m.Bindings {
					req.Modules[binding.Code] = Module{Suppressed: true, Gap: "Specialist review required"}
				}
				keep := m.Bindings[0].Code
				req.Modules[keep] = Module{Blocks: []Block{{Paragraph: &Paragraph{Runs: []Run{{Text: "RETAINED-IDENTITY"}}}}}}
				doc, err := ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				modules := 0
				for _, n := range doc.Nodes {
					if n.Module != nil {
						modules++
						if n.Module.Code != keep {
							t.Fatal("suppressed module in reader")
						}
					}
				}
				if modules != 1 {
					t.Fatalf("modules=%d", modules)
				}
				xml := string(parts(t, doc.DOCX)["word/document.xml"])
				if !strings.Contains(xml, "RETAINED-IDENTITY") {
					t.Fatal("unrelated output lost")
				}
				root, err := parseXML([]byte(xml))
				if err != nil {
					t.Fatal(err)
				}
				for _, table := range root.direct("document")[0].direct("body")[0].direct("tbl") {
					for _, row := range table.direct("tr") {
						cells := row.direct("tc")
						if len(cells) == 3 {
							code := cells[0].words()
							if mod, ok := req.Modules[code]; ok && mod.Suppressed {
								t.Fatalf("suppressed row %s remains", code)
							}
						}
					}
				}
			})
		}
	}
}

func TestSuppressedModuleRejectsHiddenContent(t *testing.T) {
	req := request(t, 1, "en")
	req.Modules["B1-03"] = Module{Suppressed: true, Gap: "Held", Blocks: []Block{{Paragraph: &Paragraph{Runs: []Run{{Text: "hidden recipe"}}}}}}
	if _, err := Fill(context.Background(), req); err == nil {
		t.Fatal("hidden content accepted")
	}
}

func TestHeldRecipeContextPreservesContentsNavigation(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			req := request(t, 2, language)
			ordinary, err := ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			firstTable := func(doc ReaderDocument) ReaderTable {
				for _, n := range doc.Nodes {
					if n.Table != nil {
						return *n.Table
					}
				}
				t.Fatal("missing contents table")
				return ReaderTable{}
			}
			text := func(ps []ReaderParagraph) string {
				var out strings.Builder
				for _, p := range ps {
					for _, r := range p.Runs {
						out.WriteString(r.Text)
					}
				}
				return out.String()
			}
			baseline := firstTable(ordinary)
			for i := 5; i <= 54; i++ {
				if i >= 6 && i <= 8 {
					continue
				}
				req.Modules[fmt.Sprintf("B2-%02d", i)] = Module{Suppressed: true, Gap: "Specialist review required"}
			}
			held, err := ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			contents := firstTable(held)
			for _, rowIndex := range []int{1, 9} {
				old := baseline.Rows[rowIndex]
				if text(old.Cells[2]) == "" {
					t.Fatal("ordinary contents purpose absent")
				}
				found := false
				for _, row := range contents.Rows {
					if text(row.Cells[0]) != text(old.Cells[0]) {
						continue
					}
					found = true
					if text(row.Cells[1]) != text(old.Cells[1]) || text(row.Cells[2]) != "" {
						t.Fatal("held contents navigation changed or recipe purpose retained")
					}
				}
				if !found {
					t.Fatal("identity or record navigation removed")
				}
			}
			xml := string(parts(t, held.DOCX)["word/document.xml"])
			if language == "en" && (strings.Contains(xml, "Explain why these recipes") || strings.Contains(xml, "Connect recipes to daily use")) {
				t.Fatal("held DOCX recipe purpose retained")
			}
		})
	}
}
