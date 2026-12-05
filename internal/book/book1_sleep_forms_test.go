package book

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	stdhtml "html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func sleepFixture(age int, held bool) (profile.Stored, Set) {
	asOf := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	s := profile.Stored{DisplayName: "Synthetic sleep form", DateOfBirth: asOf.AddDate(0, -age, 0), LanguageID: "en", LinkedSwallowingConcern: held}
	set := Set{AsOf: asOf, Book1: Book1{Metadata: Metadata{Language: "en"}, Child: ChildSummary{AgeMonths: age}, Sections: []Section{
		{BlockID: "B1-025", TemplateID: "B1-DAILY-01", Title: "Sleep & Routine", Subtitle: "Sleep habits and sleep-quality monitoring", Purpose: "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding", Covers: []string{"Bedtime/wake routine", "naps when age-relevant", "sleep environment", "screen-before-bed habit", "night waking", "snoring/mouth breathing and daytime sleepiness"}, Part: "K", Domains: []DailyDomain{{Domain: "Sleep routine", Reference: "Existing provider sleep reference.", RedFlag: "Existing provider sleep warning.", AgeContext: "Provider age context retained."}}},
	}}, Book2: Book2{Metadata: Metadata{Language: "en"}}}
	set = heldSet(s, set)
	if held {
		hold := set.Book1.RecipeHold
		set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	} else {
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	}
	return s, set
}

func sleepReaderOptions(set Set, n NativeSet) ReaderOptions {
	pair := n.PairedReferenceExpectation()
	return ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
}

func sleepOlderSubset(document bookdocx.ReaderDocument) bookdocx.ReaderDocument {
	var nodes []bookdocx.ReaderNode
	for _, node := range document.Nodes {
		if node.Module != nil && (node.Module.Code == "B1-47" || node.Module.Code == "B1-48") {
			nodes = append(nodes, node)
		}
	}
	document.Nodes = nodes
	return document
}

func TestBook1SleepFixturePair(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := sleepFixture(36, held)
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
			t.Fatalf("held=%t: invalid fixture telemetry: %v", held, err)
		}
		n := NativeBindings(s, set)
		options := sleepReaderOptions(set, n)
		want := "none_selected"
		if held {
			want = "held"
		}
		if options.PairedReferences.State != want || options.PairedReferences.Reason == "" {
			t.Fatalf("held=%t: invalid paired outcome: %+v", held, options.PairedReferences)
		}
		if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
			t.Fatalf("held=%t: invalid paired binding: %v", held, err)
		}
	}
}

func sleepTable(blocks []bookdocx.Block, d int) *bookdocx.Table {
	for _, b := range blocks {
		if b.Source == fmt.Sprintf("%s%s/word/document.xml/D%d", sleepSourcePrefix, sleepWordSHA, d) {
			return b.Table
		}
	}
	return nil
}

