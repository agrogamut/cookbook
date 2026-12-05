package book

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestBook1SafetySourceOriginalWord(t *testing.T) {
	path := os.Getenv("BOOK_SAFETY_WORD_ZIP")
	if path == "" {
		t.Skip("set BOOK_SAFETY_WORD_ZIP to verify the original supplied Word archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != book1SafetyArchiveSHA {
		t.Fatal("archive identity changed")
	}
	read := func(data []byte, name string) []byte {
		t.Helper()
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		file, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		out, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	member := read(archive, book1SafetySource.Member)
	if fmt.Sprintf("%x", sha256.Sum256(member)) != book1SafetyWordSHA {
		t.Fatal("Word member identity changed")
	}
	docXML := read(member, "word/document.xml")
	if fmt.Sprintf("%x", sha256.Sum256(docXML)) != book1SafetyXMLSHA {
		t.Fatal("Word XML identity changed")
	}
	var doc struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				Inner   string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(docXML, &doc); err != nil {
		t.Fatal(err)
	}
	tables := 0
	tableAt := map[int]int{}
	for i, el := range doc.Body.Elements {
		if el.XMLName.Local == "tbl" {
			tables++
			tableAt[i+1] = tables
		}
	}
	for _, expected := range book1SafetySource.Blocks {
		el := doc.Body.Elements[expected.D-1]
		if el.XMLName.Local != expected.Kind {
			t.Fatalf("D%d kind changed", expected.D)
		}
		if expected.Kind == "p" {
			decoder := xml.NewDecoder(strings.NewReader("<p>" + el.Inner + "</p>"))
			var text strings.Builder
			for {
				token, err := decoder.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if start, ok := token.(xml.StartElement); ok && start.Name.Local == "t" {
					var part string
					if err := decoder.DecodeElement(&part, &start); err != nil {
						t.Fatal(err)
					}
					text.WriteString(part)
				}
			}
			if text.String() != expected.Text {
				t.Errorf("D%d paragraph differs", expected.D)
			}
			continue
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					Paragraphs []struct {
						Runs []struct {
							Text string `xml:"t"`
						} `xml:"r"`
					} `xml:"p"`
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
				var content strings.Builder
				for _, p := range cell.Paragraphs {
					for _, run := range p.Runs {
						content.WriteString(run.Text)
					}
				}
				cells = append(cells, content.String())
			}
			rows = append(rows, cells)
		}
		if tableAt[expected.D] != expected.T || !reflect.DeepEqual(rows, expected.Rows) {
			t.Errorf("D%d T%d cells or location differ", expected.D, expected.T)
		}
	}
}

func book1SafetyFixture(t *testing.T, region string, held bool) (profile.Stored, Set, bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	s.RegionCulture = region
	s.Allergens = []profile.DeclaredAllergen{
		{Group: "Recorded confirmed food", Status: "confirmed", Source: "parent_reported"},
		{Group: "Recorded suspected food", Status: "suspected", Source: "parent_reported"},
	}
	set.Book2.MealSections = nil
	set.RecipeReferences = nil
	set.Book1.Sections = []Section{{BlockID: "B1-018", Title: "Allergy & Safety", TemplateID: "B1-SAFETY-01", Safety: &SafetyCard{
		Confirmed: []string{"Recorded confirmed food"}, Suspected: []string{"Recorded suspected food"},
		Rules: []Row{{Label: "Recorded hazard", Reference: "Recorded reference", Note: "Recorded warning"}},
	}}}
	if held {
		s.LinkedSwallowingConcern = true
		set = heldSet(s, set)
		hold := set.Book1.RecipeHold
		set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	} else {
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid synthetic selection telemetry: %v", err)
	}
	before, err := json.Marshal([]any{s, set})
	if err != nil {
		t.Fatal(err)
	}
	native := NativeBindings(s, set)
	after, err := json.Marshal([]any{s, set})
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("source binding changed the stored profile or assembled set")
	}
	document, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	options := book1SafetyReaderOptions(t, &set, native)
	if err := validatePairedReferences(document.RecipeReferences, options); err != nil {
		t.Fatalf("fixture document pair: %v", err)
	}
	return s, set, document, options
}

func book1SafetyReaderOptions(t *testing.T, set *Set, native NativeSet) ReaderOptions {
	t.Helper()
	paired := native.PairedReferenceExpectation()
	want := "none_selected"
	if set.Book1.RecipeHold != nil {
		want = "held"
	}
	if paired.State != want || paired.Reason == "" || len(paired.References) != 0 {
		t.Fatalf("unexpected safety fixture pair: %+v", paired)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language, PairedReferences: &paired}
	if err := validatePairedReferences(native.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("fixture request pair: %v", err)
	}
	return options
}

func book1SafetyOldRequest(t *testing.T, native NativeSet, claimed bool) bookdocx.Request {
	t.Helper()
	manifest, err := bookdocx.Bindings(1, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	request := bookdocx.Request{Book: 1, Language: "en", Version: "v1", Modules: map[string]bookdocx.Module{}}
	for _, binding := range manifest.Bindings {
		request.Modules[binding.Code] = bookdocx.Module{Gap: "Source content was not supplied."}
	}
	request.Modules["B1-49"] = bookdocx.Module{Suppressed: true, Gap: "Planner omitted from this synthetic source-free fixture."}
	if claimed {
		for _, code := range []string{"B1-57", "B1-58"} {
			request.Modules[code] = native.Books[0].Modules[code]
		}
	}
	document, err := bookdocx.ReadContent(context.Background(), request)
	if err != nil {
		t.Fatalf("synthetic source-free request: %v", err)
	}
	for _, node := range document.Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			t.Fatal("suppressed planner appeared in synthetic source-free document")
		}
	}
	return request
}

