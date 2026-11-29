package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestDentalSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_DENTAL_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("set BOOK_DENTAL_SOURCE_ARCHIVE to verify original supplied source")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != dentalArchiveSHA {
		t.Fatal("source archive changed")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != dentalWordSHA {
		t.Fatal("source member changed")
	}
	document := growthLogZipMember(t, member, "word/document.xml")
	if fmt.Sprintf("%x", sha256.Sum256(document)) != dentalSource.XMLSHA {
		t.Fatal("source XML changed")
	}
	var doc struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(document, &doc); err != nil {
		t.Fatal(err)
	}
	tables := map[int]int{}
	count := 0
	for i, e := range doc.Body.Elements {
		if e.XMLName.Local == "tbl" {
			count++
			tables[i+1] = count
		}
	}
	for _, source := range dentalSource.Blocks {
		e := doc.Body.Elements[source.D-1]
		if e.XMLName.Local != source.Kind || growthLogXMLText(t, e.XML) != source.Text {
			t.Fatalf("D%d source changed", source.D)
		}
		if source.Kind == "p" {
			if parentBook2Runs(source.Runs) != source.Text {
				t.Fatalf("D%d runs differ", source.D)
			}
			continue
		}
		if tables[source.D] != source.Table {
			t.Fatalf("D%d table locator changed", source.D)
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+e.XML+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, r := range table.Rows {
			var row []string
			for _, c := range r.Cells {
				row = append(row, growthLogXMLText(t, c.XML))
			}
			rows = append(rows, row)
		}
		if !reflect.DeepEqual(rows, source.Rows) {
			t.Fatalf("D%d/T%d rows changed", source.D, source.Table)
		}
	}
	t.Log("Exact supplied archive, member, XML and all 61 source elements verified")
}

func TestDentalOrdinaryHeldNativeLegacy(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			set.Book1.Sections = []Section{{BlockID: "B1-026", TemplateID: "B1-DAILY-01", Title: "Recorded oral care", Purpose: "Recorded source warning retained."}}
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				set = heldSet(s, set)
			}
			before, _ := json.Marshal(set)
			n := NativeBindings(s, set)
			for _, code := range []string{"B1-42", "B1-45"} {
				found := false
				for _, omission := range n.Omissions[0] {
					found = found || omission == code+": "+dentalRecordGap(code)
				}
				if !found {
					t.Fatalf("%s personal record gap missing from omissions", code)
				}
			}
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(doc)
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language}); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				blank, reference, forms := 0, 0, 0
				for _, code := range []string{"B1-42", "B1-45"} {
					modules := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-module") == code })
					if len(modules) != 1 {
						t.Fatalf("%s: %s count=%d", route, code, len(modules))
					}
					text := compactNodeText(modules[0])
					if !strings.Contains(text, dentalRecordGap(code)) {
						t.Fatalf("%s: personal gap lost", route)
					}
					if strings.Contains(text, dentalOriginalGap(code)) {
						t.Fatalf("%s: uncollected input was described as a personal record", route)
					}
					for _, e := range dentalElements(code) {
						if e.Kind == "p" {
							want := e.Text
							if e.Style == "Heading1" {
								want = dentalTitle(code)
							}
							if !strings.Contains(text, want) {
								t.Fatalf("%s: D%d source paragraph missing", route, e.D)
							}
							continue
						}
						tables := compactHTMLNodes(t, output, func(n *html.Node) bool {
							return n.Data == "table" && strings.HasSuffix(compactAttr(n, "data-source"), fmt.Sprintf("/D%d/T%d", e.D, e.Table))
						})
						if len(tables) != 1 {
							t.Fatalf("%s: table T%d missing or duplicated", route, e.Table)
						}
						rows := compactRows(tables[0])
						if !reflect.DeepEqual(rows, e.Rows[1:]) {
							t.Fatalf("%s: T%d values/blank rows changed: %v", route, e.Table, rows)
						}
						if e.Table == 50 || e.Table == 51 {
							reference++
						} else {
							forms++
						}
						for _, row := range rows {
							for _, cell := range row {
								if cell == "" {
									blank++
								}
							}
						}
						if e.Table == 50 || e.Table == 51 || e.Table == 64 {
							qualifier := dentalSource.Blocks[3].Text
							if e.Table == 64 {
								for _, el := range dentalSource.Blocks {
									if el.D == 1040 {
										qualifier = el.Text
									}
								}
							}
							found := false
							for c := tables[0].FirstChild; c != nil; c = c.NextSibling {
								if c.Data == "thead" && strings.Contains(compactNodeText(c), qualifier) {
									found = true
								}
							}
							if !found {
								t.Fatalf("%s: T%d continuation qualifier missing", route, e.Table)
							}
						}
					}
				}
				if blank != 85 || reference != 2 || forms != 8 {
					t.Fatalf("%s: blanks=%d reference=%d forms=%d", route, blank, reference, forms)
				}
				visible := compactNodeText(parseParentHTML(t, output))
				if !strings.Contains(visible, "Recorded source warning retained.") || held && !strings.Contains(visible, models.SwallowingReviewMessage) {
					t.Fatalf("%s: warning or hold lost", route)
				}
				if strings.Contains(visible, "B1-42") || strings.Contains(visible, "B1-45") || strings.Contains(visible, dentalWordSHA) {
					t.Fatalf("%s: internal identity printed", route)
				}
			}
			after, _ := json.Marshal(set)
			afterDoc, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
				t.Fatal("raw record or source document changed")
			}
			if held && len(n.Books[0].RecipeReferences) != 0 {
				t.Fatal("dental forms bypassed recipe hold")
			}
		})
	}
}

