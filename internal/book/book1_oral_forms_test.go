package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestOralSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_ORAL_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("set BOOK_ORAL_SOURCE_ARCHIVE to check supplied source")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != oralArchiveSHA {
		t.Fatal("archive changed")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != oralWordSHA {
		t.Fatal("member changed")
	}
	data := growthLogZipMember(t, member, "word/document.xml")
	if fmt.Sprintf("%x", sha256.Sum256(data)) != oralXMLSHA {
		t.Fatal("XML changed")
	}
	var d struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	counts := map[int]int{}
	table := 0
	for i, e := range d.Body.Elements {
		if e.XMLName.Local == "tbl" {
			table++
			counts[i+1] = table
		}
	}
	for _, s := range oralSource.Blocks {
		e := d.Body.Elements[s.D-1]
		if e.XMLName.Local != s.Kind || growthLogXMLText(t, e.XML) != s.Text {
			t.Fatalf("D%d changed", s.D)
		}
		if s.Kind == "p" {
			if parentBook2Runs(s.Runs) != s.Text {
				t.Fatalf("D%d runs changed", s.D)
			}
			continue
		}
		if counts[s.D] != s.Table {
			t.Fatalf("D%d table locator changed", s.D)
		}
		var tab struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+e.XML+"</tbl>"), &tab); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, r := range tab.Rows {
			var row []string
			for _, c := range r.Cells {
				row = append(row, growthLogXMLText(t, c.XML))
			}
			rows = append(rows, row)
		}
		if !reflect.DeepEqual(rows, s.Rows) {
			t.Fatalf("D%d/T%d cell drift", s.D, s.Table)
		}
	}
}

