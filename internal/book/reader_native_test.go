package book

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/text/unicode/norm"
)

func assertMixedScriptPDFFonts(t *testing.T, pdf []byte, latinFamily string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mixed-script.pdf")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("BOOK_READER_EVIDENCE_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "-")+".pdf"), pdf, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "qpdf", "--check", path).CombinedOutput(); err != nil {
		t.Fatalf("PDF structure: %v: %s", err, output)
	}
	fontList, err := exec.CommandContext(ctx, "pdffonts", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range strings.Split(string(fontList), "\n")[2:] {
		fields := strings.Fields(row)
		if strings.Contains(row, "FreeSans") {
			t.Errorf("unapproved fallback font: %s", row)
		}
		if len(fields) >= 6 && fields[len(fields)-5] != "yes" {
			t.Errorf("font is not embedded: %s", row)
		}
	}
	output, err := exec.CommandContext(ctx, "pdftohtml", "-xml", "-i", "-stdout", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Pages []struct {
			Fonts []struct {
				ID     string `xml:"id,attr"`
				Family string `xml:"family,attr"`
			} `xml:"fontspec"`
			Text []struct {
				Font string `xml:"font,attr"`
				Body string `xml:",innerxml"`
			} `xml:"text"`
		} `xml:"page"`
	}
	if err := xml.Unmarshal(output, &document); err != nil {
		t.Fatal(err)
	}
	families := map[string]string{}
	seen := map[string]bool{}
	for _, page := range document.Pages {
		for _, font := range page.Fonts {
			families[font.ID] = font.Family
		}
		for _, run := range page.Text {
			decoder := xml.NewDecoder(strings.NewReader("<text>" + run.Body + "</text>"))
			var text strings.Builder
			for {
				token, err := decoder.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if chars, ok := token.(xml.CharData); ok {
					text.Write(chars)
				}
			}
			s := text.String()
			family := families[run.Font]
			for _, script := range []struct {
				name  string
				runes *unicode.RangeTable
			}{{"Bengali", unicode.Bengali}, {"Devanagari", unicode.Devanagari}} {
				if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(script.runes, r) }) {
					seen[script.name] = true
					if !strings.Contains(family, "Noto") || !strings.Contains(family, script.name) {
						t.Errorf("%s text %q uses %s", script.name, s, family)
					}
				}
			}
			if strings.Contains(s, "LatinRetention") {
				seen["Latin"] = true
				if !strings.Contains(family, latinFamily) {
					t.Errorf("Latin text changed font: %s", family)
				}
			}
		}
	}
	compact := func(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), "") }
	all, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"নব্য 72", "व्यक्तिगत", "LatinRetention", "0.005 g"} {
		if !strings.Contains(compact(string(all)), compact(text)) {
			t.Errorf("missing exact text %q", text)
		}
	}
	if !seen["Bengali"] || !seen["Devanagari"] || !seen["Latin"] {
		t.Fatalf("missing script controls: %v", seen)
	}
}

func TestReaderMixedScriptNativeFonts(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for mixed-script native fonts")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				d := readerFixture(t, number, language)
				d.Nodes = []bookdocx.ReaderNode{{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "LatinRetention নব্য 72 व्यक्तिगत 0.005 g"}}}}}}
				child := ChildSummary{DisplayName: "নব্য 72 व्यक्तिगत"}
				opts := ReaderOptions{Book1: &Book1{Child: child}, Book2: &Book2{Child: child}, Book1SourceContract: Book1SourceLegacyUnbound, ExpectedBook: number, ExpectedLanguage: language}
				var html bytes.Buffer
				if err := RenderReaderHTML(&html, d, opts); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				meta := Metadata{Language: language}
				footer, err := readerFooter(meta)
				if err != nil {
					t.Fatal(err)
				}
				browser, err := sharedBrowser()
				if err != nil {
					t.Fatal(err)
				}
				pdf, err := printIn(ctx, browser, html.Bytes(), meta, footer)
				if err != nil {
					t.Fatal(err)
				}
				assertMixedScriptPDFFonts(t, pdf, "Poppins")
			})
		}
	}
}

