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

func dentalCompletedFixture(t *testing.T, s profile.Stored, set Set) Set {
	t.Helper()
	set = heldSet(s, set)
	if set.Book1.RecipeHold != nil {
		hold := set.Book1.RecipeHold
		set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	} else {
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("dental fixture selection telemetry: %v", err)
	}
	return set
}

func dentalReaderOptions(t *testing.T, set Set, n NativeSet) ReaderOptions {
	t.Helper()
	pair := n.PairedReferenceExpectation()
	want := "none_selected"
	if set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil {
		want = "held"
	}
	if pair.State != want || pair.Reason == "" || len(pair.References) != 0 {
		t.Fatalf("dental fixture paired outcome = %+v, want %s", pair, want)
	}
	opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language, PairedReferences: &pair}
	if err := validatePairedReferences(n.Books[0].RecipeReferences, opts); err != nil {
		t.Fatalf("dental fixture paired references: %v", err)
	}
	return opts
}

func dentalRejectedResult(t *testing.T, result ReaderResult, err error, cause string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), cause) || !reflect.DeepEqual(result, ReaderResult{}) {
		t.Fatalf("dental reader rejection %q returned data or wrong error: %v", cause, err)
	}
}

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
			}
			set = dentalCompletedFixture(t, s, set)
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
			if err := RenderReaderHTML(&native, doc, dentalReaderOptions(t, set, n)); err != nil {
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
					if strings.Contains(text, dentalRecordGap(code)) {
						t.Fatalf("%s: absent record placeholder printed", route)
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
				visible := readerVisibleText(t, output)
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
			}
			set = dentalCompletedFixture(t, s, set)
			n := NativeBindings(s, set)
			opts := dentalReaderOptions(t, set, n)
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
					if err := RenderReaderHTML(&out, changed, opts); err == nil || !strings.Contains(err.Error(), "dental source") || out.Len() != 0 {
						t.Fatalf("%s %s title guard masked: %v", code, mutation, err)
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
				if err := renderPreparedParentHTML(&out, changed, opts, sleepSourceBindings(raw)); err == nil || !strings.Contains(err.Error(), "dental source") || out.Len() != 0 {
					t.Fatalf("%s changed prepared title guard masked: %v", code, err)
				}
			}
			forged := set.Book1
			forged.Sections = append(append([]Section(nil), forged.Sections...), Section{BlockID: "B1-42", Title: "Unrecorded dental finding"})
			request := n.Books[0]
			request.Modules = make(map[string]bookdocx.Module, len(n.Books[0].Modules))
			for code, module := range n.Books[0].Modules {
				request.Modules[code] = module
			}
			module := request.Modules["B1-06"]
			module.Blocks = append(append([]bookdocx.Block(nil), module.Blocks...), nativeText("See B1-42."))
			request.Modules["B1-06"] = module
			referenceDoc, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			var valid bytes.Buffer
			if err := RenderReaderHTML(&valid, referenceDoc, opts); err != nil || !strings.Contains(valid.String(), "See Tooth eruption record.") {
				t.Fatalf("valid dental reference did not reach HTML: %v", err)
			}
			forgedOpts := opts
			forgedOpts.Book1 = &forged
			if _, err := PrepareParentReader(referenceDoc, forgedOpts); err == nil || !strings.Contains(err.Error(), `unresolved code "B1-42"`) {
				t.Fatalf("ambiguous dental reference was not rejected during preparation: %v", err)
			}
			var rejected bytes.Buffer
			if err := RenderReaderHTML(&rejected, referenceDoc, forgedOpts); err == nil || !strings.Contains(err.Error(), `unresolved code "B1-42"`) || rejected.Len() != 0 {
				t.Fatalf("ambiguous dental reference was not rejected before HTML output: %v", err)
			}
			result, err := RenderReader(context.Background(), request, forgedOpts)
			dentalRejectedResult(t, result, err, `unresolved code "B1-42"`)
		})
	}
}