func TestOralFormsHeldOrdinaryNativeLegacy(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			set.Book1.Sections = []Section{{BlockID: "B1-026", TemplateID: "B1-DAILY-01", Title: "Existing oral guidance", Domains: []DailyDomain{{ID: "SYN-DOMAIN", Domain: "Provider context", Reference: "Existing provider content.", Tracker: &TrackerSpec{Title: "Recorded history", Columns: []string{"Observation", "Note"}, Rows: 1, Prefilled: [][]string{{"Synthetic recorded detail", "Synthetic provider note"}}}}}}}
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				set = heldSet(s, set)
			}
			before, _ := json.Marshal(set)
			n := NativeBindings(s, set)
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				for i, b := range n.Books[0].Modules[code].Blocks {
					if !strings.HasPrefix(b.Source, oralPrefix) || b.Paragraph == nil {
						continue
					}
					path := fmt.Sprintf("/Books/0/Modules/%s/Blocks/%d/Paragraph/Runs/0/Text", code, i)
					owner := n.fallback.Bindings[path].Owner
					if owner.ArchiveSHA256 != oralArchiveSHA || owner.MemberSHA256 != oralWordSHA || !strings.Contains(owner.Field, b.Source) {
						t.Fatalf("source ownership lost at %s", path)
					}
				}
			}
			filled, err := bookdocx.Fill(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			xmlText := nativeDocumentXML(t, filled.DOCX)
			for _, phrase := range []string{"Seek urgent dental assessment for:", "Seek emergency medical care immediately for:", "Do not independently add fluoride supplements or drops without professional advice."} {
				if !strings.Contains(xmlText, phrase) {
					t.Errorf("native Word omitted %q", phrase)
				}
			}
			if strings.Contains(xmlText, "&lt;text weight=") {
				t.Fatal("native Word exposed literal warning markup")
			}
			for _, heading := range []string{"B1-43 | Brushing and Fluoride", "B1-44 | Diet and Caries Prevention", "B1-46 | Oral Warning Signs"} {
				if strings.Contains(xmlText, heading) {
					t.Fatalf("Word source heading retains internal code: %s", heading)
				}
			}
			for _, heading := range []string{"Brushing and Fluoride", "Diet and Caries Prevention", "Oral Warning Signs"} {
				if !strings.Contains(xmlText, heading) {
					t.Fatalf("Word source title missing: %s", heading)
				}
			}

			prior, _ := json.Marshal(n.Books)
			n.nativeOralCareForms(set)
			later, _ := json.Marshal(n.Books)
			if !bytes.Equal(prior, later) {
				t.Fatal("source binding is not idempotent or changed Book 2")
			}
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			prepared, err := PrepareParentReader(d, options)
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePreparedOralCareForms(prepared, options); err != nil {
				t.Fatalf("trusted prepared projection: %v", err)
			}
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				for _, preparedTitle := range []bool{false, true} {
					original := d
					if preparedTitle {
						original = prepared
					}
					data, err := json.Marshal(original)
					if err != nil {
						t.Fatal(err)
					}
					var changed bookdocx.ReaderDocument
					if err := json.Unmarshal(data, &changed); err != nil {
						t.Fatal(err)
					}
					for _, node := range changed.Nodes {
						if node.Module != nil && node.Module.Code == code {
							node.Module.Title[0].Runs[0].Text = "Altered heading"
						}
					}
					if preparedTitle {
						if err := validatePreparedOralCareForms(changed, options); err == nil {
							t.Fatalf("prepared title alteration accepted at %s", code)
						}
					} else {
						var out bytes.Buffer
						if err := RenderReaderHTML(&out, changed, options); err == nil || out.Len() != 0 {
							t.Fatalf("raw title alteration accepted or emitted output at %s", code)
						}
					}
				}
			}
			rawPrepared, _ := json.Marshal(prepared)
			var tampered bookdocx.ReaderDocument
			if err := json.Unmarshal(rawPrepared, &tampered); err != nil {
				t.Fatal(err)
			}
			for _, node := range tampered.Nodes {
				if node.Module != nil && node.Module.Code == "B1-43" {
					node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("Unverified finding"))
					break
				}
			}
			if err := validatePreparedOralCareForms(tampered, options); err == nil {
				t.Fatal("prepared projection accepted extra unverified content")
			}
			var native, legacy bytes.Buffer
			if err = RenderReaderHTML(&native, d, options); err != nil {
				t.Fatal(err)
			}
			if err = RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			expectedBlanks := map[int]int{55: 2, 57: 7, 60: 9, 61: 6, 70: 18, 71: 7}
			for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
					modules := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Type == html.ElementNode && compactAttr(n, "data-module") == code })
					if len(modules) != 1 {
						t.Fatalf("%s %s sections=%d", route, code, len(modules))
					}
					got := compactNodeText(modules[0])
					if !strings.Contains(got, oralGap) {
						t.Fatal("missing record gap")
					}
					for _, e := range oralElements(code) {
						if e.Kind == "p" {
							want := e.Text
							if e.Style == "Heading1" {
								want = oralTitle(code)
							}
							if e.D == 1077 {
								want = "Seek urgent dental assessment for:"
							}
							if e.D == 1083 {
								want = "Seek emergency medical care immediately for:"
							}
							if !strings.Contains(got, want) {
								t.Errorf("%s D%d missing", route, e.D)
							}
							continue
						}
						tables := compactHTMLNodes(t, output, func(n *html.Node) bool {
							return n.Data == "table" && compactAttr(n, "data-source") == fmt.Sprintf("%sD%d/T%d", oralPrefix, e.D, e.Table)
						})
						if len(tables) != 1 {
							t.Fatalf("%s T%d count=%d", route, e.Table, len(tables))
						}
						if code == "B1-44" {
							var headerText strings.Builder
							for group := tables[0].FirstChild; group != nil; group = group.NextSibling {
								if group.Data == "thead" {
									headerText.WriteString(compactNodeText(group))
								}
							}
							if strings.Contains(headerText.String(), oralHeldScope) != held {
								t.Fatalf("%s T%d held header scope mismatch", route, e.Table)
							}
						}
						if !reflect.DeepEqual(oralSourceRows(tables[0]), e.Rows[1:]) {
							t.Fatalf("%s T%d rows changed", route, e.Table)
						}
						if want, ok := expectedBlanks[e.Table]; ok {
							blanks := 0
							for _, r := range oralSourceRows(tables[0]) {
								for _, c := range r {
									if c == "" {
										blanks++
									}
								}
							}
							if blanks != want {
								t.Fatalf("%s T%d blanks=%d want=%d", route, e.Table, blanks, want)
							}
						}
					}
					if code == "B1-44" && strings.Contains(got, oralHeldScope) != held {
						t.Fatal("hold scope changed")
					}
				}
				if strings.Contains(output, `&lt;text weight=`) {
					t.Fatal("literal formatting markup exposed")
				}
				if held && !strings.Contains(output, models.SwallowingReviewMessage) {
					t.Fatal("hold lost")
				}
				if !strings.Contains(output, "Existing provider content.") {
					t.Fatal("provider content lost")
				}
				if !strings.Contains(output, "Synthetic recorded detail") || !strings.Contains(output, "Synthetic provider note") {
					t.Fatal("recorded provider row was dropped")
				}

			}
			after, _ := json.Marshal(set)
			if !bytes.Equal(before, after) {
				t.Fatal("input set mutated")
			}
		})
	}
}