type readerPDFWord struct {
	Text string  `xml:",chardata"`
	X    float64 `xml:"xMin,attr"`
	Y    float64 `xml:"yMin,attr"`
}

func readerFixedTableHeaderOrigin(words []readerPDFWord, firstHeader string) (readerPDFWord, error) {
	compact := func(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), "") }
	var origin readerPDFWord
	matches := 0
	for _, word := range words {
		// The unindented fixture table starts at the configured 20mm page margin.
		if compact(word.Text) == compact(firstHeader) && math.Abs(word.X-20*72/25.4) <= .75 {
			origin = word
			matches++
		}
	}
	if matches != 1 {
		return readerPDFWord{}, fmt.Errorf("source first-column header %q has %d matching origins", firstHeader, matches)
	}
	return origin, nil
}

func readerFixedTableHeaderMeasure(words []readerPDFWord, first readerPDFWord, secondHeader string) (float64, error) {
	compact := func(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), "") }
	target := compact(secondHeader)
	if target == "" {
		return 0, fmt.Errorf("empty source second header")
	}
	var row []readerPDFWord
	for _, word := range words {
		if math.Abs(word.Y-first.Y) < 1 && word.X > first.X+5 && compact(word.Text) != "" {
			row = append(row, word)
		}
	}
	// Poppler can emit a raised Bengali glyph before the word to its left.
	sort.SliceStable(row, func(i, j int) bool { return row[i].X < row[j].X })
	var origin float64
	matches := 0
	for i := range row {
		text := ""
		for _, word := range row[i:] {
			text = compact(text + word.Text)
			if text == target {
				origin = row[i].X
				matches++
				break
			}
			if !strings.HasPrefix(target, text) {
				break
			}
		}
	}
	if matches != 1 {
		return 0, fmt.Errorf("source second header %q has %d matching origins", secondHeader, matches)
	}
	delta := origin - first.X
	// Original first-cell measure is 26% of 170mm plus its 3mm right padding.
	if math.Abs(delta-(170*.26+3)*72/25.4) > .75 {
		return delta, fmt.Errorf("source table column measure changed: %.3fpt", delta)
	}
	return delta, nil
}

func TestReaderFixedTableHeaderMeasure(t *testing.T) {
	first := readerPDFWord{Text: "নং", X: 56.999998, Y: 406.581276}
	words := []readerPDFWord{
		first,
		{Text: "সাধারণ", X: 190.792965, Y: 406.581276},
		{Text: "প্র", X: 233.497862, Y: 406.581276},
		{Text: "শ্", X: 243.738721, Y: 406.581276},
		{Text: "ন", X: 245.545377, Y: 405.918399},
	}
	shifted := append([]readerPDFWord(nil), words...)
	for i := 1; i < len(shifted); i++ {
		shifted[i].X += 3
	}
	duplicate := append([]readerPDFWord(nil), words...)
	for _, word := range words[1:] {
		word.X += 100
		duplicate = append(duplicate, word)
	}
	for _, tt := range []struct {
		name   string
		words  []readerPDFWord
		header string
		err    string
	}{
		{"poppler22_reordered_glyph", []readerPDFWord{words[0], words[4], words[1], words[2], words[3]}, "সাধারণ প্রশ্ন", ""},
		{"poppler26_word_order", []readerPDFWord{words[0], words[1], words[2], words[4], words[3]}, "সাধারণ প্রশ্ন", ""},
		{"fragmented_source_header", []readerPDFWord{
			first,
			{Text: "রণ", X: 218.792965, Y: first.Y},
			words[4],
			{Text: "সা", X: 190.792965, Y: first.Y},
			words[3],
			{Text: "ধা", X: 207.792965, Y: first.Y},
			words[2],
		}, "সাধারণ প্রশ্ন", ""},
		{"unrelated_nearer_word", append([]readerPDFWord{first, {Text: "unrelated", X: 100, Y: first.Y}}, words[1:]...), "সাধারণ প্রশ্ন", ""},
		{"shifted_column_rejected", shifted, "সাধারণ প্রশ্ন", "source table column measure changed"},
		{"missing_source_fragment_rejected", words[:4], "সাধারণ প্রশ্ন", "has 0 matching origins"},
		{"wrong_source_header_rejected", words, "Different source header", "has 0 matching origins"},
		{"duplicate_source_header_rejected", duplicate, "সাধারণ প্রশ্ন", "has 2 matching origins"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			delta, err := readerFixedTableHeaderMeasure(tt.words, first, tt.header)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("got delta %.6f, error %v; want %q", delta, err, tt.err)
				}
				return
			}
			if err != nil || math.Abs(delta-133.792967) > .000001 {
				t.Fatalf("got delta %.6f, error %v; want saved source-header delta 133.792967", delta, err)
			}
		})
	}
}