func TestBook1SleepOriginalWord(t *testing.T) {
	path := os.Getenv("BOOK_SLEEP_WORD_ZIP")
	if path == "" {
		t.Skip("set BOOK_SLEEP_WORD_ZIP to verify the original supplied archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != sleepArchiveSHA {
		t.Fatal("supplied archive identity changed")
	}
	read := func(data []byte, name string) []byte {
		t.Helper()
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		out, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	member := read(archive, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != sleepWordSHA {
		t.Fatal("supplied Word identity changed")
	}
	var document struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				Inner   string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(read(member, "word/document.xml"), &document); err != nil {
		t.Fatal(err)
	}
	textOf := func(raw string) string {
		t.Helper()
		d := xml.NewDecoder(strings.NewReader("<root>" + raw + "</root>"))
		var result strings.Builder
		for {
			token, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if el, ok := token.(xml.StartElement); ok && el.Name.Local == "t" {
				var text string
				if err := d.DecodeElement(&text, &el); err != nil {
					t.Fatal(err)
				}
				result.WriteString(text)
			}
		}
		return result.String()
	}
	byD := map[int]sleepSourceElement{}
	for _, block := range sleepSource.Blocks {
		byD[block.D] = block
	}
	tableNumber, checked := 0, 0
	for i, el := range document.Body.Elements {
		d := i + 1
		if el.XMLName.Local == "tbl" {
			tableNumber++
		}
		if !(d >= 1118 && d <= 1148 || d >= 1190 && d <= 1218) {
			continue
		}
		expected, exists := byD[d]
		if !exists || expected.Kind != el.XMLName.Local {
			t.Fatalf("source omitted or changed D%d", d)
		}
		checked++
		if expected.Kind == "p" {
			if expected.Text != textOf(el.Inner) || parentBook2Runs(expected.Runs) != expected.Text {
				t.Fatalf("D%d text or run content differs from original", d)
			}
			var paragraph struct {
				Properties struct {
					Style struct {
						Val string `xml:"val,attr"`
					} `xml:"pStyle"`
					Numbering *struct{} `xml:"numPr"`
				} `xml:"pPr"`
			}
			if err := xml.Unmarshal([]byte("<p>"+el.Inner+"</p>"), &paragraph); err != nil {
				t.Fatal(err)
			}
			if expected.Style != paragraph.Properties.Style.Val || expected.List != (paragraph.Properties.Numbering != nil) {
				t.Fatalf("D%d heading or list structure changed", d)
			}
			continue
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					Inner string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+el.Inner+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, row := range table.Rows {
			var cells []string
			for _, cell := range row.Cells {
				cells = append(cells, textOf(cell.Inner))
			}
			rows = append(rows, cells)
		}
		if tableNumber != expected.Table || !reflect.DeepEqual(rows, expected.Rows) {
			t.Fatalf("T%d/D%d source cells changed", tableNumber, d)
		}
	}
	if checked != 60 || checked != len(sleepSource.Blocks) {
		t.Fatalf("checked %d original elements", checked)
	}
	t.Log("verified 60 original Word elements, including all nine tables, against the supplied archive")
}

func TestBook1SleepAssetDrift(t *testing.T) {
	for _, replace := range [][2]string{{"where possible", "always"}, {"12\\u201316 hours", "8 hours"}, {"Dinner time", "Suggested dinner time"}, {sleepWordSHA, strings.Repeat("0", 64)}} {
		mutated := bytes.Replace(sleepSourceJSON, []byte(replace[0]), []byte(replace[1]), 1)
		if bytes.Equal(mutated, sleepSourceJSON) {
			t.Fatalf("test did not alter %q", replace[0])
		}
		if _, err := parseSleepSource(mutated); err == nil {
			t.Fatalf("source drift accepted for %q", replace[0])
		}
	}
}

func TestBook1SleepBlankFields(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, tc := range []struct {
			module                   string
			d, rows, columns, blanks int
		}{
			{"B1-47", 1145, 9, 2, 8}, {"B1-47", 1147, 8, 5, 28},
			{"B1-48", 1208, 8, 2, 7}, {"B1-48", 1210, 8, 6, 35},
		} {
			table := sleepTable(sleepSourceBlocks(tc.module, held), tc.d)
			if held && tc.d == 1208 {
				tc.rows--
				tc.blanks--
			}
			if table == nil || !table.Writable || !table.Header || len(table.Rows) != tc.rows {
				t.Fatalf("D%d held=%t: wrong writing table: %+v", tc.d, held, table)
			}
			blanks := 0
			for ri, row := range table.Rows {
				if len(row) != tc.columns {
					t.Fatalf("D%d column count changed", tc.d)
				}
				for ci, value := range row {
					if ri > 0 && ci > 0 {
						if value != "" {
							t.Fatalf("D%d observation or plan prefilled: %q", tc.d, value)
						}
						blanks++
					}
				}
			}
			if blanks != tc.blanks {
				t.Fatalf("D%d has %d blanks, want %d", tc.d, blanks, tc.blanks)
			}
			if tc.d == 1147 || tc.d == 1210 {
				for i, day := range []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"} {
					if table.Rows[i+1][0] != day {
						t.Fatal("weekly labels changed")
					}
				}
			}
		}
	}
}

func TestBook1SleepNativeWordRepeatsReferenceScope(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := sleepFixture(36, held)
		n := NativeBindings(s, set)
		document, err := bookdocx.Fill(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		archive, err := zip.NewReader(bytes.NewReader(document.DOCX), int64(len(document.DOCX)))
		if err != nil {
			t.Fatal(err)
		}
		file, err := archive.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]bool{}
		headers := regexp.MustCompile(`(?s)<w:tr><w:trPr><w:cantSplit/><w:tblHeader/>.*?</w:tr>`).FindAllString(string(data), -1)
		for _, row := range headers {
			for _, scope := range []string{sleepAgeReferenceScope, bedtimeAgeReferenceScope, sleepHeldRoutineScope, sleepHeldPlanDisplayScope} {
				if strings.Contains(stdhtml.UnescapeString(row), scope) {
					found[scope] = true
				}
			}
		}
		for _, scope := range []string{sleepAgeReferenceScope, bedtimeAgeReferenceScope} {
			if !found[scope] {
				t.Errorf("held=%t: scope missing from repeating Word table header: %s", held, scope)
			}
		}
		if held && (!found[sleepHeldRoutineScope] || !found[sleepHeldPlanDisplayScope]) {
			t.Error("held Word table header lost its reference or omission scope")
		}
	}
}

func TestBook1SleepUnselectedAgeReferences(t *testing.T) {
	for _, age := range []int{0, 5, 6, 11, 12, 23, 24, 35, 36, 47, 48, 59, 60, 71, 72, 83, 84, 119, 120, 143, 144, 155, 156, 167, 168, 215, 216} {
		s, set := sleepFixture(age, false)
		before := nativeObjectHash(set)
		n := NativeBindings(s, set)
		for _, code := range []string{"B1-47", "B1-48"} {
			source, _ := sleepParts(n.Books[0].Modules[code])
			if !reflect.DeepEqual(source, sleepSourceBlocks(code, false)) {
				t.Fatalf("age %d selected or changed the source reference in %s", age, code)
			}
		}
		if before != nativeObjectHash(set) {
			t.Fatal("binding changed the recorded model")
		}
	}
	text := string(sleepFormsHTML("B1-47", false)) + string(sleepFormsHTML("B1-48", false))
	for _, required := range []string{sleepAgeReferenceScope, bedtimeAgeReferenceScope, "9\u201312 hours for ages 10\u201312; 8\u201310 hours for age 13", "For infants below 1 year:", "where possible", "not fixed sleep schedules"} {
		if !strings.Contains(text, stdhtml.EscapeString(required)) {
			t.Fatalf("source qualifier missing: %s", required)
		}
	}
}

func TestBook1SleepNativeAndLegacy(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			s, set := sleepFixture(11, held)
			before, storedBefore := nativeObjectHash(set), nativeObjectHash(s)
			n := NativeBindings(s, set)
			nBefore := nativeObjectHash(n)
			n.nativeSleepForms()
			if nativeObjectHash(n) != nBefore {
				t.Fatal("source forms or omission notes duplicated")
			}
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, d, sleepReaderOptions(set, n)); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, &set.Book1); err != nil {
				t.Fatal(err)
			}
			var nativeText string
			for mode, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				sources := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-sleep-module") != "" })
				if len(sources) != 2 || compactAttr(sources[0], "data-sleep-module") != "B1-47" || compactAttr(sources[1], "data-sleep-module") != "B1-48" {
					t.Fatalf("%s lost source order", mode)
				}
				body := compactNodeText(sources[0]) + compactNodeText(sources[1])
				if nativeText != "" && nativeText != body {
					t.Fatal("native and legacy source content differ")
				}
				nativeText = body
				for _, el := range sleepSource.Blocks {
					if el.Kind == "p" && el.Style != "Heading1" {
						if !strings.Contains(strings.Join(strings.Fields(body), ""), strings.Join(strings.Fields(el.Text), "")) {
							t.Fatalf("%s lost exact source paragraph D%d", mode, el.D)
						}
						continue
					}
					if el.Kind != "tbl" {
						continue
					}
					tables := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-sleep-table") == fmt.Sprint(el.Table) })
					if len(tables) != 1 {
						t.Fatalf("%s T%d missing or duplicated", mode, el.Table)
					}
					var cells [][]string
					for group := tables[0].FirstChild; group != nil; group = group.NextSibling {
						for row := group.FirstChild; row != nil; row = row.NextSibling {
							if row.Data != "tr" || row.FirstChild == nil || compactAttr(row.FirstChild, "class") == "sleep-scope" {
								continue
							}
							var values []string
							for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
								values = append(values, compactNodeText(cell))
							}
							cells = append(cells, values)
						}
					}
					want := el.Rows
					if held && el.Table == 79 {
						want = append(append([][]string(nil), el.Rows[:1]...), el.Rows[2:]...)
					}
					if !reflect.DeepEqual(cells, want) {
						t.Fatalf("%s T%d cells differ from supplied source: got %q want %q", mode, el.Table, cells, want)
					}
				}
				for _, marker := range []string{"Existing provider sleep reference.", "Existing provider sleep warning.", "Provider age context retained."} {
					if !strings.Contains(readerVisibleText(t, output), marker) {
						t.Fatalf("%s lost %q", mode, marker)
					}
				}
				for _, absent := range []string{sleepRecordGap("B1-47"), sleepRecordGap("B1-48")} {
					if strings.Contains(readerVisibleText(t, output), absent) {
						t.Fatalf("%s retained a sleep-record placeholder", mode)
					}
				}
				for _, tc := range []struct{ number, blanks int }{{74, 8}, {75, 28}, {79, 7}, {80, 35}} {
					if held && tc.number == 79 {
						tc.blanks--
					}
					tables := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-sleep-table") == fmt.Sprint(tc.number) })
					if len(tables) != 1 {
						t.Fatalf("%s T%d count=%d", mode, tc.number, len(tables))
					}
					var encoded bytes.Buffer
					if err := html.Render(&encoded, tables[0]); err != nil {
						t.Fatal(err)
					}
					if strings.Count(encoded.String(), `class="write-line"`) != tc.blanks {
						t.Fatalf("%s T%d lost writing fields", mode, tc.number)
					}
					if tc.number == 79 && strings.Contains(compactNodeText(tables[0]), "Dinner time") == held {
						t.Fatalf("%s dinner-time hold exception incorrect", mode)
					}
				}
				if held && (!strings.Contains(readerVisibleText(t, output), models.SwallowingReviewMessage) || !strings.Contains(body, sleepHeldRoutineScope)) {
					t.Fatalf("%s lost recorded hold or general scope", mode)
				}
			}
			model, err := parentLegacySleepForms(set.Book1, "en", true)
			if err != nil {
				t.Fatal(err)
			}
			copy := model.(Book1)
			if len(copy.Sections) != 3 || copy.Sections[1].BlockID != "B1-47" || copy.Sections[2].BlockID != "B1-48" || !reflect.DeepEqual(copy.Sections[0], set.Book1.Sections[0]) {
				t.Fatal("legacy source order or provider changed")
			}
			if before != nativeObjectHash(set) || storedBefore != nativeObjectHash(s) {
				t.Fatal("source forms changed recorded model")
			}
		})
	}
}