func oralSourceRows(table *html.Node) [][]string {
	var rows [][]string
	for group := table.FirstChild; group != nil; group = group.NextSibling {
		if group.Data != "tbody" {
			continue
		}
		for row := group.FirstChild; row != nil; row = row.NextSibling {
			if row.Data != "tr" || compactAttr(row, "class") != "oral-data" {
				continue
			}
			var cells []string
			for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Data == "td" {
					cells = append(cells, compactNodeText(cell))
				}
			}
			rows = append(rows, cells)
		}
	}
	return rows
}

func TestOralSourceDriftAndPrivacy(t *testing.T) {
	s, set := responsiveFixture(t)
	n := NativeBindings(s, set)
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*bookdocx.ReaderDocument, *bookdocx.ReaderModule)
	}{
		{"text", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			for i := range m.Content.Blocks {
				if m.Content.Blocks[i].Source == oralPrefix+"D937" {
					m.Content.Blocks[i].Paragraph.Runs[0].Text = "changed"
				}
			}
		}},
		{"blank", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			for i := range m.Content.Blocks {
				if m.Content.Blocks[i].Source == oralPrefix+"D949/T55" {
					m.Content.Blocks[i].Table.Rows[1][2] = "No"
				}
			}
		}},
		{"locator", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			for i := range m.Content.Blocks {
				if m.Content.Blocks[i].Source == oralPrefix+"D949/T55" {
					m.Content.Blocks[i].Source += "changed"
				}
			}
		}},
		{"missing", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks = m.Content.Blocks[:len(m.Content.Blocks)-1]
		}},
		{"extra provider", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks = append(m.Content.Blocks, nativeText("Invented clinical finding"))
		}},
		{"provider alteration", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks[0].Paragraph.Runs[0].Text = "Altered provider content"
		}},
		{"provider removal", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) { m.Content.Blocks = m.Content.Blocks[1:] }},
		{"removed form", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			var keep []bookdocx.Block
			for _, b := range m.Content.Blocks {
				if !strings.HasPrefix(b.Source, oralPrefix) && !reflect.DeepEqual(b, nativeOralMarker()) {
					keep = append(keep, b)
				}
			}
			m.Content.Blocks = keep
		}},
		{"duplicate", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks = append(m.Content.Blocks, oralBlocks("B1-43")...)
		}},
		{"language", func(d *bookdocx.ReaderDocument, _ *bookdocx.ReaderModule) { d.Language = "bn" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(d)
			var clone bookdocx.ReaderDocument
			if err := json.Unmarshal(raw, &clone); err != nil {
				t.Fatal(err)
			}
			for _, node := range clone.Nodes {
				if node.Module != nil && node.Module.Code == "B1-43" {
					tc.edit(&clone, node.Module)
					break
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, clone, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}); err == nil || out.Len() != 0 {
				t.Fatal("drift accepted or partial output emitted")
			}
		})
	}
	for _, held := range []bool{false, true} {
		candidate := set.Book1
		if held {
			candidate.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
		}
		result, err := parentLegacyOralCareForms(candidate, true)
		if err != nil {
			t.Fatal(err)
		}
		candidate = result.(Book1)
		for i := range candidate.Sections {
			if candidate.Sections[i].BlockID == "B1-44" {
				candidate.Sections[i].Purpose = "unverified advice"
			}
		}
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, candidate.Metadata, candidate); err == nil || out.Len() != 0 {
			t.Fatal("legacy section drift accepted")
		}
	}
	old := set.Book1
	copied, err := parentLegacyOralCareForms(old, false)
	if err != nil || !reflect.DeepEqual(old, copied) {
		t.Fatal("explicit legacy changed unbound input")
	}
	claimed := old
	claimed.Sections = append(append([]Section(nil), old.Sections...), oralSection("B1-44", false))
	if _, err := parentLegacyOralCareForms(claimed, false); err == nil {
		t.Fatal("legacy mode accepted a source claim without current context")
	}
	old.Sections = append(old.Sections, Section{BlockID: "B1-44", TemplateID: oralTemplate, Title: "Changed"})
	if _, err := parentLegacyOralCareForms(old, false); err == nil {
		t.Fatal("legacy mode accepted malformed claimed source")
	}
	damaged := append([]byte(nil), oralSourceJSON...)
	damaged[len(damaged)/2] ^= 1
	if _, err := loadOralSource(damaged); err == nil {
		t.Fatal("asset drift accepted")
	}
	for _, lang := range []string{"bn", "hi"} {
		set.Book1.Metadata.Language = lang
		n := NativeBindings(s, set)
		for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
			if source, _ := oralParts(n.Books[0].Modules[code]); len(source) != 0 {
				t.Fatal("English source attached to different language")
			}
		}
	}
}

