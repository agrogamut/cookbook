package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func compactSourceSection(t *testing.T, code string) Section {
	t.Helper()
	f, err := excelize.OpenFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows("Book 1 Content Master")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 4 || len(rows[3]) < 3 || rows[3][0] != "Block_ID" || rows[3][2] != "Section" {
		t.Fatal("provider section columns changed")
	}
	for _, row := range rows[4:] {
		if len(row) >= 3 && row[0] == code && row[2] != "" {
			return Section{BlockID: code, Title: row[2]}
		}
	}
	t.Fatalf("provider section title missing: %s", code)
	return Section{}
}

func compactFixture(t *testing.T, number int, language string) (bookdocx.Request, ReaderOptions) {
	t.Helper()
	d := readerFixture(t, number, language)
	r := bookdocx.Request{Book: number, Language: language, Version: "v1", Modules: map[string]bookdocx.Module{}}
	for _, node := range d.Nodes {
		if node.Module != nil {
			r.Modules[node.Module.Code] = node.Module.Content
		}
	}
	phrase := map[string]string{"en": "Synthetic reference with a long description", "bn": "পরীক্ষামূলক ব্যক্তিগত সংস্করণে দীর্ঘ বিবরণ এবং সংশ্লিষ্ট তথ্য", "hi": "परीक्षण हेतु व्यक्तिगत संस्करण में विस्तृत विवरण और संबंधित जानकारी"}[language]
	safety := compactSourceSection(t, "B1-018")
	safety.Safety = &SafetyCard{Confirmed: []string{"SYNTHETIC-CONFIRMED"}, Suspected: []string{"SYNTHETIC-SUSPECTED"}}
	for i := 0; i < 8; i++ {
		safety.Safety.Choking = append(safety.Safety.Choking, ChokingRule{Food: fmt.Sprintf("FORM-%02d %s", i, phrase), Risk: fmt.Sprintf("RISK-%02d %s", i, phrase), Rule: fmt.Sprintf("WARNING-%02d preserve 0.005 g / 12.50 mL", i), AgeFor: fmt.Sprintf("APPLIES-%02d synthetic scope", i)})
	}
	refs := compactSourceSection(t, "B1-022")
	for i := 0; i < 14; i++ {
		refs.Refs = append(refs.Refs, EvidenceSource{SourceID: fmt.Sprintf("SOURCE-%03d", i), Authority: phrase, Reference: "CITATION " + phrase, URL: fmt.Sprintf("https://example.invalid/reference/%03d/%s", i, strings.Repeat("abcdefgh", 8)), Limitation: "LIMITATION " + phrase, Status: "SYNTHETIC-UNREVIEWED"})
	}
	development := compactSourceSection(t, "B1-020")
	if number == 1 {
		for _, code := range []string{"B1-07", "B1-54", "B1-58"} {
			r.Modules[code] = bookdocx.Module{Blocks: nativeSection(safety)}
		}
		r.Modules["B1-63"] = bookdocx.Module{Blocks: nativeSection(refs)}
		for i := 0; i < 18; i++ {
			development.Rows = append(development.Rows, Row{Label: fmt.Sprintf("ITEM-%03d", i), Reference: phrase, Note: fmt.Sprintf("NOTE-%03d 0007 %s", i, phrase)})
		}
		r.Modules["B1-31"] = bookdocx.Module{Blocks: nativeSection(development)}
	} else {
		r.Modules["B2-06"] = bookdocx.Module{Blocks: nativeSection(safety)}
		rows := [][]string{{"Original recipe ID", "Recipe", "Source field", "Source value"}}
		var sources []bookdocx.Block
		var entries []bookdocx.Entry
		for i := 0; i < 24; i++ {
			id := fmt.Sprintf("SYNTHETIC-R-%03d", i)
			rows = append(rows, []string{id, phrase, "ingredient_master SYNTHETIC-001", fmt.Sprintf("VALUE-%03d %s", i, phrase)})
			sources = append(sources, nativeText(id), nativeText("Source: SYNTHETIC "+phrase), nativeText("Source review status: SYNTHETIC-UNREVIEWED"), nativeText("Revision: synthetic-v1"), nativeTable([]string{"Data_Quality", "SYNTHETIC-UNVERIFIED"}))
			entries = append(entries, bookdocx.Entry{ID: id, Blocks: []bookdocx.Block{nativeText(phrase), nativeText("Synthetic serving 12.50 g"), nativeText("METHOD-FIXTURE preserve 0.005 g; no clinical advice"), nativeText("WARNING-FIXTURE preserve all text")}})
		}
		r.Modules["B2-18"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Synthetic source index; not nutrient measurements"), nativeTable(rows...)}}
		r.Modules["B2-56"] = bookdocx.Module{Blocks: sources}
		r.Modules["B2-09"] = bookdocx.Module{Entries: entries}
	}
	meta := Metadata{Title: "SYNTHETIC LAYOUT CHECK", BookVersion: "synthetic-v1", ReleaseID: "SYNTHETIC-20261114", GenerationDate: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), Language: language}
	child := ChildSummary{DisplayName: "SYNTHETIC LAYOUT CHILD", DateOfBirth: "2024-11-14", AgeMonths: 24, AgeLabel: "24 months", Language: language, AllergyStatus: "Synthetic fixture only"}
	return r, ReaderOptions{Book1: &Book1{Metadata: meta, Child: child, Sections: []Section{safety, refs, development}}, Book2: &Book2{Metadata: meta, Child: child}}
}