func TestReaderFixedTableHeaderRole(t *testing.T) {
	first := readerPDFWord{Text: "পর্ব", X: 56.999998, Y: 356.331278}
	second := readerPDFWord{Text: "বিষয়", X: 190.792965, Y: first.Y}
	body := readerPDFWord{Text: "পর্ব", X: 513.196211, Y: 513.831271}
	for _, tt := range []struct {
		name  string
		words []readerPDFWord
		err   string
	}{
		{"saved_body_label_collision", []readerPDFWord{first, second, body}, ""},
		{"reordered_body_before_header", []readerPDFWord{body, second, first}, ""},
		{"fragmented_second_header", []readerPDFWord{
			body, first,
			{Text: "য়", X: 208, Y: first.Y},
			{Text: "বি", X: second.X, Y: first.Y},
			{Text: "ষ", X: 202, Y: first.Y},
		}, ""},
		{"missing_first_column_header_rejected", []readerPDFWord{second, body}, "first-column header \"পর্ব\" has 0 matching origins"},
		{"missing_second_header_rejected", []readerPDFWord{first, body}, "second header \"বিষয়\" has 0 matching origins"},
		{"ambiguous_first_column_header_rejected", []readerPDFWord{first, first, second, body}, "first-column header \"পর্ব\" has 2 matching origins"},
		{"shifted_second_column_rejected", []readerPDFWord{first, {Text: second.Text, X: second.X + 3, Y: second.Y}, body}, "source table column measure changed"},
		{"shifted_first_column_rejected", []readerPDFWord{{Text: first.Text, X: first.X + 3, Y: first.Y}, second, body}, "first-column header \"পর্ব\" has 0 matching origins"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			origin, err := readerFixedTableHeaderOrigin(tt.words, "পর্ব")
			var delta float64
			if err == nil {
				delta, err = readerFixedTableHeaderMeasure(tt.words, origin, "বিষয়")
			}
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("got delta %.6f, error %v; want %q", delta, err, tt.err)
				}
				return
			}
			if err != nil || math.Abs(delta-133.792967) > .000001 {
				t.Fatalf("got delta %.6f, error %v; want saved source-header delta 133.792967", delta, err)
			}
		})
	}
}