func TestOralTitleStructure(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				set = heldSet(s, set)
			}
			bindings := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				for _, isPrepared := range []bool{false, true} {
					for _, change := range []struct {
						name string
						edit func(*bookdocx.ReaderModule)
					}{
						{"empty paragraph", func(m *bookdocx.ReaderModule) { m.Title = append(m.Title, bookdocx.ReaderParagraph{}) }},
						{"empty run", func(m *bookdocx.ReaderModule) { m.Title[0].Runs = append(m.Title[0].Runs, bookdocx.Run{}) }},
						{"bold run", func(m *bookdocx.ReaderModule) { m.Title[0].Runs[0].Bold = true }},
						{"italic run", func(m *bookdocx.ReaderModule) { m.Title[0].Runs[0].Italic = true }},
						{"paragraph style", func(m *bookdocx.ReaderModule) { m.Title[0].Style = "Heading1" }},
						{"source slot", func(m *bookdocx.ReaderModule) { m.Title[0].SourceSlot = "untrusted" }},
					} {
						t.Run(fmt.Sprintf("%s/prepared=%t/%s", code, isPrepared, change.name), func(t *testing.T) {
							original := doc
							if isPrepared {
								original = prepared
							}
							data, err := json.Marshal(original)
							if err != nil {
								t.Fatal(err)
							}
							var changed bookdocx.ReaderDocument
							if err := json.Unmarshal(data, &changed); err != nil {
								t.Fatal(err)
							}
							for _, node := range changed.Nodes {
								if node.Module != nil && node.Module.Code == code {
									change.edit(node.Module)
								}
							}
							if isPrepared {
								if err := validatePreparedOralCareForms(changed, options); err == nil {
									t.Fatal("prepared title structure drift accepted")
								}
							} else {
								var output bytes.Buffer
								if err := RenderReaderHTML(&output, changed, options); err == nil || output.Len() != 0 {
									t.Fatal("raw title structure drift accepted or emitted bytes")
								}
							}
						})
					}
				}
			}
		})
	}
}

