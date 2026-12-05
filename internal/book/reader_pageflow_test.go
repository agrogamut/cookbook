package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestReaderPageFlowShortModuleJoinsFollowingChapter(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, tc := range []struct {
			code  string
			pages int
		}{
			{"B1-04", 1}, {"B1-08", 1}, {"B1-13", 1}, {"B1-18", 1}, {"B1-49", 1}, {"B1-25", 1}, {"B1-30", 1},
			{"B1-36", 1}, {"B1-41", 1}, {"B1-46", 1}, {"B1-54", 1}, {"B1-58", 1},
			{"B2-42", 1}, {"B2-49", 1}, {"B1-07", 2}, {"B2-08", 1},
		} {
			code := tc.code
			t.Run(language+"/"+code, func(t *testing.T) {
				blocks := []bookdocx.Block{nativeText("EXACT-GAP no recorded assessment 0.005 g")}
				if code != "B1-08" {
					blocks = []bookdocx.Block{{Table: &bookdocx.Table{Header: true, Writable: true, Rows: [][]string{
						{"DATE", "REFERENCE", "RECORDED"}, {"", "", ""}, {"", "", ""}, {"", "", ""},
					}}}}
				}
				d := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: language}, Nodes: []bookdocx.ReaderNode{
					{Module: &bookdocx.ReaderModule{Code: code, Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "SHORT-MODULE"}}}}}, Content: bookdocx.Module{Blocks: blocks}}},
					{Paragraph: &bookdocx.ReaderParagraph{Style: "Heading1", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "FOLLOWING-FIXED"}}}}},
					{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "EXACT-FOLLOWING-CONTENT 12.50 mL"}}}}},
				}}
				body := string(readerBody(d, readerTestLocale(t, language)))
				_, pages := readerNativePDF(t, language, body)
				if len(pages) != tc.pages || !strings.Contains(pages[0], "SHORT-MODULE") || !strings.Contains(pages[len(pages)-1], "FOLLOWING-FIXED") || !strings.Contains(pages[len(pages)-1], "EXACT-FOLLOWING-CONTENT 12.50 mL") {
					t.Fatalf("module %s: want %d pages with source order intact, got %q", code, tc.pages, pages)
				}
				if code == "B1-08" && !strings.Contains(pages[0], "EXACT-GAP no recorded assessment 0.005 g") {
					t.Fatal("source gap changed")
				}
				if code != "B1-08" && strings.Count(body, `class="write-line"`) != 9 {
					t.Fatal("source writing fields changed")
				}
			})
		}
	}
}

func TestReaderPortionSourceHeadingStaysWithBody(t *testing.T) {
	defer ShutdownBrowser()
	for _, height := range []int{190, 210, 225} {
		t.Run(fmt.Sprintf("%dmm", height), func(t *testing.T) {
			blocks := []bookdocx.Block{fixedGuidanceSourceBlock(316), fixedGuidanceSourceBlock(317)}
			before, _ := json.Marshal(blocks)
			var body strings.Builder
			body.WriteString(fmt.Sprintf(`<div style="height:%dmm"></div><table class="reader-context"><tbody>`, height))
			readerBlocks(&body, blocks, "B1-17", readerTestLocale(t, "en"))
			body.WriteString("</tbody></table>")
			_, pages := readerNativePDF(t, "en", body.String())
			heading, paragraph := fixedGuidanceSource[316].Text, fixedGuidanceSource[317].Text
			compact := func(value string) string { return strings.Join(strings.Fields(value), "") }
			all := compact(strings.Join(pages, ""))
			if strings.Count(all, compact(heading)) != 1 || strings.Count(all, compact(paragraph)) != 1 {
				t.Fatal("source heading or body changed")
			}
			joined := false
			for _, page := range pages {
				if strings.Contains(compact(page), compact(heading)) && strings.Contains(compact(page), compact(paragraph)) {
					joined = true
				}
			}
			if !joined {
				t.Fatalf("source heading separated from body: %q", pages)
			}
			after, _ := json.Marshal(blocks)
			if !bytes.Equal(before, after) {
				t.Fatal("source blocks changed")
			}
		})
	}
}

func TestReaderPageFlowPreservesDedicatedSourcePage(t *testing.T) {
	defer ShutdownBrowser()
	for _, code := range []string{"B1-04", "B1-08", "B1-13", "B1-18", "B1-49", "B1-25", "B1-30", "B1-36", "B1-41", "B1-46", "B1-54", "B1-58", "B2-08", "B2-42", "B2-49"} {
		t.Run(code, func(t *testing.T) {
			body := `<section class="reader-module" data-module="` + code + `"><p>SOURCE-GAP</p></section><div class="reader-source-page"><h2>DEDICATED-SOURCE</h2><p>EXACT-SOURCE</p></div>`
			_, pages := readerNativePDF(t, "en", body)
			if len(pages) != 2 || !strings.Contains(pages[0], "SOURCE-GAP") || !strings.Contains(pages[1], "DEDICATED-SOURCE") || !strings.Contains(pages[1], "EXACT-SOURCE") {
				t.Fatalf("dedicated source page changed: %q", pages)
			}
		})
	}
}