func TestReaderFixedTableNativeContinuation(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for actual fixed-table continuation")
	}
	defer ShutdownBrowser()
	compact := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, norm.NFC.String(s))
	}
	paragraph := func(p bookdocx.ReaderParagraph) string {
		var s strings.Builder
		for _, run := range p.Runs {
			s.WriteString(run.Text)
		}
		return compact(s.String())
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			d := readerFixture(t, number, language)
			for index, node := range d.Nodes {
				if node.Table == nil || node.Table.ContextParagraphs == 0 {
					continue
				}
				kind := "contents"
				if node.Table.ContextParagraphs == 2 {
					kind = "faq"
				}
				t.Run(fmt.Sprintf("%s/book%d/%s", language, number, kind), func(t *testing.T) {
					sourceContext := d.Nodes[index-node.Table.ContextParagraphs : index]
					fragment := bookdocx.ReaderDocument{Nodes: d.Nodes[index-node.Table.ContextParagraphs : index+1]}
					body := `<div style="height:80mm">PRECEDING-CONTROL</div>` + string(readerBody(fragment, readerTestLocale(t, language)))
					pdf, _ := readerNativePDF(t, language, body)
					path := filepath.Join(t.TempDir(), "fixed.pdf")
					if err := os.WriteFile(path, pdf, 0600); err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					text, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
					if err != nil {
						t.Fatal(err)
					}
					bbox, err := exec.CommandContext(ctx, "pdftotext", "-bbox", path, "-").Output()
					if err != nil {
						t.Fatal(err)
					}
					var positioned struct {
						Pages []struct {
							Words []readerPDFWord `xml:"word"`
						} `xml:"body>doc>page"`
					}
					if err := xml.Unmarshal(bbox, &positioned); err != nil {
						t.Fatal(err)
					}
					firstLabel := paragraph(node.Table.Rows[0].Cells[0][0])
					var secondLabel strings.Builder
					for _, p := range node.Table.Rows[0].Cells[1] {
						secondLabel.WriteString(paragraph(p))
					}
					measured := 0
					for _, page := range positioned.Pages {
						origin, err := readerFixedTableHeaderOrigin(page.Words, firstLabel)
						if err != nil {
							t.Fatal(err)
						}
						if _, err := readerFixedTableHeaderMeasure(page.Words, origin, secondLabel.String()); err != nil {
							t.Fatal(err)
						}
						measured++
					}
					if measured == 0 {
						t.Fatal("no source header column geometry measured")
					}
					var identities []string
					for _, n := range sourceContext {
						identities = append(identities, paragraph(*n.Paragraph))
					}
					for _, cell := range node.Table.Rows[0].Cells {
						for _, p := range cell {
							identities = append(identities, paragraph(p))
						}
					}
					var rows []string
					for _, row := range node.Table.Rows[1:] {
						var s strings.Builder
						for _, p := range row.Cells[len(row.Cells)-1] {
							s.WriteString(paragraph(p))
						}
						rows = append(rows, s.String())
					}
					counts := make([]int, len(rows))
					dataPages := 0
					for pageIndex, page := range strings.Split(strings.TrimSuffix(string(text), "\f"), "\f") {
						page = compact(page)
						data := false
						for i, row := range rows {
							n := strings.Count(page, row)
							counts[i] += n
							data = data || n > 0
						}
						if !data {
							if strings.Contains(page, identities[0]) {
								t.Fatalf("context-only table page %d", pageIndex+1)
							}
							continue
						}
						dataPages++
						for _, identity := range identities {
							if !strings.Contains(page, identity) {
								t.Fatalf("page %d lacks source table context %q", pageIndex+1, identity)
							}
						}
					}
					if dataPages < 2 {
						t.Fatal("control did not exercise a table continuation")
					}
					for i, n := range counts {
						if n != 1 {
							t.Fatalf("source row %d occurs %d times, want once", i+1, n)
						}
					}
				})
			}
		}
	}
}