func TestBook1SleepLegacyRejectsInjectedSections(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, injected := range []Section{{BlockID: "B1-47"}, {BlockID: "B1-48"}, {TemplateID: sleepLegacyTemplate}, {BlockID: "B1-47", TemplateID: sleepLegacyTemplate, Prose: []string{"invented"}}} {
			_, set := sleepFixture(36, false)
			set.Book1.Metadata.Language = language
			set.Book1.Sections = append(set.Book1.Sections, injected)
			before := nativeObjectHash(set.Book1)
			var out bytes.Buffer
			err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1)
			if err == nil || out.Len() != 0 || nativeObjectHash(set.Book1) != before {
				t.Fatalf("%s accepted injected sleep section, wrote bytes or changed input: %v", language, err)
			}
		}
	}
}

func TestBook1SleepCopiedLegacyHonorsExplicitContract(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		_, set := sleepFixture(36, false)
		model, err := parentLegacySleepForms(set.Book1, language, false)
		if err != nil || !reflect.DeepEqual(model, set.Book1) {
			t.Fatalf("explicit older content changed: %v", err)
		}
		set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "B1-47"})
		if _, err := parentLegacySleepForms(set.Book1, language, false); err == nil {
			t.Fatal("explicit older mode accepted an injected source section")
		}
	}
}