func TestReaderPageFlowChapterTailContinuation(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, code := range []string{"B1-58", "B2-49"} {
			t.Run(language+"/"+code, func(t *testing.T) {
				number := 1
				if strings.HasPrefix(code, "B2-") {
					number = 2
				}
				doc := readerFixture(t, number, language)
				var rows [][]string
				for i := range 37 {
					rows = append(rows, []string{fmt.Sprintf("ROW-%03d", i+1), ""})
				}
				start, end := -1, -1
				for i, node := range doc.Nodes {
					if node.Module != nil && node.Module.Code == code {
						start = i
						node.Module.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeWritingTable([]string{"Date", "Recorded note"}, rows, 0)}}
					}
					if start >= 0 && i > start && node.Paragraph != nil && node.Paragraph.Style == "Heading1" {
						end = i + 1
						break
					}
				}
				if start < 0 || end <= start {
					t.Fatal("source chapter boundary missing")
				}
				doc.Nodes = doc.Nodes[start:end]
				doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "FOLLOWING-CONTENT 12.50 mL"}}}}})
				before, _ := json.Marshal(doc)
				body := string(readerBody(doc, readerTestLocale(t, language)))
				if strings.Count(body, `class="write-line"`) != 37 {
					t.Fatal("continuation writing fields changed")
				}
				_, pages := readerNativePDF(t, language, body)
				if len(pages) < 2 || !strings.Contains(pages[len(pages)-1], "ROW-037") || !strings.Contains(pages[len(pages)-1], "FOLLOWING-CONTENT 12.50 mL") {
					t.Fatalf("chapter did not share the long table's final page: %q", pages)
				}
				for i := range 37 {
					if strings.Count(strings.Join(pages, "\n"), fmt.Sprintf("ROW-%03d", i+1)) != 1 {
						t.Fatalf("row %d lost or duplicated", i+1)
					}
				}
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("continuation changed source nodes")
				}
			})
		}
	}
}

// This opt-in component print keeps every source node, including unresolved labels.
// It cannot establish parent release readiness or bypass the production projection gate.
func TestReaderPageFlowSourceFixture(t *testing.T) {
	path := os.Getenv("BOOK_PAGE_FLOW_FIXTURE")
	if path == "" || os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_PAGE_FLOW_FIXTURE and BOOK_READER_NATIVE=1 for a private component print")
	}
	defer ShutdownBrowser()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Stored profile.Stored
		Set    Set
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Set.Book1.Sections) == 0 || fixture.Set.AsOf.IsZero() {
		t.Fatal("complete assembled source fixture required")
	}
	native := NativeBindings(fixture.Stored, fixture.Set)
	if err := NativePhotos(&native, fixture.Set); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	doc, err := bookdocx.ReadContent(ctx, native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	opts := ReaderOptions{Book1: &fixture.Set.Book1, Book2: &fixture.Set.Book2}
	var parent bytes.Buffer
	projectionErr := RenderReaderHTML(&parent, doc, opts)
	var out bytes.Buffer
	if err := renderReaderDocument(&out, doc, opts); err != nil {
		t.Fatal(err)
	}
	meta := fixture.Set.Book1.Metadata
	footer, err := readerFooter(meta)
	if err != nil {
		t.Fatal(err)
	}
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := printIn(ctx, browser, out.Bytes(), meta, footer)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_PAGE_FLOW_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	nodes, err := json.Marshal(doc.Nodes)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := json.MarshalIndent(map[string]any{
		"parent_copy":             false,
		"scope":                   "complete source fixture, unprojected component pagination only",
		"fixture_sha256":          fmt.Sprintf("%x", sha256.Sum256(data)),
		"nodes_sha256":            fmt.Sprintf("%x", sha256.Sum256(nodes)),
		"pdf_sha256":              fmt.Sprintf("%x", sha256.Sum256(pdf)),
		"parent_projection_error": fmt.Sprint(projectionErr),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"component.pdf": pdf, "component.html": out.Bytes(), "nodes.json": nodes, "receipt.json": receipt} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pdfPath := filepath.Join(dir, "component.pdf")
	parityPDFText(t, pdfPath, pdf)
	readerPageFlowBounds(t, pdfPath, meta)
	t.Logf("non-release component: fixture %x; projection error: %v; evidence: %s", sha256.Sum256(data), projectionErr, dir)
}

func readerPageFlowBounds(t *testing.T, path string, meta Metadata) {
	t.Helper()
	copy, err := readerLocale(meta.Language)
	if err != nil {
		t.Fatal(err)
	}
	data, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Pages []struct {
			Width  float64 `xml:"width,attr"`
			Height float64 `xml:"height,attr"`
			Words  []struct {
				Text   string  `xml:",chardata"`
				Left   float64 `xml:"xMin,attr"`
				Right  float64 `xml:"xMax,attr"`
				Top    float64 `xml:"yMin,attr"`
				Bottom float64 `xml:"yMax,attr"`
			} `xml:"word"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil || len(doc.Pages) < 3 {
		t.Fatalf("read full book geometry: %v", err)
	}
	for i, page := range doc.Pages {
		if math.Abs(page.Width-595.28) > 1 || math.Abs(page.Height-841.89) > 1 {
			t.Errorf("page %d is not A4 portrait", i+1)
		}
		if i == 0 || i == len(doc.Pages)-1 {
			continue
		}
		var footer []string
		for _, word := range page.Words {
			if word.Top >= 800 {
				footer = append(footer, word.Text)
				continue
			}
			if word.Left < 20*72/25.4-1.5 || word.Right > page.Width-20*72/25.4+1.5 || word.Top < 22*72/25.4-1.5 || word.Bottom > page.Height-20*72/25.4+1.5 {
				t.Errorf("page %d word outside content margins: %q x=%.3f..%.3f y=%.3f..%.3f", i+1, word.Text, word.Left, word.Right, word.Top, word.Bottom)
			}
		}
		wantFooter := fmt.Sprintf("MadamGY · %s %s %d", copy["footer_generated"], meta.GenerationDate.Format("2006-01-02"), i+1)
		if strings.Join(footer, " ") != wantFooter {
			t.Errorf("page %d has missing footer or extra content in footer area: %q", i+1, footer)
		}
	}
}