func book1SafetyRequireError(t *testing.T, err error, expected string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("expected %q error, got %v", expected, err)
	}
}

func book1SafetyRequireEmptyResult(t *testing.T, result ReaderResult) {
	t.Helper()
	if !reflect.DeepEqual(result, ReaderResult{}) {
		t.Fatalf("rejected reader returned nonzero result: %+v", result)
	}
}

func TestBook1SafetySourceNativeLegacy(t *testing.T) {
	for _, region := range []string{"", "West Bengal / East India", "Bangladesh"} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("region=%s/held=%t", region, held), func(t *testing.T) {
				_, set, document, options := book1SafetyFixture(t, region, held)
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, document, options); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				for name, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
					root := parseParentHTML(t, output)
					units := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-safety-source") != "" })
					if len(units) != 2 {
						t.Fatalf("%s: expected two reference units, got %d", name, len(units))
					}
					text := strings.Join(strings.Fields(compactNodeText(root)), " ")
					for _, wanted := range []string{
						book1SafetyTemperatureGap, book1SafetyScope, book1SafetyPlanScope,
						"A food allergy is different from food intolerance.", "Never assume that every child will react to the same allergens.",
						"Use the child's prescribed adrenaline auto-injector immediately, if available, according to the allergy action plan.",
						"Call emergency medical services and arrange immediate hospital assessment.", "Follow the child's prescribed emergency action plan.",
						"Provide a written allergy action plan when prescribed.", "Ensure prescribed emergency medication is accessible",
						"Do not put fingers blindly into the child's mouth", "Preparation must also account for the child's chewing and swallowing ability, not age alone.",
						"Confirmed:", "Suspected", "Recorded confirmed food", "Recorded suspected food", "Recorded warning",
					} {
						if !strings.Contains(text, wanted) {
							t.Errorf("%s: missing %q", name, wanted)
						}
					}
					for _, forbidden := range []string{book1SafetyJurisdictionGap, "74°C", "75°C", "112 in India", "Under FSSAI food-labelling requirements"} {
						if strings.Contains(text, forbidden) {
							t.Errorf("%s: unsupported jurisdiction or unresolved temperature %q", name, forbidden)
						}
					}
					if held && !strings.Contains(text, models.SwallowingReviewMessage) {
						t.Errorf("%s: swallowing hold missing", name)
					}
					if held && strings.Contains(text, "Food-safety practice behind every recipe in this book") {
						t.Errorf("%s: held output implies an available recipe set", name)
					}
					checkSafetySourceRendered(t, name, root)
					checkSafetyBlankForms(t, name, output)
				}
			})
		}
	}
}

func checkSafetySourceRendered(t *testing.T, route string, root *html.Node) {
	t.Helper()
	bySource := map[string][]*html.Node{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if source := compactAttr(node, "data-source"); source != "" {
			bySource[source] = append(bySource[source], node)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	for _, original := range book1SafetySource.Blocks {
		id := book1SafetySourcePrefix + "D" + fmt.Sprint(original.D)
		switch original.D {
		case 1599, 1678, 1722, 1749, 1777, 1796:
			id = book1SafetyDisplayPrefix + "D" + fmt.Sprint(original.D)
		}
		nodes := bySource[id]
		if original.D == 1777 {
			if len(nodes) != 0 {
				t.Errorf("%s: absent jurisdiction placeholder printed", route)
			}
			continue
		}
		if len(nodes) != 1 {
			t.Errorf("%s: D%d rendered %d times", route, original.D, len(nodes))
			continue
		}
		if original.Kind == "p" {
			want := original.Text
			switch original.D {
			case 1599, 1722:
				want = book1SafetyTitle(original.Module)
			case 1678:
				want = book1SafetyTemperatureGap
			case 1749:
				want = "Call emergency medical services and arrange immediate hospital assessment."
			}
			if strings.Join(strings.Fields(compactNodeText(nodes[0])), " ") != strings.Join(strings.Fields(want), " ") {
				t.Errorf("%s: D%d differs from its source-scoped projection", route, original.D)
			}
			switch original.D {
			case 1740, 1748, 1749, 1750, 1751, 1832, 1833:
				if compactAttr(nodes[0], "class") != "source-safety-warning" {
					t.Errorf("%s: D%d lost warning emphasis", route, original.D)
				}
			}
			continue
		}
		var table *html.Node
		for c := nodes[0].FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "table" {
				table = c
				break
			}
		}
		if table == nil {
			t.Errorf("%s: T%d missing table", route, original.T)
			continue
		}
		var headings []string
		for group := table.FirstChild; group != nil; group = group.NextSibling {
			if group.Data != "thead" {
				continue
			}
			for row := group.FirstChild; row != nil; row = row.NextSibling {
				for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Data == "th" && compactAttr(cell, "class") != "source-table-scope" {
						headings = append(headings, compactNodeText(cell))
					}
				}
			}
		}
		if !reflect.DeepEqual(headings, original.Rows[0]) || !reflect.DeepEqual(compactRows(table), original.Rows[1:]) {
			t.Errorf("%s: T%d body cells changed", route, original.T)
		}
		if original.T == 108 {
			var header *html.Node
			for group := table.FirstChild; group != nil; group = group.NextSibling {
				if group.Data == "thead" {
					header = group
				}
			}
			if header == nil || !strings.Contains(compactNodeText(header), book1SafetyAbilityText()) || !strings.Contains(compactNodeText(header), book1SafetyScope) {
				t.Errorf("%s: T108 repeating header lacks source ability and reference scope", route)
			}
		}
	}
}