func TestOralUnboundRejectsSourceClaims(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				set = heldSet(s, set)
			}
			bindings := NativeBindings(s, set)
			req := bindings.Books[0]
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			for _, change := range []struct {
				name string
				edit func(*bookdocx.ReaderModule)
			}{
				{"intact", func(*bookdocx.ReaderModule) {}},
				{"forged title", func(m *bookdocx.ReaderModule) { m.Title[0].Runs[0].Text = "Forged title" }},
				{"extra provider", func(m *bookdocx.ReaderModule) {
					m.Content.Blocks = append(m.Content.Blocks, nativeText("Unverified observation"))
				}},
				{"partial source", func(m *bookdocx.ReaderModule) { m.Content.Blocks = m.Content.Blocks[:len(m.Content.Blocks)-1] }},
				{"missing held scope", func(m *bookdocx.ReaderModule) {
					var keep []bookdocx.Block
					for _, block := range m.Content.Blocks {
						if !reflect.DeepEqual(block, nativeOralScope()) {
							keep = append(keep, block)
						}
					}
					m.Content.Blocks = keep
				}},
			} {
				t.Run(change.name, func(t *testing.T) {
					for _, isPrepared := range []bool{false, true} {
						original := doc
						if isPrepared {
							original = prepared
						}
						data, err := json.Marshal(original)
						if err != nil {
							t.Fatal(err)
						}
						var changed bookdocx.ReaderDocument
						if err := json.Unmarshal(data, &changed); err != nil {
							t.Fatal(err)
						}
						for _, node := range changed.Nodes {
							if node.Module != nil && node.Module.Code == "B1-44" {
								change.edit(node.Module)
							}
						}
						if isPrepared {
							if err := validatePreparedOralCareForms(changed, options); err == nil {
								t.Fatal("unbound prepared source claim accepted")
							}
						} else {
							var output bytes.Buffer
							if err := RenderReaderHTML(&output, changed, options); err == nil || output.Len() != 0 {
								t.Fatal("unbound raw source claim accepted or emitted bytes")
							}
						}
					}
				})
			}
			result, err := RenderReader(context.Background(), req, options)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
				t.Fatal("unbound request with source claim accepted or emitted bytes")
			}
			old := readerFixture(t, 1, "en")
			if err := validateOralCareForms(old, options); err != nil {
				t.Fatalf("source-free unbound raw document: %v", err)
			}
			if err := validatePreparedOralCareForms(old, options); err != nil {
				t.Fatalf("source-free unbound prepared document: %v", err)
			}
		})
	}
}

func TestOralComponentPDF(t *testing.T) {
	if os.Getenv("BOOK_ORAL_COMPONENT_PDF") != "1" {
		t.Skip("set BOOK_ORAL_COMPONENT_PDF=1 for source-only pagination")
	}
	defer ShutdownBrowser()
	for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
		t.Run(code, func(t *testing.T) {
			pdf, pages := readerNativePDF(t, "en", oralBody(code, oralBlocks(code), oralHeldScope))
			var words strings.Builder
			for _, page := range pageBoxes(t, pdf) {
				for _, word := range page.Words {
					if word.XMin < 0 || word.YMin < 0 || word.XMax > 596 || word.YMax > 843 {
						t.Fatalf("word outside page: %s", word.Text)
					}
					words.WriteString(word.Text)
				}
			}
			flat := strings.Join(strings.Fields(strings.Join(pages, "")), "")
			for _, e := range oralElements(code) {
				if e.Kind != "p" || e.Style == "Heading1" {
					continue
				}
				want := e.Text
				if e.D == 1077 {
					want = "Seek urgent dental assessment for:"
				}
				if e.D == 1083 {
					want = "Seek emergency medical care immediately for:"
				}
				if !strings.Contains(flat, strings.Join(strings.Fields(want), "")) {
					t.Errorf("D%d missing from PDF", e.D)
				}
			}
			if words.Len() == 0 {
				t.Fatal("PDF has no words")
			}
			checks := map[string][]struct {
				row      string
				locators []int
			}{
				"B1-43": {{"Pea-sized amount", []int{937, 953}}},
				"B1-44": {{"Formula feeding", []int{984, 986}}},
				"B1-46": {{"Knocked-out permanent tooth", []int{1065, 1067}}},
			}
			for _, check := range checks[code] {
				found := false
				for _, page := range pages {
					flatPage := strings.Join(strings.Fields(page), "")
					if !strings.Contains(flatPage, strings.Join(strings.Fields(check.row), "")) {
						continue
					}
					found = true
					for _, d := range check.locators {
						for _, e := range oralSource.Blocks {
							if e.D == d && !strings.Contains(flatPage, strings.Join(strings.Fields(e.Text), "")) {
								t.Errorf("row %q separated from D%d qualifier", check.row, d)
							}
						}
					}
				}
				if !found {
					t.Errorf("source reference row %q missing", check.row)
				}
			}

		})
	}
}