func compactHTMLNodes(t *testing.T, body string, match func(*html.Node) bool) []*html.Node {
	t.Helper()
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var nodes []*html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if match(n) {
			nodes = append(nodes, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return nodes
}

func compactClass(n *html.Node, class string) bool {
	for _, attr := range n.Attr {
		if attr.Key == "class" {
			for _, value := range strings.Fields(attr.Val) {
				if value == class {
					return true
				}
			}
		}
	}
	return false
}

func compactNodeText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var text strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		text.WriteString(compactNodeText(c))
	}
	return text.String()
}

func compactRows(table *html.Node) [][]string {
	var rows [][]string
	for group := table.FirstChild; group != nil; group = group.NextSibling {
		if group.Data != "tbody" {
			continue
		}
		for row := group.FirstChild; row != nil; row = row.NextSibling {
			if row.Data != "tr" {
				continue
			}
			var cells []string
			for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Data == "td" || cell.Data == "th" {
					cells = append(cells, compactNodeText(cell))
				}
			}
			rows = append(rows, cells)
		}
	}
	return rows
}

func TestCompactSemanticRecords(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				r, _ := compactFixture(t, number, language)
				before, _ := json.Marshal(r)
				d, err := bookdocx.ReadContent(context.Background(), r)
				if err != nil {
					t.Fatal(err)
				}
				body := string(readerBody(d, readerTestLocale(t, language)))
				after, _ := json.Marshal(r)
				if string(before) != string(after) {
					t.Fatal("source request mutated")
				}
				tables := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "reader-safety") })
				code, count := "B2-06", 1
				if number == 1 {
					code, count = "B1-07", 3
				}
				if len(tables) != count {
					t.Fatalf("safety tables=%d want=%d", len(tables), count)
				}
				var want [][]string
				for _, b := range r.Modules[code].Blocks {
					if b.Table != nil && len(b.Table.Rows[0]) == 4 {
						want = append(want, b.Table.Rows...)
					}
				}
				for _, table := range tables {
					if got := compactRows(table); !reflect.DeepEqual(got, want) {
						t.Fatalf("safety field association changed: %v", got)
					}
					if table.FirstChild.Data != "thead" {
						t.Fatal("missing repeating header group")
					}
					for cell := table.FirstChild.FirstChild.FirstChild; cell != nil; cell = cell.NextSibling {
						if cell.Data != "th" || len(cell.Attr) == 0 || cell.Attr[0].Val != "col" {
							t.Fatal("header lacks column scope")
						}
					}
				}
				if number == 1 {
					references := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "reader-reference") })
					var want [][]string
					for _, block := range r.Modules["B1-31"].Blocks {
						if block.Table != nil {
							want = append(want, block.Table.Rows...)
						}
					}
					if len(references) != 1 || !reflect.DeepEqual(compactRows(references[0]), want) {
						t.Fatal("reference field association changed")
					}
					citations := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "reader-details") })
					if len(citations) != 14 {
						t.Fatalf("citations=%d", len(citations))
					}
					for i, citation := range citations {
						values := r.Modules["B1-63"].Blocks[i+1].Table.Rows[0]
						for _, value := range values {
							if !strings.Contains(compactNodeText(citation), value) {
								t.Fatalf("citation lost %q", value)
							}
						}
						for j, row := range compactRows(citation) {
							if row[1] != values[j+1] {
								t.Fatal("citation field order changed")
							}
						}
					}
				}
				if number == 2 {
					indexes := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "reader-index") })
					if len(indexes) != 1 || !reflect.DeepEqual(compactRows(indexes[0]), r.Modules["B2-18"].Blocks[1].Table.Rows[1:]) {
						t.Fatal("index lost or reordered fields")
					}
					provenance := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" && compactClass(n, "reader-provenance") })
					if len(provenance) != 0 {
						t.Fatalf("reader exposed %d provenance records", len(provenance))
					}
					blocks := r.Modules["B2-56"].Blocks
					if len(blocks) != 24*5 {
						t.Fatalf("raw provenance block count: %d", len(blocks))
					}
					for i := 0; i < 24; i++ {
						raw, err := json.Marshal(blocks[i*5 : (i+1)*5])
						if err != nil {
							t.Fatal(err)
						}
						for _, marker := range []string{fmt.Sprintf("SYNTHETIC-R-%03d", i), "Source review status: SYNTHETIC-UNREVIEWED", "Revision: synthetic-v1", "Data_Quality", "SYNTHETIC-UNVERIFIED"} {
							if !strings.Contains(string(raw), marker) {
								t.Fatalf("raw provenance lost %q", marker)
							}
						}
					}
				}
			})
		}
	}
}