func checkSafetyBlankForms(t *testing.T, route, output string) {
	t.Helper()
	for table, blankCount := range map[string]int{"103": 10, "104": 9, "107": 7, "109": 7, "111": 10, "112": 8} {
		forms := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-source-table") == table })
		if len(forms) != 1 {
			t.Errorf("%s: table %s occurred %d times", route, table, len(forms))
			continue
		}
		count, choices := 0, 0
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && compactAttr(n, "class") == "write-line" {
				count++
			}
			if n.Type == html.ElementNode && compactAttr(n, "class") == "source-unselected-choice" && compactNodeText(n) == "Yes / No" {
				choices++
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(forms[0])
		wantChoices := 0
		if table == "104" || table == "111" {
			wantChoices = 1
		}
		if count != blankCount || choices != wantChoices {
			t.Errorf("%s: table %s has %d blanks and %d choices, want %d and %d", route, table, count, choices, blankCount, wantChoices)
		}
	}
}

func TestBook1SafetySourceRejectsDrift(t *testing.T) {
	for _, change := range []string{"paragraph", "form answer", "provenance", "destination", "language", "missing block", "missing source"} {
		t.Run(change, func(t *testing.T) {
			_, _, doc, options := book1SafetyFixture(t, "", false)
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-58" {
					continue
				}
				m := node.Module
				for i := range m.Content.Blocks {
					block := &m.Content.Blocks[i]
					if !book1SafetyIsSource(*block) {
						continue
					}
					switch change {
					case "paragraph":
						block.Paragraph.Runs[0].Text += " altered"
					case "form answer":
						for j := range m.Content.Blocks {
							if m.Content.Blocks[j].Source == book1SafetySourcePrefix+"D1835" {
								m.Content.Blocks[j].Table.Rows[1][1] = "Yes"
							}
						}
					case "provenance":
						block.Source = "unknown"
					case "destination":
						m.Code = "B1-54"
					case "language":
						doc.Language = "bn"
					case "missing block":
						m.Content.Blocks = append(m.Content.Blocks[:i], m.Content.Blocks[i+1:]...)
					case "missing source":
						_, m.Content.Blocks = book1SafetyParts(m.Content)
					}
					break
				}
				break
			}
			var out bytes.Buffer
			expected := "Book 1 safety reference differs"
			if change == "provenance" {
				expected = "Book 1 safety reference has an unknown source identity"
			} else if change == "missing source" {
				expected = "Book 1 safety references must remain together"
			} else if change == "language" {
				expected = "Book 1 safety source context does not match document identity"
			}
			book1SafetyRequireError(t, validateBook1SafetySource(doc, options), expected)
			if change == "language" {
				expected = "reader output does not match its expected book and language"
			}
			book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), expected)
			if out.Len() != 0 {
				t.Fatal("changed source produced output bytes")
			}
		})
	}
}

func TestBook1SafetySourceLanguageAndIdempotence(t *testing.T) {
	s, set, _, _ := book1SafetyFixture(t, "", false)
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			localized := set
			localized.Book1.Metadata.Language = language
			localized.Book2.Metadata.Language = language
			localizedProfile := s
			localizedProfile.LanguageID = language
			if err := validateHeldAssembly(localizedProfile, localized.Book1, localized.Book2); err != nil {
				t.Fatalf("invalid localized fixture telemetry: %v", err)
			}
			n := NativeBindings(localizedProfile, localized)
			for _, code := range []string{"B1-57", "B1-58"} {
				if blocks, _ := book1SafetyParts(n.Books[0].Modules[code]); len(blocks) != 0 {
					t.Fatalf("%s included untranslated source", code)
				}
			}
			if !strings.Contains(strings.Join(n.Omissions[0], " "), book1SafetyLanguageGap) {
				t.Fatal("missing source-language audit gap")
			}
			options := book1SafetyReaderOptions(t, &localized, n)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			safetyError := "B1-57/B1-58: " + book1SafetyLanguageGap
			if err := validateBook1SafetySource(doc, options); err == nil || err.Error() != safetyError {
				t.Fatalf("expected safety language error %q, got %v", safetyError, err)
			}
			oralError := fmt.Sprintf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", language)
			if err := RenderReaderHTML(&out, doc, options); err == nil || err.Error() != oralError || out.Len() != 0 {
				t.Fatalf("unavailable language HTML: %v, bytes: %d", err, out.Len())
			}
			result, err := RenderReader(context.Background(), n.Books[0], options)
			if err == nil || err.Error() != oralError {
				t.Fatalf("unavailable language reader: %v", err)
			}
			book1SafetyRequireEmptyResult(t, result)
			out.Reset()
			observationError := fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language)
			if err := RenderHTML(&out, Kind1, localized.Book1.Metadata, localized.Book1); err == nil || err.Error() != observationError || out.Len() != 0 {
				t.Fatalf("unavailable language legacy: %v, bytes: %d", err, out.Len())
			}
			options.Book1SourceContract = Book1SourceLegacyUnbound
			if err := validateBook1SafetySource(doc, options); err != nil {
				t.Fatalf("explicit legacy compatibility: %v", err)
			}
		})
	}
	set.Book1.Metadata.Language = "en"
	n := NativeBindings(s, set)
	before := nativeObjectHash(n.Books)
	omissions := append([]string(nil), n.Omissions[0]...)
	n.nativeBook1SafetySource()
	if nativeObjectHash(n.Books) != before || !reflect.DeepEqual(n.Omissions[0], omissions) {
		t.Fatal("repeated binding changed books")
	}
}