func TestOralSourceCurrentContractRequiresEveryModule(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.Sections = []Section{{BlockID: "B1-026", Title: "Existing oral guidance", Prose: []string{"Existing provider content."}}}
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			profileCopy, bookSet := s, set
			if held {
				profileCopy.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				bookSet = heldSet(profileCopy, bookSet)
			}
			n := NativeBindings(profileCopy, bookSet)
			req := n.Books[0]
			options := ReaderOptions{Book1: &bookSet.Book1, Book2: &bookSet.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				data, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				var suppressed bookdocx.Request
				if err := json.Unmarshal(data, &suppressed); err != nil {
					t.Fatal(err)
				}
				suppressed.Modules[code] = bookdocx.Module{Suppressed: true, Gap: "Untrusted omission"}
				doc, err := bookdocx.ReadContent(context.Background(), suppressed)
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
					t.Fatalf("suppressed %s accepted by HTML", code)
				}
				result, err := RenderReader(context.Background(), suppressed, options)
				if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
					t.Fatalf("suppressed %s accepted by reader", code)
				}
			}
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				m := req.Modules[code]
				var keep []bookdocx.Block
				for _, b := range m.Blocks {
					if !strings.HasPrefix(b.Source, oralPrefix) && !reflect.DeepEqual(b, nativeOralMarker()) && !reflect.DeepEqual(b, nativeOralScope()) {
						keep = append(keep, b)
					}
				}
				keep = append(keep, nativeText("The oral source is unavailable."))
				m.Blocks = keep
				req.Modules[code] = m
			}
			d, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			var htmlOutput bytes.Buffer
			if err = RenderReaderHTML(&htmlOutput, d, options); err == nil || htmlOutput.Len() != 0 {
				t.Fatal("current HTML accepted wholly removed source or forged gap")
			}
			for _, spoof := range []func(*bookdocx.ReaderDocument){func(d *bookdocx.ReaderDocument) { d.Book = 2 }, func(d *bookdocx.ReaderDocument) { d.Language = "bn" }} {
				raw, _ := json.Marshal(d)
				var changed bookdocx.ReaderDocument
				if err := json.Unmarshal(raw, &changed); err != nil {
					t.Fatal(err)
				}
				spoof(&changed)
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, changed, options); err == nil || out.Len() != 0 {
					t.Fatal("spoofed document identity accepted")
				}
			}
			result, err := RenderReader(context.Background(), req, options)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 {
				t.Fatal("current reader accepted wholly removed source or emitted bytes")
			}
			for _, spoof := range []func(*bookdocx.Request){func(r *bookdocx.Request) { r.Book = 2 }, func(r *bookdocx.Request) { r.Language = "bn" }} {
				changed := req
				spoof(&changed)
				result, err := RenderReader(context.Background(), changed, options)
				if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 {
					t.Fatal("spoofed request identity accepted or emitted bytes")
				}
			}

		})
	}
	old := readerFixture(t, 1, "en")
	legacy := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, Book1SourceContract: Book1SourceLegacyUnbound}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, old, legacy); err != nil {
		t.Fatalf("explicit unbound compatibility: %v", err)
	}
	invalid := legacy
	invalid.Book1SourceContract = Book1SourceContract(255)
	out.Reset()
	if err := RenderReaderHTML(&out, old, invalid); err == nil || out.Len() != 0 {
		t.Fatal("unknown contract accepted")
	}
}