func TestDentalMasterTitlesAndNavigation(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			if held {
				s.LinkedSwallowingConcern = true
				set = heldSet(s, set)
			}
			n := NativeBindings(s, set)
			opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			load := func() bookdocx.ReaderDocument {
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				return doc
			}
			doc := load()
			doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "See B1-42 and B1-45."}}}, SourceSlot: "test/dental-navigation"}})
			if err := validateDentalSource(doc, opts); err != nil {
				t.Fatalf("master title rejected: %v", err)
			}
			prepared, err := PrepareParentReader(doc, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateDentalSource(prepared, opts); err != nil {
				t.Fatalf("prepared master title rejected: %v", err)
			}
			found := false
			for _, node := range prepared.Nodes {
				if node.Paragraph != nil && node.Paragraph.SourceSlot == "test/dental-navigation" {
					found = parentBook2Runs(node.Paragraph.Runs) == "See Tooth eruption record and Dental visit record."
				}
			}
			if !found {
				t.Fatal("dental references did not use the fixed master titles")
			}
			for _, code := range []string{"B1-42", "B1-45"} {
				for _, mutation := range []string{"text", "extra-run", "missing"} {
					changed := load()
					for _, node := range changed.Nodes {
						if node.Module != nil && node.Module.Code == code {
							switch mutation {
							case "text":
								node.Module.Title[0].Runs[0].Text = "Unrecorded dental finding"
							case "extra-run":
								node.Module.Title[0].Runs = append(node.Module.Title[0].Runs, bookdocx.Run{Text: " added"})
							case "missing":
								node.Module.Title = nil
							}
						}
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, changed, opts); err == nil || out.Len() != 0 {
						t.Fatalf("%s %s title reached HTML", code, mutation)
					}
				}
				raw := load()
				changed, err := PrepareParentReader(raw, opts)
				if err != nil {
					t.Fatal(err)
				}
				for _, node := range changed.Nodes {
					if node.Module != nil && node.Module.Code == code {
						node.Module.Title[0].Runs[0].Text = "Unrecorded dental finding"
					}
				}
				var out bytes.Buffer
				if err := renderPreparedParentHTML(&out, changed, opts, sleepSourceBindings(raw)); err == nil || out.Len() != 0 {
					t.Fatalf("%s changed prepared title reached output", code)
				}
			}
			forged := set.Book1
			forged.Sections = append(append([]Section(nil), forged.Sections...), Section{BlockID: "B1-42", Title: "Unrecorded dental finding"})
			request := n.Books[0]
			request.Modules = make(map[string]bookdocx.Module, len(n.Books[0].Modules))
			for code, module := range n.Books[0].Modules {
				request.Modules[code] = module
			}
			module := request.Modules["B1-02"]
			module.Blocks = append(append([]bookdocx.Block(nil), module.Blocks...), nativeText("See B1-42."))
			request.Modules["B1-02"] = module
			forgedOpts := opts
			forgedOpts.Book1 = &forged
			result, err := RenderReader(context.Background(), request, forgedOpts)
			if err == nil || !strings.Contains(err.Error(), "unresolved") || !strings.Contains(err.Error(), "B1-42") || len(result.HTML) != 0 || len(result.PDF) != 0 {
				t.Fatalf("ambiguous dental reference was not rejected before PDF output: %v", err)
			}
		})
	}
}