func TestBook1SafetySourceOwnership(t *testing.T) {
	s, set, _, _ := book1SafetyFixture(t, "", false)
	n := NativeBindings(s, set)
	for _, code := range []string{"B1-57", "B1-58"} {
		prefix := nativeModulePath(1, code)
		for i, block := range n.Books[0].Modules[code].Blocks {
			if !book1SafetyIsSource(block) {
				continue
			}
			for _, cell := range nativeBlockCells([]bookdocx.Block{block}, prefix) {
				path := strings.Replace(cell.Path, "/Blocks/0/", fmt.Sprintf("/Blocks/%d/", i), 1)
				owner := n.fallback.Bindings[path].Owner
				want := "supplied-word/" + code
				revision := book1SafetyWordSHA
				if strings.HasPrefix(block.Source, book1SafetyDisplayPrefix) {
					want = "presentation/book1-safety/" + code
					revision = book1SafetyAssetSHA
				}
				if owner.Source != want || owner.Revision != revision || owner.EnglishSHA256 != nativeHash(*cell.Value) || owner.ArchiveSHA256 != book1SafetyArchiveSHA || owner.MemberSHA256 != book1SafetyWordSHA || !strings.HasPrefix(owner.Field, block.Source) {
					t.Errorf("%s: wrong owner at %s: %+v", code, path, owner)
				}
			}
		}
	}
}

func TestBook1SafetySourceMixedOwnershipAfterHold(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set, _, _ := book1SafetyFixture(t, "", held)
			set.Book2.SafetySOP = []SafetyGuideline{{SOPID: "SOP-TEST", Area: "Synthetic area", Rule: "Synthetic provider rule"}}
			n := NativeBindings(s, set)
			for _, target := range []struct {
				book int
				code string
			}{{1, "B1-57"}, {2, "B2-07"}, {2, "B2-08"}} {
				prefix := nativeModulePath(target.book, target.code)
				present := map[string]bool{}
				for i, block := range n.Books[target.book-1].Modules[target.code].Blocks {
					for _, cell := range nativeBlockCells([]bookdocx.Block{block}, prefix) {
						path := strings.Replace(cell.Path, "/Blocks/0/", fmt.Sprintf("/Blocks/%d/", i), 1)
						present[path] = true
						owner := n.fallback.Bindings[path].Owner
						want, revision := "provider-food-safety", nativeObjectHash(set.Book2.SafetySOP)
						if target.code == "B2-08" {
							revision = nativeObjectHash([]any{set.Book2.HoneyRule, set.Book2.ChokingHazards, set.Book2.FeedingSafetySources})
						} else if book1SafetyIsSource(block) {
							want, revision = "supplied-word/"+target.code, book1SafetyWordSHA
							if strings.HasPrefix(block.Source, book1SafetyDisplayPrefix) {
								want, revision = "presentation/book1-safety/"+target.code, book1SafetyAssetSHA
							}
						}
						if owner.Source != want || owner.Revision != revision || owner.EnglishSHA256 != nativeHash(*cell.Value) {
							t.Errorf("%s: wrong owner at %s: %+v", target.code, path, owner)
						}
					}
				}
				for path := range n.fallback.Bindings {
					if strings.HasPrefix(path, prefix+"/Blocks/") && !present[path] {
						t.Errorf("%s: stale owner at %s", target.code, path)
					}
				}
			}
		})
	}
}

func TestBook1SafetySourceNativeWordScope(t *testing.T) {
	for _, region := range []string{"", "West Bengal / East India", "Bangladesh"} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("region=%s/held=%t", region, held), func(t *testing.T) {
				_, _, doc, _ := book1SafetyFixture(t, region, held)
				z, err := zip.NewReader(bytes.NewReader(doc.DOCX), int64(len(doc.DOCX)))
				if err != nil {
					t.Fatal(err)
				}
				file, err := z.Open("word/document.xml")
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				decoder := xml.NewDecoder(file)
				var text strings.Builder
				for {
					token, err := decoder.Token()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					if start, ok := token.(xml.StartElement); ok && start.Name.Local == "t" {
						var part string
						if err := decoder.DecodeElement(&part, &start); err != nil {
							t.Fatal(err)
						}
						text.WriteString(part)
						text.WriteByte(' ')
					}
				}
				content := text.String()
				for _, want := range []string{book1SafetyScope, book1SafetyTemperatureGap, book1SafetyPlanScope, "Call emergency medical services and arrange immediate hospital assessment.", "Known food allergy", "Suspected allergen, if under assessment"} {
					if !strings.Contains(content, want) {
						t.Errorf("native Word missing %q", want)
					}
				}
				for _, forbidden := range []string{book1SafetyJurisdictionGap, "74°C", "75°C", "112 in India", "Under FSSAI food-labelling requirements"} {
					if strings.Contains(content, forbidden) {
						t.Errorf("native Word contains unsupported source value %q", forbidden)
					}
				}
				if held && !strings.Contains(content, models.SwallowingReviewMessage) {
					t.Error("native Word lost swallowing hold")
				}
			})
		}
	}
}