func TestOralSourceUnavailableFailsCurrent(t *testing.T) {
	for _, lang := range []string{"bn", "hi"} {
		t.Run(lang, func(t *testing.T) {
			s, set := responsiveFixture(t)
			s.LanguageID = lang
			set.Book1.Metadata.Language = lang
			set.Book2.Metadata.Language = lang
			n := NativeBindings(s, set)
			for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
				if source, _ := oralParts(n.Books[0].Modules[code]); len(source) != 0 {
					t.Fatal("untranslated source attached")
				}
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: lang}
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
				t.Fatal("missing translation accepted in current HTML")
			}
			result, err := RenderReader(context.Background(), n.Books[0], options)
			if err == nil || len(result.PDF) != 0 || len(result.HTML) != 0 {
				t.Fatal("missing translation accepted in current reader")
			}
			out.Reset()
			if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
				t.Fatal("missing translation accepted in current legacy output")
			}
		})
	}
}

func TestOralAssembledDynamicLabels(t *testing.T) {
	if os.Getenv("BOOK_ORAL_ASSEMBLY_TEST") != "1" {
		t.Skip("set BOOK_ORAL_ASSEMBLY_TEST=1 with an isolated source database")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("TEST_DATABASE_URL is required when BOOK_ORAL_ASSEMBLY_TEST=1")
	}
	pool := testPool(t)
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			asOf := time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)
			s := profile.Stored{
				ChildID: "ORAL-ASSEMBLY-TEST", DisplayName: "Fictional oral test child",
				DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
				LanguageID:  "en", RegionCulture: "West Bengal / East India", DietType: "Vegetarian",
			}
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			}
			set, err := AssembleSet(context.Background(), pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			if len(set.Book1.Sections) == 0 || (set.Book1.RecipeHold != nil) != held {
				t.Fatal("assembled Book 1 or recorded hold missing")
			}
			if !held && len(set.Book2.MealSections) == 0 {
				t.Fatal("ordinary assembled Book 2 label context missing")
			}
			dynamicProviderLabel := false
			for _, section := range set.Book1.Sections {
				if section.BlockID == "B1-026" {
					for _, domain := range section.Domains {
						if domain.ID != "" && domain.Domain != "" {
							dynamicProviderLabel = true
						}
					}
				}
			}
			if !dynamicProviderLabel {
				t.Fatal("assembled oral provider domain label missing")
			}
			bindings := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateOralCareForms(doc, options); err != nil {
				t.Fatal(err)
			}
			if err := validatePreparedOralCareForms(prepared, options); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err != nil || output.Len() == 0 {
				t.Fatalf("assembled reader: %v", err)
			}
			hashJSON := func(v any) [32]byte {
				t.Helper()
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return sha256.Sum256(data)
			}
			t.Logf("synthetic assembly held=%t input_sha256=%x set_sha256=%x request_sha256=%x raw_sha256=%x prepared_sha256=%x html_sha256=%x master_sha256=%s source_member_sha256=%s source_asset_sha256=%s", held, hashJSON(s), hashJSON(set), hashJSON(bindings.Books[0]), hashJSON(doc), hashJSON(prepared), sha256.Sum256(output.Bytes()), doc.TemplateSHA256, oralWordSHA, oralAssetSHA)
		})
	}
}