func TestDentalSourceDriftRejectsBeforeOutput(t *testing.T) {
	for _, change := range []string{"text", "cell", "missing", "all-missing", "identity", "duplicate", "module", "language", "book", "personal-gap", "duplicate-gap", "extra-gap", "unowned-suffix"} {
		t.Run(change, func(t *testing.T) {
			s, set := responsiveFixture(t)
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			duplicate := doc
			duplicate.Nodes = append(append([]bookdocx.ReaderNode(nil), doc.Nodes...), bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-42", Content: bookdocx.Module{Gap: "Not recorded."}}})
			var duplicateOutput bytes.Buffer
			duplicateOpts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			if err := validateDentalSource(duplicate, duplicateOpts); err == nil || !strings.Contains(err.Error(), "duplicate dental source") {
				t.Fatalf("duplicate dental module not identified: %v", err)
			}
			if err := RenderReaderHTML(&duplicateOutput, duplicate, duplicateOpts); err == nil || duplicateOutput.Len() != 0 {
				t.Fatal("duplicate dental module reached HTML output")
			}
			legacyDoc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range legacyDoc.Nodes {
				if node.Module != nil && node.Module.Code == "B1-42" {
					node.Module.Content.Blocks[2].Paragraph.Runs[0].Text += " changed"
				}
			}
			var legacyOutput bytes.Buffer
			legacyOpts := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound}
			if err := validateDentalSource(legacyDoc, legacyOpts); err == nil || !strings.Contains(err.Error(), "dental source") {
				t.Fatalf("changed dental source not identified: %v", err)
			}
			if err := RenderReaderHTML(&legacyOutput, legacyDoc, legacyOpts); err == nil || legacyOutput.Len() != 0 {
				t.Fatal("explicit older mode accepted changed claimed dental source")
			}
			var nodes []bookdocx.ReaderNode
			for _, node := range doc.Nodes {
				if node.Module != nil && dentalTitle(node.Module.Code) != "" {
					nodes = append(nodes, node)
				}
			}
			doc.Nodes = nodes
			for _, node := range doc.Nodes {
				if m := node.Module; m != nil && m.Code == "B1-42" {
					switch change {
					case "text":
						m.Content.Blocks[2].Paragraph.Runs[0].Text += " changed"
					case "cell":
						m.Content.Blocks[11].Table.Rows[1][1] = "Invented observation"
					case "missing":
						m.Content.Blocks = m.Content.Blocks[1:]
					case "all-missing":
						m.Content.Blocks = nil
					case "identity":
						m.Content.Blocks[0].Source = "unknown-source"
					case "duplicate":
						m.Content.Blocks = append(m.Content.Blocks, m.Content.Blocks[0])
					case "module":
						m.Code = "B1-43"
					case "language":
						doc.Language = "bn"
					case "book":
						doc.Book = 2
					case "personal-gap":
						m.Content.Blocks[len(m.Content.Blocks)-1].Paragraph.Runs[0].Text = "Invented finding"
					case "duplicate-gap":
						m.Content.Blocks = append(m.Content.Blocks, dentalGapBlock("B1-42", dentalRecordGap("B1-42")))
					case "extra-gap":
						m.Content.Blocks = append(m.Content.Blocks, dentalGapBlock("B1-42", "Invented finding"))
					case "unowned-suffix":
						m.Content.Blocks = append(m.Content.Blocks, bookdocx.Block{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Unrecorded dental finding"}}}})
					}
				}
			}
			var out bytes.Buffer
			err = RenderReaderHTML(&out, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language})
			if err == nil || out.Len() != 0 {
				t.Fatalf("changed source reached output: %v", err)
			}
		})
	}
	s, set := responsiveFixture(t)
	n := NativeBindings(s, set)
	m := n.Books[0].Modules["B1-42"]
	m.Blocks[2].Paragraph.Runs[0].Text += " changed"
	n.Books[0].Modules["B1-42"] = m
	result, err := RenderReader(context.Background(), n.Books[0], ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language})
	if err == nil || !strings.Contains(err.Error(), "dental source") || len(result.HTML) != 0 || len(result.PDF) != 0 {
		t.Fatalf("changed source reached PDF renderer: %v", err)
	}
	changed := append([]byte(nil), dentalSourceJSON...)
	changed[len(changed)-2] = ' '
	if _, err := loadDentalSource(changed); err == nil {
		t.Fatal("changed embedded source accepted")
	}
	_, set = responsiveFixture(t)
	set.Book1.Sections = []Section{dentalSection("B1-42")}
	set.Book1.Sections[0].Prose = []string{"Invented finding"}
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
		t.Fatal("changed legacy source accepted")
	}
}