func readerNativePDF(t *testing.T, language, body string) ([]byte, []string) {
	t.Helper()
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for actual Chromium pagination")
	}
	if !BrowserAvailable() {
		t.Fatal("Chromium unavailable")
	}
	css, err := templateFS.ReadFile("templates/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	overlay, err := templateFS.ReadFile("templates/reader.css")
	if err != nil {
		t.Fatal(err)
	}
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	presentation, err := templateFS.ReadFile("templates/reader-samples.css")
	if err != nil {
		t.Fatal(err)
	}
	overlay = append(overlay, presentation...)
	doc := fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><style>%s%s%s .reader-flow{break-before:auto}</style></head><body class="book2"><main class="reader-flow">%s</main></body></html>`, language, fontFacesCSS, css, overlay, body)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pdf, err := printIn(ctx, browser, []byte(doc), Metadata{}, "<span></span>")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "reader.pdf")
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("BOOK_READER_EVIDENCE_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		name := strings.ReplaceAll(t.Name(), "/", "-") + ".pdf"
		if err := os.WriteFile(filepath.Join(dir, name), pdf, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if output, err := exec.CommandContext(ctx, "qpdf", "--check", path).CombinedOutput(); err != nil {
		t.Fatalf("PDF structure: %v: %s", err, output)
	}
	out, err := exec.CommandContext(ctx, "pdftotext", "-layout", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(strings.TrimSuffix(string(out), "\f"), "\f")
	for i, page := range pages {
		if strings.TrimSpace(page) == "" {
			t.Fatalf("empty body on page %d", i+1)
		}
	}
	return pdf, pages
}

func TestReaderRecipeHalfPageBoundary(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for actual Chromium pagination")
	}
	if !BrowserAvailable() {
		t.Fatal("Chromium unavailable")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, tc := range []struct {
			name string
			used float64
			page int
		}{{"below", 128, 2}, {"equal", 127.5, 1}, {"above", 127, 1}} {
			t.Run(language+"/"+tc.name, func(t *testing.T) {
				body := fmt.Sprintf(`<div style="height:%.4fmm">PRECEDING</div><div class="reader-recipe-start"></div><article class="recipe reader-recipe" style="margin:0"><table class="reader-context reader-recipe-context"><thead><tr><th><h3>THRESHOLD-RECIPE</h3></th></tr></thead><tbody><tr><td><p>Exact ingredient 0.005 g</p></td></tr></tbody></table></article>`, tc.used)
				_, pages := readerNativePDF(t, language, body)
				found := 0
				for i, p := range pages {
					if strings.Contains(p, "THRESHOLD-RECIPE") {
						found = i + 1
					}
				}
				if found != tc.page {
					t.Fatalf("recipe begins page %d, want %d; text=%q", found, tc.page, pages)
				}
			})
		}
	}
}

func TestReaderCopyFooterNativeFonts(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for actual footer fonts")
	}
	if !BrowserAvailable() {
		t.Fatal("Chromium unavailable")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			meta := Metadata{Language: language, BookVersion: "V-0007", ReleaseID: "R-0008", GenerationDate: time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)}
			footer, err := readerFooter(meta)
			if err != nil {
				t.Fatal(err)
			}
			browser, err := sharedBrowser()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			pdf, err := printIn(ctx, browser, []byte(`<html><body style="font:12pt 'Noto Sans'"><p>FOOTER-CONTROL</p><p style="break-before:page">SECOND-PAGE-CONTROL</p></body></html>`), meta, footer)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "footer.pdf")
			if err := os.WriteFile(path, pdf, 0600); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("BOOK_READER_EVIDENCE_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "footer-"+language+".pdf"), pdf, 0600); err != nil {
					t.Fatal(err)
				}
			}
			fonts, err := exec.CommandContext(ctx, "pdffonts", path).Output()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(fonts), "FreeSans") {
				t.Fatalf("unapproved footer font: %s", fonts)
			}
			if language != "en" {
				family := "NotoSansBengali"
				if language == "hi" {
					family = "NotoSansDevanagari"
				}
				if !strings.Contains(string(fonts), family) {
					t.Fatalf("missing %s: %s", family, fonts)
				}
			}
			text, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{meta.BookVersion, meta.ReleaseID, readerTestLocale(t, language)["footer_release"]} {
				if strings.Contains(string(text), value) {
					t.Fatalf("private footer identifier exposed %q: %s", value, text)
				}
			}
			bbox, err := exec.CommandContext(ctx, "pdftotext", "-bbox", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			var positioned struct {
				Pages []struct {
					Height float64         `xml:"height,attr"`
					Words  []readerPDFWord `xml:"word"`
				} `xml:"body>doc>page"`
			}
			if err := xml.Unmarshal(bbox, &positioned); err != nil {
				t.Fatal(err)
			}
			if len(positioned.Pages) != 2 {
				t.Fatalf("footer page-number control has %d pages, want 2", len(positioned.Pages))
			}
			compact := func(s string) string { return norm.NFC.String(strings.Join(strings.Fields(s), "")) }
			for i, page := range positioned.Pages {
				var words []string
				for _, word := range page.Words {
					if word.Y > page.Height-40 {
						words = append(words, word.Text)
					}
				}
				want := fmt.Sprintf("MadamGY · %s 2026-10-24 %d", readerTestLocale(t, language)["footer_generated"], i+1)
				if got := compact(strings.Join(words, " ")); got != compact(want) {
					t.Fatalf("page %d footer %q, want %q", i+1, got, want)
				}
			}
		})
	}
}

func TestReaderLongLocalizedContinuation(t *testing.T) {
	defer ShutdownBrowser()
	for _, tc := range []struct{ language, text string }{
		{"en", "Exact source paragraph"},
		{"bn", "ব্যক্তিগত সংস্করণে প্রয়োগ"},
		{"hi", "व्यक्तिगत संस्करण में उपयोग"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			var tall strings.Builder
			for i := 0; i < 90; i++ {
				fmt.Fprintf(&tall, "%s TALL-%03d 0.005 g\n", tc.text, i)
			}
			blocks := []bookdocx.Block{{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "RECIPE-CONTEXT"}}}}, {Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: tall.String()}}}}}
			for i := 0; i < 25; i++ {
				blocks = append(blocks, bookdocx.Block{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: fmt.Sprintf("%s ROW-%03d 12.50 g", tc.text, i)}}}})
			}
			d := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-10", Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: "R-EXACT", Blocks: blocks}}}}}, {Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "ORDINARY-FOLLOWING"}}}}}}}
			_, pages := readerNativePDF(t, tc.language, string(readerBody(d, readerTestLocale(t, tc.language))))
			all := strings.Join(pages, "\n")
			for prefix, count := range map[string]int{"TALL": 90, "ROW": 25} {
				for i := 0; i < count; i++ {
					marker := fmt.Sprintf("%s-%03d", prefix, i)
					if strings.Count(all, marker) != 1 {
						t.Fatalf("lost or repeated %s", marker)
					}
				}
			}
			for i, p := range pages {
				if !strings.Contains(p, "TALL-") && !strings.Contains(p, "ROW-") && !strings.Contains(p, "ORDINARY-FOLLOWING") {
					t.Fatalf("heading-only page %d: %q", i+1, p)
				}
				if strings.Contains(p, "TALL-") || strings.Contains(p, "ROW-") {
					if !strings.Contains(p, "RECIPE-CONTEXT") {
						t.Fatalf("continuation identity absent page %d", i+1)
					}
				}
			}
			last := pages[len(pages)-1]
			if !strings.Contains(last, "ROW-024") || !strings.Contains(last, "ORDINARY-FOLLOWING") {
				t.Fatalf("ordinary section did not continue after final row: %q", last)
			}
		})
	}
}

func TestReaderShortWritingFormStaysTogether(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			d := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Paragraph: &bookdocx.ReaderParagraph{Style: "Heading2", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "WRITING-FORM"}}}}}}}
			for i := 1; i <= 5; i++ {
				d.Nodes = append(d.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: fmt.Sprintf("%d.  %s", i, strings.Repeat("_", 74))}}}}})
			}
			_, pages := readerNativePDF(t, language, `<div style="height:205mm">PRECEDING-CONTENT</div>`+string(readerBody(d, readerTestLocale(t, language))))
			if len(pages) != 2 || strings.Contains(pages[0], "WRITING-FORM") {
				t.Fatalf("form did not move intact: %q", pages)
			}
			for _, marker := range []string{"WRITING-FORM", "1.", "2.", "3.", "4.", "5."} {
				if !strings.Contains(pages[1], marker) {
					t.Fatalf("form lost %q", marker)
				}
			}
		})
	}
}

func TestReaderShortRecordStaysTogether(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			body := `<div style="height:240mm">PRECEDING-CONTENT</div>` + readerTable(bookdocx.Table{Rows: [][]string{{"SOURCE-RECORD", "EXACT-CONDITION", "EXACT-ACTION", "EXACT-GROUP"}}})
			_, pages := readerNativePDF(t, language, body)
			if len(pages) != 2 || strings.Contains(pages[0], "SOURCE-RECORD") {
				t.Fatalf("record did not move intact: %q", pages)
			}
			for _, marker := range []string{"SOURCE-RECORD", "EXACT-CONDITION", "EXACT-ACTION", "EXACT-GROUP"} {
				if !strings.Contains(pages[1], marker) {
					t.Fatalf("record lost %q", marker)
				}
			}
		})
	}
}

func TestCompactLongRecordsNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, tc := range []struct{ language, text string }{{"en", "Synthetic exact description"}, {"bn", "ব্যক্তিগত সংস্করণে সংশ্লিষ্ট তথ্য"}, {"hi", "व्यक्तिगत संस्करण में संबंधित जानकारी"}} {
		t.Run(tc.language, func(t *testing.T) {
			var tall strings.Builder
			for i := 0; i < 80; i++ {
				fmt.Fprintf(&tall, "%s LONG-%03d 0.005 g\n", tc.text, i)
			}
			blocks := []bookdocx.Block{nativeTable([]string{"LONG-RECORD", tall.String(), "EXACT-ACTION 12.50 mL", "EXACT-SCOPE 0007"})}
			for i := 0; i < 35; i++ {
				blocks = append(blocks, nativeTable([]string{fmt.Sprintf("SHORT-%03d", i), tc.text, "WARNING 0.005 g", "APPLIES 0007"}))
			}
			d := readerFixture(t, 1, tc.language)
			d.Nodes = []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-07", Content: bookdocx.Module{Blocks: blocks}}}}
			_, pages := readerNativePDF(t, tc.language, string(readerBody(d, readerTestLocale(t, tc.language))))
			all := strings.Join(pages, "\n")
			for prefix, count := range map[string]int{"LONG": 80, "SHORT": 35} {
				for i := 0; i < count; i++ {
					marker := fmt.Sprintf("%s-%03d", prefix, i)
					if strings.Count(all, marker) != 1 {
						t.Fatalf("lost/repeated %s", marker)
					}
				}
			}
			for i, page := range pages {
				if strings.Contains(page, "LONG-0") && !strings.Contains(page, "LONG-RECORD") {
					t.Fatalf("long record lost identity on page %d", i+1)
				}
				if strings.Contains(page, "LONG-0") {
					normalize := func(text string) string { return norm.NFC.String(strings.Join(strings.Fields(text), "")) }
					label := readerRecordLabels(tc.language, "safety")[1]
					if !strings.Contains(normalize(page), normalize(label)) {
						t.Fatalf("long field lost its label on page %d", i+1)
					}
				}
				if !strings.Contains(page, "LONG-0") && !strings.Contains(page, "SHORT-") && !strings.Contains(page, "EXACT-") {
					t.Fatalf("heading-only page %d", i+1)
				}
			}
			for _, marker := range []string{"EXACT-ACTION 12.50 mL", "EXACT-SCOPE 0007"} {
				if !strings.Contains(all, marker) {
					t.Fatalf("lost %q", marker)
				}
			}
		})
	}
}

func TestCompactShortCitationFieldsNative(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for short citation pagination")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			r, opts := compactFixture(t, 1, language)
			opts.Book1SourceContract = Book1SourceLegacyUnbound
			opts.ExpectedBook, opts.ExpectedLanguage = 1, language
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			result, err := RenderReader(ctx, r, opts)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "citations.pdf")
			if err := os.WriteFile(path, result.PDF, 0600); err != nil {
				t.Fatal(err)
			}
			text, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			pages := strings.Split(string(text), "\f")
			for _, block := range r.Modules["B1-63"].Blocks {
				if block.Table == nil {
					continue
				}
				url := block.Table.Rows[0][3]
				found := 0
				for _, page := range pages {
					found += strings.Count(strings.Join(strings.Fields(page), ""), url)
				}
				if found != 1 {
					t.Fatalf("short reference URL split, missing or repeated: %s (%d intact)", url, found)
				}
			}
		})
	}
}