func TestDentalSourceDriftRejectsBeforeOutput(t *testing.T) {
	for _, change := range []string{"text", "cell", "missing", "all-missing", "identity", "duplicate", "module", "language", "book", "personal-gap", "duplicate-gap", "extra-gap", "unowned-suffix"} {
		t.Run(change, func(t *testing.T) {
			s, set := responsiveFixture(t)
			set = dentalCompletedFixture(t, s, set)
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			duplicate := doc
			duplicate.Nodes = append(append([]bookdocx.ReaderNode(nil), doc.Nodes...), bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-42", Content: bookdocx.Module{Gap: "Not recorded."}}})
			var duplicateOutput bytes.Buffer
			duplicateOpts := dentalReaderOptions(t, set, n)
			if err := validateDentalSource(duplicate, duplicateOpts); err == nil || !strings.Contains(err.Error(), "duplicate dental source") {
				t.Fatalf("duplicate dental module not identified: %v", err)
			}
			if err := RenderReaderHTML(&duplicateOutput, duplicate, duplicateOpts); err == nil || !strings.Contains(err.Error(), "duplicate dental source") || duplicateOutput.Len() != 0 {
				t.Fatalf("duplicate dental guard masked: %v", err)
			}
			legacyDoc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var dentalClaim []bookdocx.ReaderNode
			for _, node := range legacyDoc.Nodes {
				if node.Module != nil && node.Module.Code == "B1-42" {
					node.Module.Content.Blocks[2].Paragraph.Runs[0].Text += " changed"
					dentalClaim = append(dentalClaim, node)
				}
			}
			if len(dentalClaim) != 1 {
				t.Fatalf("legacy dental claim count = %d", len(dentalClaim))
			}
			legacyDoc.Nodes = dentalClaim
			var legacyOutput bytes.Buffer
			legacyOpts := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound}
			if err := validateDentalSource(legacyDoc, legacyOpts); err == nil || !strings.Contains(err.Error(), "dental source") {
				t.Fatalf("changed dental source not identified: %v", err)
			}
			if err := RenderReaderHTML(&legacyOutput, legacyDoc, legacyOpts); err == nil || !strings.Contains(err.Error(), "dental source") || legacyOutput.Len() != 0 {
				t.Fatalf("older claimed dental source guard masked: %v", err)
			}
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
			err = RenderReaderHTML(&out, doc, dentalReaderOptions(t, set, n))
			if err == nil || out.Len() != 0 {
				t.Fatalf("changed source reached output: %v", err)
			}
			if change != "module" && change != "language" && change != "book" && !strings.Contains(err.Error(), "dental source") {
				t.Fatalf("dental source guard masked by another error: %v", err)
			}
		})
	}
	s, set := responsiveFixture(t)
	set = dentalCompletedFixture(t, s, set)
	n := NativeBindings(s, set)
	m := n.Books[0].Modules["B1-42"]
	m.Blocks[2].Paragraph.Runs[0].Text += " changed"
	n.Books[0].Modules["B1-42"] = m
	result, err := RenderReader(context.Background(), n.Books[0], dentalReaderOptions(t, set, n))
	dentalRejectedResult(t, result, err, "dental source")
	changed := append([]byte(nil), dentalSourceJSON...)
	changed[len(changed)-2] = ' '
	if _, err := loadDentalSource(changed); err == nil {
		t.Fatal("changed embedded source accepted")
	}
	_, set = responsiveFixture(t)
	set.Book1.Sections = []Section{dentalSection("B1-42")}
	set.Book1.Sections[0].Prose = []string{"Invented finding"}
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || !strings.Contains(err.Error(), "legacy dental source") || out.Len() != 0 {
		t.Fatalf("changed legacy dental guard masked: %v", err)
	}
}