func TestCompactPreservesUnrelatedLayoutsAndEscaping(t *testing.T) {
	row := []string{"<script>unsafe & source</script>", "risk < source", "ACTION 0.005 g", "APPLIES 0007"}
	block := nativeTable(row)
	for _, code := range []string{"B1-07", "B2-40"} {
		var out strings.Builder
		readerBlocks(&out, []bookdocx.Block{block}, code, readerTestLocale(t, "en"))
		body := out.String()
		if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;unsafe &amp; source&lt;/script&gt;") {
			t.Fatal("source escaping changed")
		}
		if strings.Contains(body, "reader-safety") != (code == "B1-07") {
			t.Fatal("layout selected by column count alone")
		}
	}
	var illness strings.Builder
	readerBlocks(&illness, []bookdocx.Block{nativeText("SYNTHETIC SITUATION"), nativeTable([]string{"ACTION", "MONITOR", "WARNING 0.005 g", "SCOPE LIMIT"})}, "B1-50", readerTestLocale(t, "en"))
	for _, marker := range []string{`class="callout warning"`, `class="domain-limit"`, "WARNING 0.005 g", "SCOPE LIMIT"} {
		if !strings.Contains(illness.String(), marker) {
			t.Fatalf("illness lost %q", marker)
		}
	}
	var unknown strings.Builder
	readerBlocks(&unknown, []bookdocx.Block{nativeText("UNKNOWN-ID"), nativeText("Source: value")}, "B2-56", readerTestLocale(t, "en"))
	if strings.Contains(unknown.String(), "reader-provenance") || !strings.Contains(unknown.String(), "UNKNOWN-ID") {
		t.Fatal("unidentified provenance changed")
	}
}

func TestCompactBooksNativeEvidence(t *testing.T) {
	if os.Getenv("BOOK_COMPACT_EVIDENCE") == "" {
		t.Skip("set BOOK_COMPACT_EVIDENCE for the fixed synthetic two-book comparison")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				r, opts := compactFixture(t, number, language)
				dir := filepath.Join(os.Getenv("BOOK_COMPACT_EVIDENCE"), language, fmt.Sprintf("book%d", number))
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				input, err := json.MarshalIndent(struct {
					Request bookdocx.Request
					Options ReaderOptions
				}{r, opts}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "input.json"), input, 0600); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				result, err := RenderReader(ctx, r, opts)
				if err == nil || !strings.Contains(err.Error(), "expected book and language") || !reflect.DeepEqual(result, ReaderResult{}) {
					t.Fatalf("public reader accepted an unbound component fixture: %v", err)
				}
				doc, err := bookdocx.ReadContent(ctx, r)
				if err != nil {
					t.Fatal(err)
				}
				var html bytes.Buffer
				if err := renderReaderDocument(&html, doc, opts); err != nil {
					t.Fatal(err)
				}
				meta := opts.Book1.Metadata
				footer, err := readerFooter(meta)
				if err != nil {
					t.Fatal(err)
				}
				browser, err := sharedBrowser()
				if err != nil {
					t.Fatal(err)
				}
				pdfBytes, err := printIn(ctx, browser, html.Bytes(), meta, footer)
				if err != nil {
					t.Fatal(err)
				}
				result.HTML, result.PDF = html.Bytes(), pdfBytes
				receipt := []byte(`{"parent_copy":false,"fixture_scope":"fixed synthetic component layout","public_reader_rejected":true}`)
				if err := os.WriteFile(filepath.Join(dir, "receipt.json"), receipt, 0600); err != nil {
					t.Fatal(err)
				}
				for name, data := range map[string][]byte{"book.pdf": result.PDF, "book.html": result.HTML} {
					if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
				pdf := filepath.Join(dir, "book.pdf")
				if output, err := exec.CommandContext(ctx, "qpdf", "--check", pdf).CombinedOutput(); err != nil {
					t.Fatalf("qpdf: %v: %s", err, output)
				}
				info, err := exec.CommandContext(ctx, "pdfinfo", pdf).Output()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "pdfinfo.txt"), info, 0600); err != nil {
					t.Fatal(err)
				}
				if output, err := exec.CommandContext(ctx, "pdftotext", "-raw", pdf, filepath.Join(dir, "text.txt")).CombinedOutput(); err != nil {
					t.Fatalf("text extraction: %v: %s", err, output)
				}
				t.Logf("fixed-input render complete: %s", dir)
			})
		}
	}
}