func TestOralSourceContinuationPDF(t *testing.T) {
	if os.Getenv("BOOK_ORAL_COMPONENT_PDF") != "1" {
		t.Skip("set BOOK_ORAL_COMPONENT_PDF=1 for source-only continuation")
	}
	defer ShutdownBrowser()
	for _, tc := range []struct {
		code       string
		table      int
		row        string
		qualifiers []int
		held       bool
	}{
		{"B1-43", 54, "Pea-sized amount", []int{937, 953}, false},
		{"B1-44", 59, "Formula feeding", []int{984, 986}, false},
		{"B1-44", 59, "Formula feeding", []int{984, 986}, true},
		{"B1-46", 69, "Knocked-out permanent tooth", []int{1065, 1067}, false},
	} {
		t.Run(fmt.Sprintf("%s/held=%t", tc.code, tc.held), func(t *testing.T) {
			blocks := oralBlocks(tc.code)
			for i := range blocks {
				if strings.HasSuffix(blocks[i].Source, fmt.Sprintf("/T%d", tc.table)) {
					rows := blocks[i].Table.Rows
					original := append([][]string(nil), rows[1:]...)
					for j := 0; j < 6; j++ {
						for _, row := range original {
							blocks[i].Table.Rows = append(blocks[i].Table.Rows, append([]string(nil), row...))
						}
					}
				}
			}
			scope := ""
			if tc.held {
				scope = oralHeldScope
			}
			_, pages := readerNativePDF(t, "en", oralBody(tc.code, blocks, scope))
			seen := 0
			for _, page := range pages {
				flat := strings.Join(strings.Fields(page), "")
				if !strings.Contains(flat, strings.Join(strings.Fields(tc.row), "")) {
					continue
				}
				seen++
				if tc.held && !strings.Contains(flat, strings.Join(strings.Fields(oralHeldScope), "")) {
					t.Error("held continuation row separated from general-reference scope")
				}
				for _, d := range tc.qualifiers {
					for _, e := range oralSource.Blocks {
						if e.D == d && !strings.Contains(flat, strings.Join(strings.Fields(e.Text), "")) {
							t.Errorf("continuation row separated from qualifier D%d", d)
						}
					}
				}
			}
			if seen < 2 {
				t.Fatalf("source row appeared on %d pages, continuation not exercised", seen)
			}
		})
	}
}

func TestOralReturnedReaderComponent(t *testing.T) {
	if os.Getenv("BOOK_ORAL_RETURNED_COMPONENT") != "1" {
		t.Skip("set BOOK_ORAL_RETURNED_COMPONENT=1 for synthetic returned-document checks")
	}
	dir := os.Getenv("BOOK_ORAL_COMPONENT_DIR")
	if dir == "" {
		t.Fatal("BOOK_ORAL_COMPONENT_DIR is required for retained synthetic verification output")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			set.Book1.Sections = []Section{{BlockID: "B1-026", TemplateID: "B1-DAILY-01", Title: "Existing oral guidance", Prose: []string{"Existing provider content."}}}
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				set = heldSet(s, set)
			}
			n := NativeBindings(s, set)
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			result, err := RenderReader(context.Background(), n.Books[0], options)
			if err != nil {
				t.Fatal(err)
			}
			xmlText := nativeDocumentXML(t, result.DOCX)
			path := filepath.Join(dir, fmt.Sprintf("synthetic-oral-held-%t.pdf", held))
			pdfText, _ := parityPDFText(t, path, result.PDF)
			parityPDFBounds(t, path)
			for _, title := range []string{"Brushing and Fluoride", "Diet and Caries Prevention", "Oral Warning Signs"} {
				if !strings.Contains(xmlText, title) || !strings.Contains(pdfText, strings.Join(strings.Fields(title), "")) {
					t.Fatalf("returned format lacks title %q", title)
				}
			}
			for _, raw := range []string{"B1-43 | Brushing and Fluoride", "B1-44 | Diet and Caries Prevention", "B1-46 | Oral Warning Signs"} {
				if strings.Contains(xmlText, raw) {
					t.Fatalf("returned Word retains source title code %q", raw)
				}
			}
			for _, text := range []string{"Seek urgent dental assessment for:", "Seek emergency medical care immediately for:", "Do not independently add fluoride supplements or drops without professional advice."} {
				if !strings.Contains(xmlText, text) || !strings.Contains(pdfText, strings.Join(strings.Fields(text), "")) {
					t.Fatalf("warning missing from returned formats: %s", text)
				}
			}
			if strings.Contains(xmlText, "&lt;text weight=") || strings.Contains(pdfText, "&lt;textweight=") {
				t.Fatal("source markup displayed")
			}
			if held && (!strings.Contains(xmlText, oralHeldScope) || !strings.Contains(pdfText, strings.Join(strings.Fields(oralHeldScope), ""))) {
				t.Fatal("held scope missing in returned formats")
			}
			t.Logf("synthetic returned component held=%t docx_sha256=%x pdf_sha256=%x", held, sha256.Sum256(result.DOCX), sha256.Sum256(result.PDF))
		})
	}
}