func TestBook1SafetySourceRequiredAndLegacy(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set, _, _ := book1SafetyFixture(t, "", held)
			n := NativeBindings(s, set)
			request := n.Books[0]
			for _, code := range []string{"B1-57", "B1-58"} {
				module := request.Modules[code]
				_, module.Blocks = book1SafetyParts(module)
				request.Modules[code] = module
			}
			contextOptions := book1SafetyReaderOptions(t, &set, n)
			doc, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			book1SafetyRequireError(t, validateBook1SafetySource(doc, contextOptions), "Book 1 safety references are required")
			book1SafetyRequireError(t, RenderReaderHTML(&out, doc, contextOptions), "Book 1 safety references are required")
			if out.Len() != 0 {
				t.Fatal("current HTML produced bytes after removing both references")
			}
			for _, change := range []string{"book", "language"} {
				altered := doc
				if change == "book" {
					altered.Book = 2
				} else {
					altered.Language = "bn"
				}
				out.Reset()
				if err := RenderReaderHTML(&out, altered, contextOptions); err == nil || out.Len() != 0 {
					t.Fatalf("current HTML accepted spoofed %s with both references removed", change)
				}
			}
			result, err := RenderReader(context.Background(), request, contextOptions)
			book1SafetyRequireError(t, err, "Book 1 safety references are required")
			book1SafetyRequireEmptyResult(t, result)
			for _, change := range []string{"book", "language"} {
				altered := request
				if change == "book" {
					altered.Book = 2
				} else {
					altered.Language = "bn"
				}
				result, err := RenderReader(context.Background(), altered, contextOptions)
				book1SafetyRequireError(t, err, "reader output does not match its expected book and language")
				book1SafetyRequireEmptyResult(t, result)
			}
			contextOptions.Book1SourceContract = Book1SourceLegacyUnbound
			oldRequest := book1SafetyOldRequest(t, n, false)
			doc, err = bookdocx.ReadContent(context.Background(), oldRequest)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateBook1SafetyProjection(doc, contextOptions, false); err != nil {
				t.Fatalf("explicit legacy source-free raw document: %v", err)
			}
			if err := RenderReaderHTML(&out, doc, contextOptions); err != nil {
				t.Fatalf("explicit legacy source-free document: %v", err)
			}
			if strings.Contains(out.String(), `data-safety-source=`) {
				t.Fatal("legacy compatibility fabricated a source binding")
			}
			prepared, err := PrepareParentReader(doc, contextOptions)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateBook1SafetyProjection(prepared, contextOptions, true); err != nil {
				t.Fatalf("explicit legacy source-free prepared document: %v", err)
			}
			if _, err := PreparedSafetySource(prepared, contextOptions); err != nil {
				t.Fatalf("explicit legacy source-free prepared audit: %v", err)
			}
			contextOptions.Book1SourceContract = Book1SourceContract(255)
			out.Reset()
			if err := RenderReaderHTML(&out, doc, contextOptions); err == nil || out.Len() != 0 {
				t.Fatal("unknown source contract accepted")
			}
		})
	}
}

func TestBook1SafetySourceLegacyRejectsInjectedSections(t *testing.T) {
	_, set, _, _ := book1SafetyFixture(t, "", false)
	legacy, err := parentLegacyBook1SafetySource(set.Book1, "en", false)
	if err != nil || !reflect.DeepEqual(legacy, set.Book1) {
		t.Fatal("explicit older source-free model did not remain unchanged")
	}
	for _, change := range []string{"changed", "duplicate"} {
		t.Run(change, func(t *testing.T) {
			model := set.Book1
			model.Sections = append([]Section(nil), model.Sections...)
			section := book1SafetyLegacySection("B1-57", model.RecipeHold)
			if change == "changed" {
				section.Purpose = "Injected content"
			}
			model.Sections = append(model.Sections, section)
			if change == "duplicate" {
				model.Sections = append(model.Sections, section)
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind1, model.Metadata, model); err == nil || out.Len() != 0 {
				t.Fatal("legacy accepted injected source section")
			}
			if _, err := parentLegacyBook1SafetySource(model, "en", false); err == nil {
				t.Fatal("explicit legacy accepted malformed claimed source")
			}
		})
	}
}

func TestBook1SafetySourceDuplicateModuleRejected(t *testing.T) {
	_, _, doc, options := book1SafetyFixture(t, "", false)
	for _, node := range doc.Nodes {
		if node.Module == nil || node.Module.Code != "B1-58" {
			continue
		}
		duplicate := *node.Module
		_, duplicate.Content.Blocks = book1SafetyParts(duplicate.Content)
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &duplicate})
		break
	}
	var out bytes.Buffer
	book1SafetyRequireError(t, validateBook1SafetySource(doc, options), "Book 1 safety module is duplicated")
	book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), "Book 1 safety module is duplicated")
	if out.Len() != 0 {
		t.Fatal("duplicate provider-only module produced bytes")
	}
}

func TestBook1SafetySourceRecordedAllergyStates(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, state := range []struct {
			name                 string
			confirmed, suspected bool
		}{{"none", false, false}, {"confirmed", true, false}, {"suspected", false, true}, {"both", true, true}} {
			t.Run(fmt.Sprintf("%s/held=%t", state.name, held), func(t *testing.T) {
				s, set, _, _ := book1SafetyFixture(t, "", held)
				s.Allergens = nil
				card := &SafetyCard{Rules: []Row{{Label: "Synthetic hazard", Reference: "Synthetic source", Note: "Synthetic safety fixture only."}}}
				if state.confirmed {
					s.Allergens = append(s.Allergens, profile.DeclaredAllergen{Group: "Recorded confirmed food", Status: "confirmed", Source: "parent_reported"})
					card.Confirmed = []string{"Recorded confirmed food"}
				}
				if state.suspected {
					s.Allergens = append(s.Allergens, profile.DeclaredAllergen{Group: "Recorded suspected food", Status: "suspected", Source: "parent_reported"})
					card.Suspected = []string{"Recorded suspected food"}
				}
				set.Book1.Sections = []Section{{BlockID: "B1-018", Title: "Allergy & Safety", Subtitle: "Personal safety page", Purpose: "Make exclusions obvious", TemplateID: "B1-SAFETY-01", Safety: card}}
				if held {
					set = heldSet(s, set)
				}
				n := NativeBindings(s, set)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, book1SafetyReaderOptions(t, &set, n)); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
					if strings.Contains(output, "Recorded confirmed food") != state.confirmed || strings.Contains(output, "Recorded suspected food") != state.suspected {
						t.Errorf("%s: recorded allergy statuses changed", route)
					}
					checkSafetyBlankForms(t, route, output)
				}
			})
		}
	}
}