func TestDentalUnavailableAndUnselected(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		s, set := responsiveFixture(t)
		s.LanguageID = language
		set.Book1.Metadata.Language = language
		set.Book2.Metadata.Language = language
		n := NativeBindings(s, set)
		for _, code := range []string{"B1-42", "B1-45"} {
			source, _ := dentalParts(n.Books[0].Modules[code])
			if (len(source) > 0) != (language == "en") {
				t.Fatalf("%s: source language scope changed", language)
			}
			if language != "en" {
				want := code + ": supplied dental source has no approved " + language + " version or localized gap"
				found := false
				for _, omission := range n.Omissions[0] {
					found = found || omission == want
				}
				if !found {
					t.Fatalf("%s: source language gap not recorded", language)
				}
			}
		}
		var legacy bytes.Buffer
		err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1)
		if language == "en" {
			if err != nil || !strings.Contains(legacy.String(), `class="dental-source"`) {
				t.Fatalf("English legacy source unavailable: %v", err)
			}
		} else if err == nil || legacy.Len() != 0 {
			t.Fatalf("%s: missing localized source was not blocked", language)
		}
		if language != "en" {
			older, err := parentLegacyDentalSource(set.Book1, language, false)
			if err != nil || !reflect.DeepEqual(older, set.Book1) {
				t.Fatalf("%s: explicitly older provider-only model changed: %v", language, err)
			}
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var native bytes.Buffer
		err = RenderReaderHTML(&native, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language})
		if language == "en" && err != nil || language != "en" && (err == nil || native.Len() != 0) {
			t.Fatalf("%s: native source language scope: %v", language, err)
		}
		if language != "en" {
			err = validateDentalSource(doc, ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: language})
			if err == nil || !strings.Contains(err.Error(), "localized gap") {
				t.Fatalf("%s: dental source unavailability was not identified: %v", language, err)
			}
		}
	}
	_, set := responsiveFixture(t)
	n := NativeSet{Books: [2]bookdocx.Request{{Language: "en", Modules: map[string]bookdocx.Module{"B1-42": {Suppressed: true}}}}}
	n.nativeDentalSource(set)
	if len(n.Books[0].Modules) != 1 || len(n.Books[0].Modules["B1-42"].Blocks) != 0 {
		t.Fatal("missing or suppressed destination enabled")
	}
}