func TestBook1SleepReaderRejectsDrift(t *testing.T) {
	for _, change := range []string{"text", "source", "missing warning", "all source removed", "source and gap removed", "record gap removed", "record gap changed", "record gap duplicated", "record gap identity", "provider inserted", "provider changed", "invented gap", "forged legacy gap", "blank filled", "age row", "scope", "module", "duplicate", "language", "held dinner restored", "held notice removed and dinner restored", "forged hold notice"} {
		t.Run(change, func(t *testing.T) {
			s, set := sleepFixture(36, change == "held dinner restored" || change == "held notice removed and dinner restored")
			n := NativeBindings(s, set)
			request := n.Books[0]
			options := sleepReaderOptions(set, n)
			canonicalDrift := change == "record gap changed" || change == "record gap identity"
			var validDocument bookdocx.ReaderDocument
			if canonicalDrift {
				var err error
				validDocument, err = bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatalf("valid sleep notice fixture: %v", err)
				}
				if err := validateSleepSource(validDocument, options); err != nil {
					t.Fatalf("valid sleep source fixture: %v", err)
				}
			}
			module := request.Modules["B1-48"]
			source, provider := sleepParts(module)
			switch change {
			case "text":
				source[len(source)-1].Paragraph.Runs[0].Text += " changed"
			case "source":
				source[0].Source = "unknown"
			case "missing warning":
				source = source[:len(source)-2]
			case "all source removed":
				source = nil
			case "source and gap removed":
				source = nil
				var kept []bookdocx.Block
				for _, b := range provider {
					if b.Paragraph == nil || parentBook2Runs(b.Paragraph.Runs) != sleepRecordGap("B1-48") {
						kept = append(kept, b)
					}
				}
				provider = kept
			case "record gap removed":
				var kept []bookdocx.Block
				for _, b := range provider {
					if b.Source != sleepGapPrefix+"B1-48" {
						kept = append(kept, b)
					}
				}
				provider = kept
			case "record gap changed":
				for _, b := range provider {
					if b.Source == sleepGapPrefix+"B1-48" {
						b.Paragraph.Runs[0].Text += " changed"
					}
				}
			case "record gap duplicated":
				provider = append(provider, sleepGapBlock("B1-48"))
			case "record gap identity":
				for i, b := range provider {
					if b.Source == sleepGapPrefix+"B1-48" {
						provider[i].Source = "unknown"
					}
				}
			case "provider inserted":
				provider = append(provider, nativeText("Unverified sleep observation."))
			case "provider changed":
				provider[0].Paragraph.Runs[0].Text += " altered"
			case "invented gap":
				module.Gap = "No observations are available."
				source, provider = nil, nil
			case "forged legacy gap":
				module.Gap = sleepLegacyGap
				source, provider = nil, nil
			case "blank filled":
				sleepTable(source, 1210).Rows[1][1] = "Completed"
			case "age row":
				sleepTable(source, 1206).Rows[1][0] = "All ages"
			case "scope":
				for i, b := range source {
					if strings.HasSuffix(b.Source, "D1206/presentation-scope") {
						source = append(source[:i], source[i+1:]...)
						break
					}
				}
			case "module":
				other := request.Modules["B1-01"]
				other.Blocks = append(other.Blocks, source...)
				request.Modules["B1-01"] = other
				source = nil
			case "duplicate":
				source = append(source, source...)
			case "language":
				request.Language = "bn"
			case "held dinner restored":
				source = sleepSourceBlocks("B1-48", false)
			case "held notice removed and dinner restored":
				source = sleepSourceBlocks("B1-48", false)
				request.Modules["B1-03"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("No recipe references.")}}
			case "forged hold notice":
				source = sleepSourceBlocks("B1-48", true)
				request.Modules["B1-03"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}}
			}
			module.Blocks = append(provider, source...)
			request.Modules["B1-48"] = module
			document, err := bookdocx.ReadContent(context.Background(), request)
			var readerError string
			if canonicalDrift {
				const want = "B1-48 generated notice: generated notice differs from its canonical source"
				if err == nil || err.Error() != want || !reflect.DeepEqual(document, bookdocx.ReaderDocument{}) {
					t.Fatalf("altered canonical notice missed its earlier content guard: %v", err)
				}
				readerError = "reader content: " + want
				// Exercise post-load source drift separately, keeping the original notice authority.
				document = validDocument
				changed := 0
				for _, node := range document.Nodes {
					if node.Module != nil && node.Module.Code == "B1-48" {
						for i, block := range node.Module.Content.Blocks {
							if block.Source == sleepGapPrefix+"B1-48" {
								if change == "record gap changed" {
									block.Paragraph.Runs[0].Text += " changed"
								} else {
									node.Module.Content.Blocks[i].Source = "unknown"
								}
								changed++
							}
						}
						if !reflect.DeepEqual(node.Module.Content, module) {
							t.Fatal("independent post-load drift differs from the rejected request")
						}
					}
				}
				if changed != 1 {
					t.Fatalf("expected exactly one loaded sleep module, got %d", changed)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			want := validateSleepSource(document, options)
			if change == "language" {
				want = validateReaderIdentity(document.Book, document.Language, options)
			}
			if want == nil {
				t.Fatal("fixture did not violate its intended guard")
			}
			if change == "forged hold notice" {
				want = validateFixedMealtimeSource(document, options)
				if want == nil || !strings.Contains(want.Error(), "hold notice differs") {
					t.Fatalf("forged hold notice did not violate its earlier guard: %v", want)
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, document, options); err == nil || err.Error() != want.Error() || out.Len() != 0 {
				t.Fatalf("HTML accepted sleep drift or wrote partial output: %v", err)
			}
			if readerError == "" {
				readerError = want.Error()
			}
			result, err := RenderReader(context.Background(), request, options)
			if err == nil || err.Error() != readerError || !reflect.DeepEqual(result, ReaderResult{}) {
				t.Fatalf("reader did not reject the intended drift before output: %v", err)
			}
		})
	}
}

func TestBook1SleepExplicitLegacyGap(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := sleepFixture(36, held)
		n := NativeBindings(s, set)
		for _, code := range []string{"B1-47", "B1-48"} {
			n.Books[0].Modules[code] = bookdocx.Module{Gap: sleepLegacyGap}
		}
		document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		document = sleepOlderSubset(document)
		var out bytes.Buffer
		options := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound, ExpectedBook: 1, ExpectedLanguage: "en"}
		if err := RenderReaderHTML(&out, document, options); err != nil {
			t.Fatalf("explicit legacy source gap rejected: %v", err)
		}
		if strings.Count(readerVisibleText(t, out.String()), sleepLegacyGap) != 2 {
			t.Fatal("explicit source gaps are not visible")
		}
		for i, node := range document.Nodes {
			if node.Module != nil && node.Module.Code == "B1-48" {
				document.Nodes = append(document.Nodes[:i], document.Nodes[i+1:]...)
				break
			}
		}
		out.Reset()
		if err := RenderReaderHTML(&out, document, options); err != nil {
			t.Fatalf("explicit legacy document without one module rejected: %v", err)
		}
	}
}

func TestBook1SleepExplicitLegacyOlderDocument(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := sleepFixture(36, held)
		n := NativeBindings(s, set)
		for _, code := range []string{"B1-47", "B1-48"} {
			n.Books[0].Modules[code] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Earlier provider sleep reference.")}}
		}
		document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		document = sleepOlderSubset(document)
		options := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound, ExpectedBook: 1, ExpectedLanguage: "en"}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, document, options); err != nil {
			t.Fatalf("earlier unbound content rejected: %v", err)
		}
		if !strings.Contains(readerVisibleText(t, out.String()), "Earlier provider sleep reference.") {
			t.Fatal("earlier provider content was lost")
		}
		kept := document.Nodes[:0]
		for _, node := range document.Nodes {
			if node.Module == nil || (node.Module.Code != "B1-47" && node.Module.Code != "B1-48") {
				kept = append(kept, node)
			}
		}
		document.Nodes = kept
		out.Reset()
		if err := RenderReaderHTML(&out, document, options); err != nil {
			t.Fatalf("earlier document without sleep modules rejected: %v", err)
		}
		document.Version, document.TemplateSHA256 = "", ""
		if err := validateSleepSource(document, options); err != nil {
			t.Fatalf("sleep validator rejected earlier unbound metadata: %v", err)
		}
	}
}

func TestBook1SleepCurrentContractRejectsMissingBindings(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, codes := range [][]string{{"B1-47"}, {"B1-48"}, {"B1-47", "B1-48"}} {
			for _, forgedGap := range []bool{false, true} {
				t.Run(fmt.Sprintf("held=%t/modules=%v/forged=%t", held, codes, forgedGap), func(t *testing.T) {
					s, set := sleepFixture(36, held)
					n := NativeBindings(s, set)
					for _, code := range codes {
						if forgedGap {
							n.Books[0].Modules[code] = bookdocx.Module{Gap: sleepLegacyGap}
						} else {
							n.Books[0].Modules[code] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Existing provider sleep reference.")}}
						}
					}
					document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					options := sleepReaderOptions(set, n)
					want := validateSleepSource(document, options)
					if want == nil {
						t.Fatal("missing binding did not violate the sleep guard")
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, document, options); err == nil || err.Error() != want.Error() || out.Len() != 0 {
						t.Fatalf("HTML accepted missing source or wrote bytes: %v", err)
					}
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || err.Error() != want.Error() || !reflect.DeepEqual(result, ReaderResult{}) {
						t.Fatalf("reader accepted missing source or returned bytes: %v", err)
					}
				})
			}
		}
	}
}