func TestBook1SafetySourceAudit(t *testing.T) {
	_, _, doc, options := book1SafetyFixture(t, "", false)
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := PreparedSafetySource(prepared, options)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Contract != "current" || audit.Book != 1 || audit.Language != "en" || audit.WordSHA256 != book1SafetyWordSHA || audit.AssetSHA256 != book1SafetyAssetSHA || len(audit.Modules) != 2 || len(audit.Gaps) != 2 {
		t.Fatalf("incomplete audit: %+v", audit)
	}
	for _, module := range audit.Modules {
		if !module.Expected || !module.Bound {
			t.Errorf("missing expected binding: %+v", module)
		}
	}
	for _, node := range prepared.Nodes {
		if node.Module != nil && book1SafetyTitle(node.Module.Code) != "" {
			_, node.Module.Content.Blocks = book1SafetyParts(node.Module.Content)
		}
	}
	if audit, err := PreparedSafetySource(prepared, options); err == nil || !reflect.DeepEqual(audit, SafetySourceAudit{}) {
		t.Fatal("missing required source received a success audit")
	}
	options.Book1SourceContract = Book1SourceLegacyUnbound
	audit, err = PreparedSafetySource(prepared, options)
	if err != nil || audit.Contract != "legacy_unbound" || len(audit.Modules) != 2 || len(audit.Gaps) != 0 {
		t.Fatalf("legacy audit: %+v, %v", audit, err)
	}
	for _, module := range audit.Modules {
		if module.Expected || module.Bound {
			t.Errorf("legacy source was invented: %+v", module)
		}
	}
}

func TestBook1SafetySourceProviderAndMasterDrift(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-57", "B1-58"} {
			for _, change := range []string{"insert", "alter", "remove", "duplicate"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, change), func(t *testing.T) {
					s, set, _, _ := book1SafetyFixture(t, "", held)
					n := NativeBindings(s, set)
					request := n.Books[0]
					module := request.Modules[code]
					switch change {
					case "insert":
						module.Blocks = append([]bookdocx.Block{nativeText("Inserted unsupported instruction.")}, module.Blocks...)
					case "alter":
						module.Blocks[0] = nativeText("Altered provider guidance.")
					case "remove":
						module.Blocks = module.Blocks[1:]
					case "duplicate":
						module.Blocks = append([]bookdocx.Block{module.Blocks[0]}, module.Blocks...)
					}
					request.Modules[code] = module
					options := book1SafetyReaderOptions(t, &set, n)
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					const expected = "Book 1 safety provider content or master title changed"
					book1SafetyRequireError(t, validateBook1SafetySource(doc, options), expected)
					book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), expected)
					if out.Len() != 0 {
						t.Fatal("changed provider content produced HTML bytes")
					}
					result, err := RenderReader(context.Background(), request, options)
					book1SafetyRequireError(t, err, expected)
					book1SafetyRequireEmptyResult(t, result)
				})
			}
		}
		for _, change := range []string{"title", "master", "version", "prepared provider", "prepared title"} {
			t.Run(fmt.Sprintf("held=%t/%s", held, change), func(t *testing.T) {
				_, _, doc, options := book1SafetyFixture(t, "", held)
				if strings.HasPrefix(change, "prepared ") {
					var err error
					doc, err = PrepareParentReader(doc, options)
					if err != nil {
						t.Fatal(err)
					}
				}
				switch change {
				case "master":
					doc.TemplateSHA256 = "changed"
				case "version":
					doc.Version = "changed"
				default:
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == "B1-58" {
							if change == "prepared provider" {
								node.Module.Content.Blocks = append([]bookdocx.Block{nativeText("Inserted unsupported instruction.")}, node.Module.Content.Blocks...)
							} else {
								node.Module.Title[0].Runs[0].Text += " changed"
							}
							break
						}
					}
				}
				if strings.HasPrefix(change, "prepared ") {
					audit, err := PreparedSafetySource(doc, options)
					book1SafetyRequireError(t, err, "Book 1 safety provider content or master title changed")
					if !reflect.DeepEqual(audit, SafetySourceAudit{}) {
						t.Fatal("changed prepared content received a success audit")
					}
				} else {
					var out bytes.Buffer
					expected := "Book 1 safety provider content or master title changed"
					if change == "master" {
						expected = "reader Book 1 source master does not match"
					} else if change == "version" {
						expected = "reader Book 1 source version is unavailable"
					}
					book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), expected)
					if out.Len() != 0 {
						t.Fatal("changed master identity or title produced output bytes")
					}
				}
			})
		}
	}
}