func TestDentalUnavailableAndUnselected(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		s, set := responsiveFixture(t)
		s.LanguageID = language
		set.Book1.Metadata.Language = language
		set.Book2.Metadata.Language = language
		set = dentalCompletedFixture(t, s, set)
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
		} else if want := fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language); err == nil || err.Error() != want || legacy.Len() != 0 {
			t.Fatalf("%s: earlier legacy observation language guard was not reached: %v", language, err)
		}
		if language != "en" {
			older, err := parentLegacyDentalSource(set.Book1, language, false)
			if err != nil || !reflect.DeepEqual(older, set.Book1) {
				t.Fatalf("%s: explicitly older provider-only model changed: %v", language, err)
			}
			if _, err := parentLegacyDentalSource(set.Book1, language, true); err == nil || !strings.Contains(err.Error(), "localized gap") {
				t.Fatalf("%s: direct legacy dental language gap was not identified: %v", language, err)
			}
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var native bytes.Buffer
		opts := dentalReaderOptions(t, set, n)
		err = RenderReaderHTML(&native, doc, opts)
		if language == "en" && err != nil {
			t.Fatalf("%s: native source language scope: %v", language, err)
		}
		if language != "en" {
			earlier := ValidateBook1SourceLanguage(language)
			if earlier == nil || err == nil || err.Error() != earlier.Error() || native.Len() != 0 {
				t.Fatalf("%s: earlier oral language guard was not reached: %v", language, err)
			}
			result, readerErr := RenderReader(context.Background(), n.Books[0], opts)
			dentalRejectedResult(t, result, readerErr, earlier.Error())
			dentalErr := validateDentalSource(doc, opts)
			if dentalErr == nil || !strings.Contains(dentalErr.Error(), "localized gap") {
				t.Fatalf("%s: direct dental source unavailability was not identified: %v", language, dentalErr)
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
			}
			set = dentalCompletedFixture(t, s, set)
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			preparedOpts := dentalReaderOptions(t, set, n)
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
			if err := renderPreparedParentHTML(&preparedOutput, prepared, preparedOpts, sleepSourceBindings(doc)); err == nil || !strings.Contains(err.Error(), "dental source") || preparedOutput.Len() != 0 {
				t.Fatalf("prepared unowned dental guard masked: %v", err)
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
			injectedOpts := dentalReaderOptions(t, set, n)
			if err := validateDentalSource(injected, injectedOpts); err == nil || !strings.Contains(err.Error(), "dental source") {
				t.Fatalf("unowned dental text not identified: %v", err)
			}
			var injectedOutput bytes.Buffer
			if err := RenderReaderHTML(&injectedOutput, injected, injectedOpts); err == nil || !strings.Contains(err.Error(), "dental source") || injectedOutput.Len() != 0 {
				t.Fatalf("unowned dental HTML guard masked: %v", err)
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
			dentalRejectedResult(t, injectedResult, err, "dental source")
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
				if err := RenderReaderHTML(&changedHTML, changedDoc, injectedOpts); err == nil || !strings.Contains(err.Error(), "dental source") || changedHTML.Len() != 0 {
					t.Fatalf("%s dental gap guard masked: %v", mutation, err)
				}
				changedPDF, err := RenderReader(context.Background(), request, injectedOpts)
				dentalRejectedResult(t, changedPDF, err, "dental source")
			}
			var nodes []bookdocx.ReaderNode
			for _, node := range doc.Nodes {
				if node.Module == nil || dentalTitle(node.Module.Code) == "" {
					nodes = append(nodes, node)
				}
			}
			doc.Nodes = nodes
			var out bytes.Buffer
			opts := dentalReaderOptions(t, set, n)
			if err := RenderReaderHTML(&out, doc, opts); err == nil || !strings.Contains(err.Error(), "required dental source") || out.Len() != 0 {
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
			dentalRejectedResult(t, result, err, "dental source")
			request.Modules["B1-42"] = bookdocx.Module{Suppressed: true, Gap: "Not recorded."}
			request.Modules["B1-45"] = bookdocx.Module{Suppressed: true, Gap: "Not recorded."}
			result, err = RenderReader(context.Background(), request, opts)
			dentalRejectedResult(t, result, err, "dental source")
			opts.Book1SourceContract = Book1SourceLegacyUnbound
			out.Reset()
			unbound := doc
			unbound.Nodes = []bookdocx.ReaderNode{{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Older source-free document."}}}}}}
			if err := RenderReaderHTML(&out, unbound, opts); err != nil || out.Len() == 0 {
				t.Fatalf("explicit older unbound document rejected: %v", err)
			}
			older := unbound
			older.Nodes = append(append([]bookdocx.ReaderNode(nil), unbound.Nodes...), bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{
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
		}
		set = dentalCompletedFixture(t, s, set)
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
		if err := RenderHTML(&alteredOutput, Kind1, altered.Metadata, altered); err == nil || !strings.Contains(err.Error(), "legacy dental source") || alteredOutput.Len() != 0 {
			t.Fatalf("altered legacy dental guard masked: %v", err)
		}
		bound.Sections = append(bound.Sections, dentalSection("B1-42"))
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, bound.Metadata, bound); err == nil || !strings.Contains(err.Error(), "legacy dental source") || out.Len() != 0 {
			t.Fatalf("duplicate legacy dental guard masked: %v", err)
		}
		after, _ := json.Marshal(set.Book1)
		if !bytes.Equal(before, after) {
			t.Fatal("legacy binding mutated the original record")
		}
	}
}