func TestBook1SleepCurrentMasterIdentity(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, metadata := range []struct {
			name, version, hash string
		}{
			{"missing version", "", "original"},
			{"changed version", "v2", "original"},
			{"missing hash", "v1", ""},
			{"changed hash", "v1", strings.Repeat("0", 64)},
			{"removed metadata", "", ""},
		} {
			t.Run(fmt.Sprintf("held=%t/%s", held, metadata.name), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				n := NativeBindings(s, set)
				document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				document.Version = metadata.version
				if metadata.hash != "original" {
					document.TemplateSHA256 = metadata.hash
				}
				options := sleepReaderOptions(set, n)
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, document, options); err == nil || out.Len() != 0 {
					t.Fatalf("HTML accepted changed master metadata or wrote bytes: %v", err)
				}
				if _, err := PreparedSleepSource(document, options); err == nil {
					t.Fatal("audit accepted changed master metadata")
				}
				if metadata.version != "v1" {
					n.Books[0].Version = metadata.version
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
						t.Fatalf("reader accepted changed master version or returned bytes: %v", err)
					}
				}
			})
		}
	}
}

func TestBook1SleepLegacyBoundMasterIdentity(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, metadata := range []struct {
			name, version, hash string
		}{
			{"missing version", "", "original"},
			{"changed version", "v2", "original"},
			{"missing hash", "v1", ""},
			{"changed hash", "v1", strings.Repeat("0", 64)},
			{"removed metadata", "", ""},
		} {
			t.Run(fmt.Sprintf("held=%t/%s", held, metadata.name), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				n := NativeBindings(s, set)
				document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				document = sleepOlderSubset(document)
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
				if err := validateSleepSource(document, options); err != nil {
					t.Fatalf("bound legacy source rejected: %v", err)
				}
				prepared, err := PrepareParentReader(document, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := validatePreparedSleepSource(prepared, options); err != nil {
					t.Fatalf("prepared bound legacy source rejected: %v", err)
				}
				for _, d := range []*bookdocx.ReaderDocument{&document, &prepared} {
					d.Version = metadata.version
					if metadata.hash != "original" {
						d.TemplateSHA256 = metadata.hash
					}
				}
				want := validateSleepSource(document, options)
				if want == nil {
					t.Fatal("changed master did not violate the sleep guard")
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, document, options); err == nil || err.Error() != want.Error() || out.Len() != 0 {
					t.Fatalf("HTML accepted changed bound legacy master or wrote bytes: %v", err)
				}
				if err := renderPreparedParentHTML(&out, prepared, options, sleepSourceBindings(document)); err == nil || err.Error() != want.Error() || out.Len() != 0 {
					t.Fatalf("prepared reader accepted changed bound legacy master or wrote bytes: %v", err)
				}
				if _, err := PreparedSleepSource(prepared, options); err == nil {
					t.Fatal("prepared audit accepted changed bound legacy master")
				}
				if metadata.version != "v1" {
					n.Books[0].Version = metadata.version
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
						t.Fatalf("reader accepted changed bound legacy version or returned bytes: %v", err)
					}
				}
			})
		}
	}
}

func TestBook1SleepAuditUsesValidatedPreparedContent(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := sleepFixture(36, held)
		n := NativeBindings(s, set)
		document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		options := ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}
		if _, err := PreparedSleepSource(document, options); err == nil {
			t.Fatal("prepared audit accepted raw provider content")
		}
		prepared, err := PrepareParentReader(document, options)
		if err != nil {
			t.Fatal(err)
		}
		audit, err := PreparedSleepSource(prepared, options)
		if err != nil {
			t.Fatal(err)
		}
		if audit.Contract != "current" || !reflect.DeepEqual(audit.ExpectedModules, []string{"B1-47", "B1-48"}) || !reflect.DeepEqual(audit.BoundModules, audit.ExpectedModules) || audit.ArchiveSHA256 != sleepArchiveSHA || audit.MemberSHA256 != sleepWordSHA || audit.AssetSHA256 != sleepAssetSHA {
			t.Fatalf("audit lost source identity or binding: %+v", audit)
		}
		if (len(audit.Gaps) == 3) != held {
			t.Fatalf("held omission audit differs: %+v", audit.Gaps)
		}
		for i, node := range prepared.Nodes {
			if node.Module != nil && node.Module.Code == "B1-48" {
				prepared.Nodes = append(prepared.Nodes[:i], prepared.Nodes[i+1:]...)
				break
			}
		}
		if _, err := PreparedSleepSource(prepared, options); err == nil {
			t.Fatal("audit accepted missing required source")
		}
		options.Book1SourceContract = Book1SourceLegacyUnbound
		audit, err = PreparedSleepSource(prepared, options)
		if err != nil || audit.Contract != "legacy_unbound" || len(audit.ExpectedModules) != 0 || !reflect.DeepEqual(audit.BoundModules, []string{"B1-47"}) || len(audit.Gaps) != 2 {
			t.Fatalf("legacy audit did not report unbound source: %+v, %v", audit, err)
		}
	}
}