func TestBook1SafetySourceNeighborLabels(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, change := range []string{"unchanged", "changed", "missing"} {
			t.Run(fmt.Sprintf("held=%t/%s", held, change), func(t *testing.T) {
				s, set, _, _ := book1SafetyFixture(t, "", held)
				set.Book1.Sections[0].Prose = append(set.Book1.Sections[0].Prose, "Labels: B1-56 and B2-01.")
				set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "B1-010", Title: "Synthetic neighboring reference", TemplateID: "B1-TRACKER-01", Prose: []string{"Synthetic neighboring guidance for a test only."}})
				n := NativeBindings(s, set)
				options := book1SafetyReaderOptions(t, &set, n)
				request := n.Books[0]
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				baseline, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatalf("canonical prepared safety view: %v", err)
				}
				if _, err := PreparedSafetySource(baseline, options); err != nil {
					t.Fatalf("canonical prepared safety audit: %v", err)
				}
				var baselineHTML bytes.Buffer
				if err := RenderReaderHTML(&baselineHTML, doc, options); err != nil {
					t.Fatalf("canonical safety output: %v", err)
				}
				found := false
				for i, node := range doc.Nodes {
					if node.Module == nil || node.Module.Code != "B1-56" {
						continue
					}
					found = true
					if change == "changed" {
						node.Module.Title[0].Runs[0].Text = "Incorrect neighboring label"
					} else if change == "missing" {
						doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
					}
					break
				}
				if !found {
					t.Fatal("canonical neighboring module missing from fixture")
				}
				var out bytes.Buffer
				err = RenderReaderHTML(&out, doc, options)
				if change == "changed" {
					book1SafetyRequireError(t, err, "unresolved code")
					if out.Len() != 0 {
						t.Fatal("changed neighboring label produced output bytes")
					}
					return
				}
				if err != nil || out.Len() == 0 {
					t.Fatalf("%s neighboring label rejected: %v", change, err)
				}
				if err := validateBook1SafetySource(doc, options); err != nil {
					t.Fatalf("raw safety validation: %v", err)
				}
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatalf("prepared safety view: %v", err)
				}
				if _, err := PreparedSafetySource(prepared, options); err != nil {
					t.Fatalf("prepared safety audit: %v", err)
				}
				safetyModules := func(document bookdocx.ReaderDocument) map[string]bookdocx.ReaderModule {
					modules := map[string]bookdocx.ReaderModule{}
					for _, node := range document.Nodes {
						if node.Module != nil && (node.Module.Code == "B1-57" || node.Module.Code == "B1-58") {
							modules[node.Module.Code] = *node.Module
						}
					}
					return modules
				}
				want, got := safetyModules(baseline), safetyModules(prepared)
				if len(want) != 2 || !reflect.DeepEqual(got, want) {
					t.Fatal("neighboring module changed prepared safety content")
				}
				safetyHTML := func(output string) []string {
					var rendered []string
					for _, node := range compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-safety-source") != "" }) {
						var unit strings.Builder
						if err := html.Render(&unit, node); err != nil {
							t.Fatal(err)
						}
						rendered = append(rendered, unit.String())
					}
					return rendered
				}
				wantHTML, gotHTML := safetyHTML(baselineHTML.String()), safetyHTML(out.String())
				if len(wantHTML) != 2 || !reflect.DeepEqual(gotHTML, wantHTML) {
					t.Fatal("neighboring module changed rendered safety content")
				}
			})
		}
	}
}

func TestBook1SafetySourceContextAlias(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set, _, _ := book1SafetyFixture(t, "", held)
			set.Book1.Sections[0].Prose = append(set.Book1.Sections[0].Prose, "Label: B1-CONTEXT-TEST.")
			set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "B1-CONTEXT-TEST", Title: "Synthetic context label"})
			n := NativeBindings(s, set)
			options := book1SafetyReaderOptions(t, &set, n)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatalf("context alias preparation: %v", err)
			}
			if _, err := PreparedSafetySource(prepared, options); err != nil {
				t.Fatalf("context alias safety audit: %v", err)
			}
			foundLabel := false
			for _, node := range prepared.Nodes {
				if node.Module == nil || node.Module.Code != "B1-58" {
					continue
				}
				for _, block := range node.Module.Content.Blocks {
					if block.Paragraph == nil {
						continue
					}
					for _, run := range block.Paragraph.Runs {
						if strings.Contains(run.Text, "Synthetic context label") {
							foundLabel = true
						}
					}
				}
			}
			if !foundLabel {
				t.Fatal("context-derived label missing from prepared safety content")
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err != nil || !strings.Contains(out.String(), "Synthetic context label") {
				t.Fatalf("context alias output: %v", err)
			}

			withoutContext := set.Book1
			withoutContext.Sections = append([]Section(nil), set.Book1.Sections[:1]...)
			missingOptions := options
			missingOptions.Book1 = &withoutContext
			audit, err := PreparedSafetySource(prepared, missingOptions)
			book1SafetyRequireError(t, err, "unresolved code")
			if !reflect.DeepEqual(audit, SafetySourceAudit{}) {
				t.Fatal("missing context alias received a success audit")
			}
			out.Reset()
			book1SafetyRequireError(t, RenderReaderHTML(&out, doc, missingOptions), "unresolved code")
			if out.Len() != 0 {
				t.Fatal("missing context alias produced HTML bytes")
			}
			result, err := RenderReader(context.Background(), n.Books[0], missingOptions)
			book1SafetyRequireError(t, err, "unresolved code")
			book1SafetyRequireEmptyResult(t, result)
		})
	}
}