func TestDentalRequiredSourceCannotBeRemoved(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := responsiveFixture(t)
			if held {
				s.LinkedSwallowingConcern = true
				set = heldSet(s, set)
			}
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			preparedOpts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			prepared, err := PrepareParentReader(doc, preparedOpts)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateDentalSource(prepared, preparedOpts); err != nil {
				t.Fatalf("prepared dental source changed: %v", err)
			}
			for _, node := range prepared.Nodes {
				if node.Module != nil && node.Module.Code == "B1-42" {
					node.Module.Content.Blocks = append(node.Module.Content.Blocks, bookdocx.Block{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Unrecorded dental finding"}}}})
				}
			}
			var preparedOutput bytes.Buffer
			if err := renderPreparedParentHTML(&preparedOutput, prepared, preparedOpts, sleepSourceBindings(doc)); err == nil || preparedOutput.Len() != 0 {
				t.Fatal("unowned dental text reached prepared output")
			}
			injected, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range injected.Nodes {
				if node.Module != nil && node.Module.Code == "B1-42" {
					node.Module.Content.Blocks = append([]bookdocx.Block{{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Unrecorded dental finding"}}}}}, node.Module.Content.Blocks...)
				}
			}
			injectedOpts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			if err := validateDentalSource(injected, injectedOpts); err == nil || !strings.Contains(err.Error(), "dental source") {
				t.Fatalf("unowned dental text not identified: %v", err)
			}
			var injectedOutput bytes.Buffer
			if err := RenderReaderHTML(&injectedOutput, injected, injectedOpts); err == nil || injectedOutput.Len() != 0 {
				t.Fatal("unowned dental text reached HTML output")
			}
			injectedRequest := n.Books[0]
			injectedRequest.Modules = make(map[string]bookdocx.Module, len(n.Books[0].Modules))
			for code, module := range n.Books[0].Modules {
				injectedRequest.Modules[code] = module
			}
			module := injectedRequest.Modules["B1-42"]
			module.Blocks = append([]bookdocx.Block{{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Unrecorded dental finding"}}}}}, module.Blocks...)
			injectedRequest.Modules["B1-42"] = module
			injectedResult, err := RenderReader(context.Background(), injectedRequest, injectedOpts)
			if err == nil || !strings.Contains(err.Error(), "dental source") || len(injectedResult.HTML) != 0 || len(injectedResult.PDF) != 0 {
				t.Fatalf("unowned dental text reached PDF output: %v", err)
			}
			for _, mutation := range []string{"altered", "duplicate", "extra"} {
				request := n.Books[0]
				request.Modules = make(map[string]bookdocx.Module, len(n.Books[0].Modules))
				for code, original := range n.Books[0].Modules {
					request.Modules[code] = original
				}
				changed := request.Modules["B1-42"]
				changed.Blocks = append([]bookdocx.Block(nil), changed.Blocks...)
				switch mutation {
				case "altered":
					changed.Blocks[len(changed.Blocks)-1] = dentalGapBlock("B1-42", "Unrecorded dental finding")
				case "duplicate":
					changed.Blocks = append(changed.Blocks, dentalGapBlock("B1-42", dentalRecordGap("B1-42")))
				case "extra":
					changed.Blocks = append(changed.Blocks, dentalGapBlock("B1-42", "Unrecorded dental finding"))
				}
				request.Modules["B1-42"] = changed
				changedDoc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				var changedHTML bytes.Buffer
				if err := RenderReaderHTML(&changedHTML, changedDoc, injectedOpts); err == nil || changedHTML.Len() != 0 {
					t.Fatalf("%s dental gap reached HTML output", mutation)
				}
				changedPDF, err := RenderReader(context.Background(), request, injectedOpts)
				if err == nil || len(changedPDF.HTML) != 0 || len(changedPDF.PDF) != 0 {
					t.Fatalf("%s dental gap reached PDF output", mutation)
				}
			}
			var nodes []bookdocx.ReaderNode
			for _, node := range doc.Nodes {
				if node.Module == nil || dentalTitle(node.Module.Code) == "" {
					nodes = append(nodes, node)
				}
			}
			doc.Nodes = nodes
			var out bytes.Buffer
			opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language}
			if err := RenderReaderHTML(&out, doc, opts); err == nil || out.Len() != 0 {
				t.Fatal("entire required dental modules removed from HTML reader")
			}
			for _, spoof := range []string{"book", "language"} {
				changed := doc
				if spoof == "book" {
					changed.Book = 2
				} else {
					changed.Language = "hi"
				}
				out.Reset()
				if err := RenderReaderHTML(&out, changed, opts); err == nil || out.Len() != 0 {
					t.Fatalf("entire modules removed and %s spoofed", spoof)
				}
			}
			request := n.Books[0]
			request.Modules["B1-42"] = bookdocx.Module{Gap: "Not recorded."}
			request.Modules["B1-45"] = bookdocx.Module{Gap: "Not recorded."}
			result, err := RenderReader(context.Background(), request, opts)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 {
				t.Fatal("entire required dental sources removed from PDF reader")
			}
			request.Modules["B1-42"] = bookdocx.Module{Suppressed: true, Gap: "Not recorded."}
			request.Modules["B1-45"] = bookdocx.Module{Suppressed: true, Gap: "Not recorded."}
			result, err = RenderReader(context.Background(), request, opts)
			if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 {
				t.Fatal("unsupported suppression removed required dental sources")
			}
			opts.Book1SourceContract = Book1SourceLegacyUnbound
			out.Reset()
			if err := RenderReaderHTML(&out, doc, opts); err != nil || out.Len() == 0 {
				t.Fatalf("explicit older unbound document rejected: %v", err)
			}
			older := doc
			older.Nodes = append(append([]bookdocx.ReaderNode(nil), doc.Nodes...), bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{
				Code: "B1-42", Content: bookdocx.Module{Blocks: []bookdocx.Block{{Source: "older/provider/dental", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Older provider record"}}}}}},
			}})
			if err := validateDentalSource(older, opts); err != nil {
				t.Fatalf("unrelated older source incorrectly treated as dental restoration: %v", err)
			}
		})
	}
}

func TestDentalLegacyRestoresMissingSectionsAndRejectsDuplicates(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := responsiveFixture(t)
		if held {
			s.LinkedSwallowingConcern = true
			set = heldSet(s, set)
		}
		before, _ := json.Marshal(set.Book1)
		first, err := parentLegacyDentalSource(set.Book1, set.Book1.Metadata.Language, true)
		if err != nil {
			t.Fatal(err)
		}
		bound := first.(Book1)
		second, err := parentLegacyDentalSource(bound, bound.Metadata.Language, true)
		if err != nil || !reflect.DeepEqual(second, bound) {
			t.Fatalf("legacy dental binding is not stable: %v", err)
		}
		altered := bound
		altered.Sections = append([]Section(nil), bound.Sections...)
		for i := range altered.Sections {
			if altered.Sections[i].TemplateID == dentalTemplate && altered.Sections[i].BlockID == "B1-42" {
				altered.Sections[i].Purpose = "Unrecorded dental finding"
			}
		}
		var alteredOutput bytes.Buffer
		if err := RenderHTML(&alteredOutput, Kind1, altered.Metadata, altered); err == nil || alteredOutput.Len() != 0 {
			t.Fatal("altered dental gap reached legacy output")
		}
		bound.Sections = append(bound.Sections, dentalSection("B1-42"))
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, bound.Metadata, bound); err == nil || out.Len() != 0 {
			t.Fatal("duplicate dental section reached legacy output")
		}
		after, _ := json.Marshal(set.Book1)
		if !bytes.Equal(before, after) {
			t.Fatal("legacy binding mutated the original record")
		}
	}
}