func TestBook1SleepPreparedProviderUsesPinnedTitles(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := sleepFixture(36, held)
			set.Book1.Sections[0].Domains[0].Reference = "See B2-03 and B1-47."
			n := NativeBindings(s, set)
			document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := sleepReaderOptions(set, n)
			prepared, err := PrepareParentReader(document, options)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedSleepSource(prepared, options); err != nil {
				t.Fatalf("pinned reference titles rejected: %v", err)
			}
			for i := range document.Nodes {
				m := document.Nodes[i].Module
				if m != nil && m.Code == "B1-47" {
					if len(m.Title) == 0 || len(m.Title[0].Runs) == 0 {
						t.Fatal("missing source module title")
					}
					m.Title[0].Runs = []bookdocx.Run{{Text: "Altered sleep heading"}}
				}
			}
			if err := validateSleepSource(document, options); err == nil || !strings.Contains(err.Error(), "sleep module title differs") {
				t.Fatalf("altered title was not rejected by sleep validation: %v", err)
			}
			if _, err := PrepareParentReader(document, options); err == nil || !strings.Contains(err.Error(), `unresolved code "B1-47"`) {
				t.Fatalf("altered title did not conflict with its source alias: %v", err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, document, options); err == nil || !strings.Contains(err.Error(), "sleep module title differs") || out.Len() != 0 {
				t.Fatalf("altered title reached reader output: %v", err)
			}
			changed := false
			for _, node := range prepared.Nodes {
				if m := node.Module; m != nil && m.Code == "B1-47" {
					m.Title[0].Runs = []bookdocx.Run{{Text: "Altered prepared heading"}}
					changed = true
				}
			}
			if !changed {
				t.Fatal("prepared sleep title missing")
			}
			if _, err := PreparedSleepSource(prepared, options); err == nil || !strings.Contains(err.Error(), "sleep module title differs") {
				t.Fatalf("prepared title was not rejected by the sleep audit: %v", err)
			}
			if err := renderPreparedParentHTML(&out, prepared, options, sleepSourceBindings(document)); err == nil || !strings.Contains(err.Error(), "sleep module title differs") || out.Len() != 0 {
				t.Fatalf("altered prepared title reached reader output: %v", err)
			}
		})
	}
}

func TestBook1SleepReaderRejectsChangedTitles(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-47", "B1-48"} {
			for _, change := range []string{"changed", "missing", "added", "style", "empty paragraph", "empty run"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, change), func(t *testing.T) {
					s, set := sleepFixture(36, held)
					n := NativeBindings(s, set)
					document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					options := sleepReaderOptions(set, n)
					prepared, err := PrepareParentReader(document, options)
					if err != nil {
						t.Fatal(err)
					}
					if err := validateSleepSource(document, options); err != nil {
						t.Fatalf("original title rejected: %v", err)
					}
					if err := validatePreparedSleepSource(prepared, options); err != nil {
						t.Fatalf("prepared original title rejected: %v", err)
					}
					alter := func(d *bookdocx.ReaderDocument) {
						t.Helper()
						for _, node := range d.Nodes {
							if m := node.Module; m != nil && m.Code == code {
								if len(m.Title) == 0 || len(m.Title[0].Runs) == 0 {
									t.Fatal("missing original module title")
								}
								switch change {
								case "changed":
									m.Title[0].Runs[0].Text = "Altered heading"
								case "missing":
									m.Title = nil
								case "added":
									m.Title[0].Runs = append(m.Title[0].Runs, bookdocx.Run{Text: " additional text"})
								case "style":
									m.Title[0].Style = "Untrusted style"
								case "empty paragraph":
									m.Title = append(m.Title, bookdocx.ReaderParagraph{})
								case "empty run":
									m.Title[0].Runs = append(m.Title[0].Runs, bookdocx.Run{})
								}
								return
							}
						}
						t.Fatalf("module %s missing", code)
					}
					alter(&document)
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, document, options); err == nil || !strings.Contains(err.Error(), "sleep module title differs") || out.Len() != 0 {
						t.Fatalf("reader accepted changed raw title or wrote bytes: %v", err)
					}
					alter(&prepared)
					if err := renderPreparedParentHTML(&out, prepared, options, sleepSourceBindings(document)); err == nil || !strings.Contains(err.Error(), "sleep module title differs") || out.Len() != 0 {
						t.Fatalf("reader accepted changed prepared title or wrote bytes: %v", err)
					}
				})
			}
		}
	}
}

func TestBook1SleepRejectsPreparationTitleDrift(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := sleepFixture(36, held)
			set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "requirement", Title: "altered"})
			n := NativeBindings(s, set)
			document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := sleepReaderOptions(set, n)
			if err := validateSleepSource(document, options); err != nil {
				t.Fatalf("original title rejected: %v", err)
			}
			prepared, err := PrepareParentReader(document, options)
			if !held {
				if err == nil || !strings.Contains(err.Error(), `B1-17/block/18: unresolved source identity "requirement"`) {
					t.Fatalf("ordinary source identity collision was not detected: %v", err)
				}
			} else {
				if err != nil {
					t.Fatalf("prepare held title-drift fixture: %v", err)
				}
				if err := validatePreparedSleepSource(prepared, options); err == nil || !strings.Contains(err.Error(), "sleep module title differs") {
					t.Fatalf("prepared title drift was not detected: %v", err)
				}
			}
			want := `B1-17/block/18: unresolved source identity "requirement"`
			if held {
				want = "sleep module title differs"
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, document, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("HTML accepted preparation title drift or wrote bytes: %v", err)
			}
			result, err := RenderReader(context.Background(), n.Books[0], options)
			if err == nil || !strings.Contains(err.Error(), want) || !reflect.DeepEqual(result, ReaderResult{}) {
				t.Fatalf("reader accepted preparation title drift or returned bytes: %v", err)
			}
		})
	}
}

func TestBook1SleepPreparedRejectsRawProvider(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-47", "B1-48"} {
			t.Run(fmt.Sprintf("held=%t/%s", held, code), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				set.Book1.Sections[0].Domains[0].Reference = "See B2-03 for the reference."
				n := NativeBindings(s, set)
				raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				options := sleepReaderOptions(set, n)
				if err := validateSleepSource(raw, options); err != nil {
					t.Fatalf("raw source rejected: %v", err)
				}
				prepared, err := PrepareParentReader(raw, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := validatePreparedSleepSource(prepared, options); err != nil {
					t.Fatalf("prepared source rejected: %v", err)
				}
				var rawProvider []bookdocx.Block
				for _, node := range raw.Nodes {
					if node.Module != nil && node.Module.Code == code {
						_, rawProvider = sleepParts(node.Module.Content)
					}
				}
				if len(rawProvider) == 0 {
					t.Fatal("raw provider content missing")
				}
				for _, node := range prepared.Nodes {
					if node.Module != nil && node.Module.Code == code {
						source, provider := sleepParts(node.Module.Content)
						if reflect.DeepEqual(rawProvider, provider) {
							t.Fatal("fixture did not change provider content during preparation")
						}
						node.Module.Content.Blocks = append(append([]bookdocx.Block(nil), rawProvider...), source...)
					}
				}
				if _, err := PreparedSleepSource(prepared, options); err == nil {
					t.Fatal("prepared audit accepted raw provider content")
				}
				var out bytes.Buffer
				if err := renderPreparedParentHTML(&out, prepared, options, sleepSourceBindings(raw)); err == nil || out.Len() != 0 {
					t.Fatalf("prepared reader accepted raw provider content or wrote bytes: %v", err)
				}
			})
		}
	}
}