func TestBook1SafetySourceTitleStructure(t *testing.T) {
	changes := []string{"extra paragraph", "empty run", "split run", "bold", "italic", "paragraph style", "source slot"}
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-57", "B1-58"} {
			for _, prepared := range []bool{false, true} {
				for _, change := range changes {
					t.Run(fmt.Sprintf("held=%t/%s/prepared=%t/%s", held, code, prepared, change), func(t *testing.T) {
						_, _, doc, options := book1SafetyFixture(t, "", held)
						if prepared {
							var err error
							doc, err = PrepareParentReader(doc, options)
							if err != nil {
								t.Fatal(err)
							}
						}
						if err := validateBook1SafetyProjection(doc, options, prepared); err != nil {
							t.Fatalf("unchanged title rejected: %v", err)
						}
						found := false
						for _, node := range doc.Nodes {
							if node.Module == nil || node.Module.Code != code {
								continue
							}
							found = true
							title := &node.Module.Title
							if len(*title) != 1 || len((*title)[0].Runs) != 1 {
								t.Fatal("pinned title structure changed")
							}
							switch change {
							case "extra paragraph":
								*title = append(*title, bookdocx.ReaderParagraph{})
							case "empty run":
								(*title)[0].Runs = append((*title)[0].Runs, bookdocx.Run{})
							case "split run":
								run := (*title)[0].Runs[0]
								at := len(run.Text) / 2
								(*title)[0].Runs = []bookdocx.Run{{Text: run.Text[:at]}, {Text: run.Text[at:]}}
							case "bold":
								(*title)[0].Runs[0].Bold = true
							case "italic":
								(*title)[0].Runs[0].Italic = true
							case "paragraph style":
								(*title)[0].Style = "changed"
							case "source slot":
								(*title)[0].SourceSlot = "changed"
							}
							break
						}
						if !found {
							t.Fatal("safety title missing")
						}
						if prepared {
							audit, err := PreparedSafetySource(doc, options)
							book1SafetyRequireError(t, err, "Book 1 safety provider content or master title changed")
							if !reflect.DeepEqual(audit, SafetySourceAudit{}) {
								t.Fatal("changed prepared title received a success audit")
							}
						} else {
							var out bytes.Buffer
							const expected = "Book 1 safety provider content or master title changed"
							book1SafetyRequireError(t, validateBook1SafetySource(doc, options), expected)
							book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), expected)
							if out.Len() != 0 {
								t.Fatal("changed title produced HTML bytes")
							}
						}
					})
				}
			}
		}
	}
}

func TestBook1SafetySourceLegacyRejectsClaimedSource(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, change := range []string{"unchanged", "provider injection", "title structure", "partial source", "altered source"} {
			t.Run(fmt.Sprintf("held=%t/%s", held, change), func(t *testing.T) {
				s, set, doc, _ := book1SafetyFixture(t, "", held)
				n := NativeBindings(s, set)
				request := book1SafetyOldRequest(t, n, true)
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
				mutate := func(module *bookdocx.Module) {
					if change == "provider injection" {
						module.Blocks = append([]bookdocx.Block{nativeText("Inserted unsupported instruction.")}, module.Blocks...)
					}
					for i := range module.Blocks {
						if !book1SafetyIsSource(module.Blocks[i]) {
							continue
						}
						if change == "partial source" {
							module.Blocks = append(module.Blocks[:i], module.Blocks[i+1:]...)
						} else if change == "altered source" {
							module.Blocks[i].Paragraph.Runs[0].Text += " changed"
						}
						break
					}
				}
				module := request.Modules["B1-58"]
				mutate(&module)
				request.Modules["B1-58"] = module
				for _, node := range doc.Nodes {
					if node.Module == nil || node.Module.Code != "B1-58" {
						continue
					}
					mutate(&node.Module.Content)
					if change == "title structure" {
						node.Module.Title[0].Runs = append(node.Module.Title[0].Runs, bookdocx.Run{})
					}
					break
				}
				var out bytes.Buffer
				const expected = "Book 1 safety source cannot be claimed under the legacy-unbound contract"
				book1SafetyRequireError(t, validateBook1SafetySource(doc, options), expected)
				book1SafetyRequireError(t, RenderReaderHTML(&out, doc, options), expected)
				if out.Len() != 0 {
					t.Fatal("legacy reader emitted bytes for a claimed safety source")
				}
				result, err := RenderReader(context.Background(), request, options)
				book1SafetyRequireError(t, err, expected)
				book1SafetyRequireEmptyResult(t, result)
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				audit, err := PreparedSafetySource(prepared, options)
				book1SafetyRequireError(t, err, expected)
				if !reflect.DeepEqual(audit, SafetySourceAudit{}) {
					t.Fatal("legacy audit accepted a claimed safety source")
				}
			})
		}
	}
}

func TestBook1SafetySourceFreshAssembly(t *testing.T) {
	if os.Getenv("BOOK1_SAFETY_FRESH_ASSEMBLY") != "1" {
		t.Skip("set BOOK1_SAFETY_FRESH_ASSEMBLY=1 and TEST_DATABASE_URL for fresh assembly verification")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("fresh assembly verification requires TEST_DATABASE_URL")
	}
	pool := testPool(t)
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s := storedProfileAged(36)
			s.DisplayName = "Synthetic safety assembly child"
			s.LanguageID = "en"
			s.RegionCulture = "West Bengal / East India"
			s.DietType = "Vegetarian"
			s.LinkedSwallowingConcern = held
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			set, err := AssembleSet(ctx, pool, s, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if len(set.Book1.Sections) == 0 || len(set.Book2.SafetySOP) == 0 {
				t.Fatal("fresh assembly lacks provider sections or safety records")
			}
			if (set.Book1.RecipeHold != nil) != held {
				t.Fatal("fresh assembly did not preserve the requested hold state")
			}
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatalf("fresh assembly telemetry: %v", err)
			}
			n := NativeBindings(s, set)
			request := n.Books[0]
			doc, err := bookdocx.ReadContent(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			paired := n.PairedReferenceExpectation()
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}
			if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
				t.Fatalf("fresh assembly pair: %v", err)
			}
			if err := validateBook1SafetySource(doc, options); err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := PreparedSafetySource(prepared, options)
			if err != nil || len(audit.Modules) != 2 || !audit.Modules[0].Bound || !audit.Modules[1].Bound {
				t.Fatalf("fresh prepared safety audit: %+v, %v", audit, err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err != nil || out.Len() == 0 {
				t.Fatalf("fresh in-memory safety view: %v", err)
			}
		})
	}
}