func TestBook1SleepLegacyPreparedBindingContinuity(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, removed := range [][]string{{"B1-47"}, {"B1-48"}, {"B1-47", "B1-48"}} {
			t.Run(fmt.Sprintf("held=%t/removed=%v", held, removed), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				n := NativeBindings(s, set)
				raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				raw = sleepOlderSubset(raw)
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
				if err := validateSleepSource(raw, options); err != nil {
					t.Fatal(err)
				}
				bindings := sleepSourceBindings(raw)
				if bindings != [2]bool{true, true} {
					t.Fatalf("raw bindings missing: %v", bindings)
				}
				prepared, err := PrepareParentReader(raw, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := validatePreparedSleepBindings(prepared, options, bindings); err != nil {
					t.Fatalf("unchanged bound source rejected: %v", err)
				}
				for _, node := range prepared.Nodes {
					if node.Module == nil {
						continue
					}
					for _, code := range removed {
						if node.Module.Code == code {
							_, provider := sleepParts(node.Module.Content)
							var retained []bookdocx.Block
							for _, block := range provider {
								if block.Source != sleepGapPrefix+code {
									retained = append(retained, block)
								}
							}
							node.Module.Content.Blocks = retained
						}
					}
				}
				audit, err := PreparedSleepSource(prepared, options)
				if err != nil || audit.Continuity != "not_checked" {
					t.Fatalf("standalone audit misstates continuity: %+v, %v", audit, err)
				}
				var out bytes.Buffer
				if err := renderPreparedParentHTML(&out, prepared, options, bindings); err == nil || !strings.Contains(err.Error(), "sleep source bindings changed during preparation") || out.Len() != 0 {
					t.Fatalf("prepared reader accepted removed source or wrote bytes: %v", err)
				}
			})
		}
	}
}

func TestBook1SleepPreparedAuditAssembled(t *testing.T) {
	if os.Getenv("BOOK_SLEEP_ASSEMBLED") != "1" {
		t.Skip("set BOOK_SLEEP_ASSEMBLED=1 and TEST_DATABASE_URL for assembled source verification")
	}
	pool := testPool(t)
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s := storedProfileAged(36)
			s.LanguageID = "en"
			s.LinkedSwallowingConcern = held
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			set, err := AssembleSet(ctx, pool, s, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			n := NativeBindings(s, set)
			document, err := bookdocx.ReadContent(ctx, n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := sleepReaderOptions(set, n)
			prepared, err := PrepareParentReader(document, options)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := PreparedSleepSource(prepared, options)
			if err != nil || !reflect.DeepEqual(audit.ExpectedModules, audit.BoundModules) || len(audit.BoundModules) != 2 {
				t.Fatalf("assembled prepared sleep audit: %+v, %v", audit, err)
			}
		})
	}
}

func TestBook1SleepUnknownContractRejectsBeforeOutput(t *testing.T) {
	s, set := sleepFixture(36, false)
	n := NativeBindings(s, set)
	document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	options := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceContract(255), ExpectedBook: 1, ExpectedLanguage: "en"}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, document, options); err == nil || out.Len() != 0 {
		t.Fatalf("HTML accepted unknown contract or wrote bytes: %v", err)
	}
	result, err := RenderReader(context.Background(), n.Books[0], options)
	if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
		t.Fatalf("reader accepted unknown contract or returned bytes: %v", err)
	}
}

func TestBook1SleepSpoofedIdentityRejectsBeforeOutput(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, identity := range []struct {
			book     int
			language string
		}{{1, "bn"}, {2, "en"}} {
			t.Run(fmt.Sprintf("held=%t/book=%d/language=%s", held, identity.book, identity.language), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				n := NativeBindings(s, set)
				for _, code := range []string{"B1-47", "B1-48"} {
					n.Books[0].Modules[code] = bookdocx.Module{Gap: sleepLegacyGap}
				}
				document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				document.Book, document.Language = identity.book, identity.language
				options := sleepReaderOptions(set, n)
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, document, options); err == nil || out.Len() != 0 {
					t.Fatalf("HTML accepted changed identity or wrote bytes: %v", err)
				}
				n.Books[0].Book, n.Books[0].Language = identity.book, identity.language
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
					t.Fatalf("reader accepted changed identity or returned bytes: %v", err)
				}
			})
		}
	}
}

func TestBook1SleepRetainedHoldAndIsolation(t *testing.T) {
	s, set := sleepFixture(36, false)
	onset, expiry := set.AsOf.AddDate(-1, 0, 0), 1
	s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}
	before := nativeObjectHash(s)
	n := NativeBindings(s, set)
	if n.recipeHold == nil || sleepTable(n.Books[0].Modules["B1-48"].Blocks, 1208).Rows[1][0] != "Brushing time" || nativeObjectHash(s) != before {
		t.Fatal("expired recorded concern lost its hold or mutated profile")
	}
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSleepSource(d, ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}); err == nil {
		t.Fatal("document notice supplied a hold missing from trusted context")
	}
	set.Book1.RecipeHold = n.recipeHold
	if err := validateSleepSource(d, ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}); err != nil {
		t.Fatalf("recorded hold was rejected when bound in trusted context: %v", err)
	}
	for _, language := range []string{"bn", "hi"} {
		s, set := sleepFixture(36, false)
		s.LanguageID = language
		set.Book1.Metadata.Language = language
		set.Book2.Metadata.Language = language
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
			t.Fatalf("%s fixture telemetry: %v", language, err)
		}
		n := NativeBindings(s, set)
		if source, _ := sleepParts(n.Books[0].Modules["B1-47"]); len(source) != 0 {
			t.Fatal("English sleep content bound to a different language")
		}
		var out bytes.Buffer
		legacyError := fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language)
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || err.Error() != legacyError || out.Len() != 0 {
			t.Fatalf("legacy output did not reject at the expected source guard: %v", err)
		}
		document, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		options := sleepReaderOptions(set, n)
		options.ExpectedLanguage = language
		if options.PairedReferences.State != "none_selected" || options.PairedReferences.Reason == "" {
			t.Fatalf("%s paired outcome is incoherent: %+v", language, options.PairedReferences)
		}
		if err := validatePairedReferences(document.RecipeReferences, options); err != nil {
			t.Fatalf("%s paired binding rejected: %v", language, err)
		}
		sleepError := fmt.Sprintf("sleep source has no verified translation for %q", language)
		if err := validateSleepSource(document, options); err == nil || err.Error() != sleepError {
			t.Fatalf("%s sleep language guard: %v", language, err)
		}
		publicError := fmt.Sprintf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", language)
		if err := RenderReaderHTML(&out, document, options); err == nil || err.Error() != publicError || out.Len() != 0 {
			t.Fatalf("native output did not reject at the expected source guard: %v", err)
		}
		result, err := RenderReader(context.Background(), n.Books[0], options)
		if err == nil || err.Error() != publicError || !reflect.DeepEqual(result, ReaderResult{}) {
			t.Fatalf("reader did not reject at the expected source guard: %v", err)
		}
	}
	n = NativeBindings(profile.Stored{}, set)
	for _, code := range []string{"B1-47", "B1-48"} {
		m := n.Books[0].Modules[code]
		_, m.Blocks = sleepParts(m)
		n.Books[0].Modules[code] = m
	}
	book2Before := nativeObjectHash(n.Books[1])
	n.nativeSleepForms()
	if book2Before != nativeObjectHash(n.Books[1]) {
		t.Fatal("sleep helper changed Book 2")
	}
	for code, m := range n.Books[0].Modules {
		for i, b := range m.Blocks {
			if !strings.HasPrefix(b.Source, sleepSourcePrefix) {
				continue
			}
			for _, cell := range nativeBlockCells([]bookdocx.Block{b}, nativeModulePath(1, code)) {
				path := strings.Replace(cell.Path, "/Blocks/0/", fmt.Sprintf("/Blocks/%d/", i), 1)
				owner := n.fallback.Bindings[path].Owner
				if owner.ArchiveSHA256 != sleepArchiveSHA || owner.MemberSHA256 != sleepWordSHA || !strings.HasPrefix(owner.Field, b.Source) {
					t.Fatalf("source ownership missing at %s: %+v", path, owner)
				}
			}
		}
	}
}

func TestBook1SleepTrustedHoldSources(t *testing.T) {
	for _, origin := range []string{"linked", "stored", "recorded condition"} {
		t.Run(origin, func(t *testing.T) {
			s, set := sleepFixture(36, false)
			switch origin {
			case "linked":
				s.LinkedSwallowingConcern = true
			case "stored":
				set.Book1.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			case "recorded condition":
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			}
			set = heldSet(s, set)
			n := NativeBindings(s, set)
			if set.Book1.RecipeHold == nil || n.recipeHold == nil || sleepTable(n.Books[0].Modules["B1-48"].Blocks, 1208).Rows[1][0] != "Brushing time" {
				t.Fatal("trusted hold or held source projection missing")
			}
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := sleepReaderOptions(set, n)
			if err := validateSleepSource(d, options); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBook1SleepSourcePagination(t *testing.T) {
	if os.Getenv("BOOK_SLEEP_PDF") != "1" {
		t.Skip("set BOOK_SLEEP_PDF=1 and BOOK_READER_NATIVE=1 for source-only pagination")
	}
	originalEvidence, evidenceSet := os.LookupEnv("BOOK_READER_EVIDENCE_DIR")
	t.Cleanup(func() {
		restored, restoredSet := os.LookupEnv("BOOK_READER_EVIDENCE_DIR")
		if restored != originalEvidence || restoredSet != evidenceSet {
			t.Error("reader evidence environment was not restored")
		}
	})
	t.Setenv("BOOK_READER_EVIDENCE_DIR", "")
	defer ShutdownBrowser()
	compact := func(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), "")) }
	for _, held := range []bool{false, true} {
		for _, tc := range []struct {
			module string
			scope  string
			rows   []string
		}{
			{"B1-47", sleepAgeReferenceScope, []string{"12\u201316 hours", "11\u201314 hours", "10\u201313 hours", "9\u201312 hours for ages 10\u201312; 8\u201310 hours for age 13"}},
			{"B1-48", bedtimeAgeReferenceScope, []string{"Maintain a predictable wind-down routine", "Use familiar activities", "Include simple choices", "Encourage independence", "Maintain consistent bedtimes", "Involve the child"}},
		} {
			t.Run(fmt.Sprintf("%s/held=%t", tc.module, held), func(t *testing.T) {
				s, set := sleepFixture(36, held)
				n := NativeBindings(s, set)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, sleepReaderOptions(set, n)); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, &set.Book1); err != nil {
					t.Fatal(err)
				}
				component := func(output string) string {
					t.Helper()
					nodes := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-sleep-module") == tc.module })
					if len(nodes) != 1 {
						t.Fatalf("sleep component %s count %d", tc.module, len(nodes))
					}
					var out bytes.Buffer
					if err := html.Render(&out, nodes[0]); err != nil {
						t.Fatal(err)
					}
					return out.String()
				}
				nativeComponent, legacyComponent := component(native.String()), component(legacy.String())
				if nativeComponent != legacyComponent {
					t.Fatal("native and legacy printed sleep components differ")
				}
				body := "<style>" + sleepSourceCSS + "</style>" + nativeComponent
				pdf, _ := readerNativePDF(t, "en", body)
				path := filepath.Join(t.TempDir(), "sleep-component.pdf")
				text, _ := parityPDFText(t, path, pdf)
				parityPDFBounds(t, path)
				raw, err := exec.Command("pdftotext", "-raw", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				pages := strings.Split(string(raw), "\f")
				for _, row := range tc.rows {
					found := false
					for _, page := range pages {
						if strings.Contains(compact(page), compact(row)) {
							found = true
							if !strings.Contains(compact(page), compact(tc.scope)) {
								t.Errorf("age reference row %q lost its source scope on continuation", row)
							}
						}
					}
					if !found {
						t.Errorf("age reference row missing from PDF: %q", row)
					}
				}
				if tc.module == "B1-48" {
					for _, word := range []string{"WEDNESDAY", "COMPLETED", "OBSERVATIONS"} {
						if !strings.Contains(strings.ToUpper(string(raw)), word) {
							t.Errorf("tracker word split in PDF: %s", word)
						}
					}
					if strings.Contains(compact(text), compact("Dinner time")) == held {
						t.Error("held dinner-time field projection differs in PDF")
					}
					for _, required := range []string{"For infants below 1 year:", "where possible", "pauses in breathing during sleep"} {
						if !strings.Contains(compact(text), compact(required)) {
							t.Errorf("PDF lost source qualifier %q", required)
						}
					}
				}
			})
		}
	}
}
