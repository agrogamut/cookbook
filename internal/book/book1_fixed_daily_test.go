package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func fixedDailyFixture(t *testing.T, age int, held bool) (profile.Stored, Set) {
	t.Helper()
	s, set := responsiveFixture(t)
	s.DateOfBirth = set.AsOf.AddDate(0, -age, 0)
	set.Book1.Child.AgeMonths = age
	set.Book1.Child.AgeLabel = ageLabel(age)
	if held {
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	}
	set.Book1.Sections = []Section{
		{BlockID: "B1-014", Title: "Development by Age", TemplateID: "B1-DEV-01"},
		{BlockID: "B1-029", Title: "Physical Activity & Outdoor Play", TemplateID: "B1-DAILY-01", Prose: []string{"Age- and ability-appropriate active movement/play; medical restrictions override"}},
		{BlockID: "B1-028", Title: "Screen & Digital Habits", TemplateID: "B1-DAILY-01", Prose: []string{"Synthetic screen guidance for a test only."}},
	}
	set = heldSet(s, set)
	if held {
		hold := set.Book1.RecipeHold
		set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	} else {
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	}
	return s, set
}

func fixedDailyOptions(set Set, n NativeSet) ReaderOptions {
	paired := n.PairedReferenceExpectation()
	return ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}
}

func TestBook1FixedDailyFixturePair(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedDailyFixture(t, 36, held)
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
			t.Fatalf("held=%t fixture telemetry rejected: %v", held, err)
		}
		n := NativeBindings(s, set)
		options := fixedDailyOptions(set, n)
		want := "none_selected"
		if held {
			want = "held"
		}
		if options.PairedReferences.State != want {
			t.Fatalf("held=%t paired outcome = %q, want %q", held, options.PairedReferences.State, want)
		}
		if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
			t.Fatalf("held=%t paired references rejected: %v", held, err)
		}
	}
}

func TestBook1FixedDailyBindings(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, age := range []int{0, 11, 12, 23, 24, 35, 36, 59, 60, 203, 204, 215, 216, 228} {
			t.Run(fmt.Sprintf("age%d/held%t", age, held), func(t *testing.T) {
				s, set := fixedDailyFixture(t, age, held)
				before := nativeObjectHash([]any{s, set, book1FixedDailySource})
				n := NativeBindings(s, set)
				for _, code := range book1FixedDailyCodes {
					source, provider := book1FixedDailyParts(n.Books[0].Modules[code])
					if !reflect.DeepEqual(source, book1FixedDailyBlocks(code)) {
						t.Fatalf("age/hold changed fixed source in %s", code)
					}
					id := map[string]string{"B1-31": "B1-014", "B1-34": "B1-029", "B1-35": "B1-029", "B1-36": "B1-028"}[code]
					for _, section := range set.Book1.Sections {
						if section.BlockID == id && !reflect.DeepEqual(provider, nativeSection(section)) {
							t.Fatalf("provider content changed in %s", code)
						}
					}
					for i, b := range source {
						if b.Paragraph == nil {
							continue
						}
						path := fmt.Sprintf("/Books/0/Modules/%s/Blocks/%d/Paragraph/Runs/0/Text", code, len(provider)+i)
						owner := n.fallback.Bindings[path].Owner
						if owner.ArchiveSHA256 != book1FixedDailyArchiveSHA || owner.MemberSHA256 != book1FixedDailyWordSHA || !strings.Contains(owner.Field, b.Source) {
							t.Fatal("fixed source owner lost")
						}
					}
				}
				if (n.recipeHold != nil) != held || (n.Books[0].Modules["B1-17"].Suppressed != held) {
					t.Fatal("source forms changed recipe hold")
				}
				bindings := nativeObjectHash(n.Books)
				n.nativeFixedDailyGuidance()
				if bindings != nativeObjectHash(n.Books) || before != nativeObjectHash([]any{s, set, book1FixedDailySource}) {
					t.Fatal("binding duplicated source or mutated input")
				}
			})
		}
	}
}

func TestBook1FixedDailySelectionAndGaps(t *testing.T) {
	s, set := pairReferenceFixture(t)
	n := NativeBindings(s, set)
	if len(n.Books[0].RecipeReferences) != 1 {
		t.Fatal("paired selection positive control missing")
	}
	before := nativeObjectHash([]any{n.Books[1], n.Books[0].RecipeReferences})
	n.nativeFixedDailyGuidance()
	if before != nativeObjectHash([]any{n.Books[1], n.Books[0].RecipeReferences}) {
		t.Fatal("fixed guidance changed paired selection")
	}
	for _, code := range book1FixedDailyCodes {
		source, provider := book1FixedDailyParts(n.Books[0].Modules[code])
		if len(source) == 0 || len(provider) != 1 || provider[0].Paragraph == nil || !strings.Contains(provider[0].Paragraph.Runs[0].Text, "No applicable provider content") {
			t.Fatal("general source erased missing provider content gap")
		}
	}
	projected, err := parentLegacyFixedDaily(set.Book1, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.(Book1).Sections) != 4 || len(set.Book1.Sections) != 0 {
		t.Fatal("missing legacy anchors lost general source or mutated input")
	}
}

func TestBook1FixedDailyFormsAndRendering(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedDailyFixture(t, 36, held)
		set = heldSet(s, set)
		before := nativeObjectHash(set)
		n := NativeBindings(s, set)
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var native, legacy bytes.Buffer
		if err := RenderReaderHTML(&native, doc, fixedDailyOptions(set, n)); err != nil {
			t.Fatal(err)
		}
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
			t.Fatal(err)
		}
		for name, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
			t.Run(fmt.Sprintf("%s/held%t", name, held), func(t *testing.T) {
				for _, section := range set.Book1.Sections {
					for _, paragraph := range section.Prose {
						if !strings.Contains(compactNodeText(parseParentHTML(t, output)), paragraph) {
							t.Fatal("daily guidance lost its retained source prose")
						}
					}
				}
				for _, code := range book1FixedDailyCodes {
					var module []*html.Node
					if name == "native" {
						module = compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-module") == code })
					} else {
						module = compactHTMLNodes(t, output, func(n *html.Node) bool { return compactAttr(n, "data-fixed-daily") == "fixed-daily/"+code })
					}
					if len(module) != 1 {
						t.Fatalf("%s module count %d", code, len(module))
					}
					var inner bytes.Buffer
					if err := html.Render(&inner, module[0]); err != nil {
						t.Fatal(err)
					}
					text := compactNodeText(module[0])
					for _, b := range book1FixedDailyBlocks(code) {
						if b.Paragraph != nil && !strings.Contains(text, b.Paragraph.Runs[0].Text) {
							t.Fatalf("%s lost source paragraph %s", code, b.Source)
						}
						if b.Table == nil {
							continue
						}
						matched := 0
						for _, table := range compactHTMLNodes(t, inner.String(), func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "table" }) {
							rows := fixedDailyHTMLRows(table)
							if len(rows) > 0 && len(rows[0]) == 1 {
								rows = rows[1:]
							}
							if !reflect.DeepEqual(rows, b.Table.Rows) {
								continue
							}
							matched++
							var cells, blanks int
							var visit func(*html.Node)
							visit = func(n *html.Node) {
								if n.Type == html.ElementNode && n.Data == "td" && compactNodeText(n) == "" {
									cells++
									for child := n.FirstChild; child != nil; child = child.NextSibling {
										if child.Type == html.ElementNode && child.Data == "span" && compactClass(child, "write-line") {
											blanks++
										}
									}
								}
								for c := n.FirstChild; c != nil; c = c.NextSibling {
									visit(c)
								}
							}
							visit(table)
							if cells != blanks {
								t.Fatal("empty source cell lacks a writing field")
							}
						}
						if matched != 1 {
							t.Fatalf("table %s exact matches %d", b.Source, matched)
						}
					}
				}
				if held && !strings.Contains(compactNodeText(parseParentHTML(t, output)), models.SwallowingReviewMessage) {
					t.Fatal("held output lost its warning")
				}
			})
		}
		if nativeObjectHash(set) != before {
			t.Fatal("renderer mutated assembled source")
		}
	}
}

func TestBook1FixedDailyRejectsDrift(t *testing.T) {
	for _, code := range book1FixedDailyCodes {
		for _, mutation := range []string{"text", "identity", "blank", "rows", "missing", "all-source", "false-gap", "duplicate", "role", "unknown", "module", "book", "language", "entry"} {
			t.Run(code+"/"+mutation, func(t *testing.T) {
				s, set := fixedDailyFixture(t, 36, false)
				n := NativeBindings(s, set)
				m := n.Books[0].Modules[code]
				source, provider := book1FixedDailyParts(m)
				m.Blocks = append(provider, source...)
				first := len(provider)
				switch mutation {
				case "text":
					m.Blocks[first+1].Paragraph.Runs[0].Text += " changed"
				case "identity":
					m.Blocks[first+1].Source += "changed"
				case "blank", "rows":
					for _, b := range m.Blocks[first:] {
						if b.Table != nil && b.Table.Writable {
							if mutation == "blank" {
								b.Table.Rows[1][1] = "recorded"
							} else {
								b.Table.Rows = b.Table.Rows[:len(b.Table.Rows)-1]
							}
							break
						}
					}
				case "missing":
					m.Blocks = append(m.Blocks[:first], m.Blocks[first+1:]...)
				case "all-source":
					m.Blocks = nativeSection(set.Book1.Sections[map[string]int{"B1-31": 0, "B1-34": 1, "B1-35": 1, "B1-36": 2}[code]])
				case "false-gap":
					m.Blocks = nil
					m.Gap = book1FixedDailyLanguageGap
				case "duplicate":
					m.Blocks = append(m.Blocks, m.Blocks[first])
				case "role":
					m.Blocks[first].Paragraph.Runs[0].Bold = !m.Blocks[first].Paragraph.Runs[0].Bold
				case "unknown":
					m.Blocks[first+1].Source = "unknown-source"
				case "entry":
					m.Entries = []bookdocx.Entry{{ID: "unexpected", Blocks: m.Blocks}}
				}
				request := n.Books[0]
				request.Modules[code] = m
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				if mutation == "module" {
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == code {
							node.Module.Code = "B1-12"
						}
					}
				} else if mutation == "book" {
					doc.Book = 2
				} else if mutation == "language" {
					doc.Language = "bn"
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, fixedDailyOptions(set, n)); err == nil || out.Len() != 0 {
					t.Fatal("changed source reached HTML output")
				}
				if mutation != "module" && mutation != "book" && mutation != "language" {
					result, err := RenderReader(context.Background(), request, fixedDailyOptions(set, n))
					if err == nil || len(result.PDF) != 0 || !strings.Contains(err.Error(), "fixed daily") {
						t.Fatalf("changed source reached PDF path: %v", err)
					}
				}
			})
		}
	}
}

func TestBook1FixedDailyProviderIntegrity(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range book1FixedDailyCodes {
			for _, mutation := range []string{"append-text", "prepend-text", "change-provider", "remove-provider", "append-table", "reorder"} {
				t.Run(fmt.Sprintf("held%t/%s/%s", held, code, mutation), func(t *testing.T) {
					s, set := fixedDailyFixture(t, 36, held)
					set.Book1.Sections = append(set.Book1.Sections,
						Section{BlockID: "B1-030", Title: "Fixture section", Prose: []string{"Recorded provider fixture"}},
						Section{BlockID: "B1-CONNECT-01", Title: "Fixture connection", Prose: []string{"Existing fixture text"}})
					set = heldSet(s, set)
					n := NativeBindings(s, set)
					request := n.Books[0]
					m := request.Modules[code]
					source, provider := book1FixedDailyParts(m)
					if !reflect.DeepEqual(provider, book1FixedDailyProviderBlocks(code, set.Book1)) {
						t.Fatal("legitimate provider projection differs")
					}
					if mutation == "append-text" {
						valid, err := bookdocx.ReadContent(context.Background(), request)
						if err != nil {
							t.Fatal(err)
						}
						var out bytes.Buffer
						if err := RenderReaderHTML(&out, valid, fixedDailyOptions(set, n)); err != nil || out.Len() == 0 {
							t.Fatalf("legitimate provider projection rejected: %v", err)
						}
					}
					switch mutation {
					case "append-text":
						m.Blocks = append(m.Blocks, nativeText("Untrusted fixture text"))
					case "prepend-text":
						m.Blocks = append([]bookdocx.Block{nativeText("Untrusted fixture text")}, m.Blocks...)
					case "change-provider":
						m.Blocks[0] = nativeText("Changed provider fixture")
					case "remove-provider":
						m.Blocks = source
					case "append-table":
						m.Blocks = append(m.Blocks, nativeTable([]string{"Untrusted fixture cell"}))
					case "reorder":
						m.Blocks = append(append([]bookdocx.Block{}, source...), provider...)
					}
					request.Modules[code] = m
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, fixedDailyOptions(set, n)); err == nil || out.Len() != 0 {
						t.Fatal("altered provider projection reached HTML")
					}
					result, err := RenderReader(context.Background(), request, fixedDailyOptions(set, n))
					if err == nil || len(result.PDF) != 0 || len(result.HTML) != 0 || !strings.Contains(err.Error(), "fixed daily") {
						t.Fatalf("altered provider projection reached Reader output: %v", err)
					}
				})
			}
		}
	}
}

func TestBook1FixedDailyDuplicateDestination(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range book1FixedDailyCodes {
			for _, before := range []bool{false, true} {
				t.Run(fmt.Sprintf("held%t/%s/before%t", held, code, before), func(t *testing.T) {
					s, set := fixedDailyFixture(t, 36, held)
					set = heldSet(s, set)
					n := NativeBindings(s, set)
					request := n.Books[0]
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					duplicate := bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Gap: "Untrusted fixture gap"}}}
					if before {
						doc.Nodes = append([]bookdocx.ReaderNode{duplicate}, doc.Nodes...)
					} else {
						doc.Nodes = append(doc.Nodes, duplicate)
					}
					for _, legacy := range []bool{false, true} {
						options := fixedDailyOptions(set, n)
						if legacy {
							options.Book1SourceContract = Book1SourceLegacyUnbound
						}
						var out bytes.Buffer
						if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
							t.Fatalf("duplicate destination reached HTML, legacy=%t", legacy)
						}
					}
				})
			}
		}
	}
}

func TestBook1FixedDailyMissingPrimaryWithAdditionalSections(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("held%t/reverse%t", held, reverse), func(t *testing.T) {
				s, set := fixedDailyFixture(t, 36, held)
				set.Book1.Sections = []Section{
					{BlockID: "B1-030", Title: "Fixture first", Prose: []string{"First provider fixture"}},
					{BlockID: "B1-CONNECT-01", Title: "Fixture second", Prose: []string{"Second provider fixture"}},
				}
				if reverse {
					set.Book1.Sections[0], set.Book1.Sections[1] = set.Book1.Sections[1], set.Book1.Sections[0]
				}
				set = heldSet(s, set)
				n := NativeBindings(s, set)
				module := n.Books[0].Modules["B1-35"]
				_, provider := book1FixedDailyParts(module)
				expected := []bookdocx.Block{nativeGapBlock("B1-35", "No applicable provider content was assembled from B1-029 for this child's recorded age and profile.")}
				for _, section := range set.Book1.Sections {
					expected = append(expected, nativeSection(section)...)
				}
				if !reflect.DeepEqual(provider, expected) {
					t.Fatal("missing provider gap or additional section order changed")
				}
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, fixedDailyOptions(set, n)); err != nil || out.Len() == 0 {
					t.Fatalf("legitimate source gap and additional sections rejected: %v", err)
				}
			})
		}
	}
}

func TestBook1FixedDailyPinnedTitleAndPrepared(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range book1FixedDailyCodes {
			t.Run(fmt.Sprintf("held%t/%s", held, code), func(t *testing.T) {
				s, set := fixedDailyFixture(t, 36, held)
				set = heldSet(s, set)
				n := NativeBindings(s, set)
				request := n.Books[0]
				for _, mutation := range []string{"text", "style", "extra"} {
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					for _, node := range doc.Nodes {
						if node.Module == nil || node.Module.Code != code {
							continue
						}
						switch mutation {
						case "text":
							node.Module.Title[0].Runs[0].Text += " changed"
						case "style":
							node.Module.Title[0].Style += "changed"
						case "extra":
							node.Module.Title = append(node.Module.Title, bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "untrusted title"}}}})
						}
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, fixedDailyOptions(set, n)); err == nil || out.Len() != 0 {
						t.Fatalf("changed raw title reached HTML: %s", mutation)
					}
				}
				for _, mutation := range []string{"none", "title", "provider", "source", "missing", "duplicate"} {
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					prepared, err := PrepareParentReader(doc, fixedDailyOptions(set, n))
					if err != nil {
						t.Fatal(err)
					}
					for i := range prepared.Nodes {
						m := prepared.Nodes[i].Module
						if m == nil || m.Code != code {
							continue
						}
						switch mutation {
						case "title":
							m.Title[0].Runs[0].Text += " changed"
						case "provider":
							m.Content.Blocks = append(m.Content.Blocks, nativeText("Untrusted prepared text"))
						case "source":
							for j := range m.Content.Blocks {
								if strings.HasPrefix(m.Content.Blocks[j].Source, book1FixedDailyPrefix) {
									m.Content.Blocks[j].Source += "changed"
									break
								}
							}
						case "missing":
							prepared.Nodes[i].Module = nil
						case "duplicate":
							prepared.Nodes = append(prepared.Nodes, bookdocx.ReaderNode{Module: m})
						}
						break
					}
					err = validateBook1FixedDailyPrepared(prepared, fixedDailyOptions(set, n), true)
					if (mutation == "none") != (err == nil) {
						t.Fatalf("prepared mutation %s: %v", mutation, err)
					}
				}
			})
		}
	}
}

func TestBook1FixedDailyRejectsCompleteRemoval(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedDailyFixture(t, 36, held)
		n := NativeBindings(s, set)
		request := n.Books[0]
		for _, code := range book1FixedDailyCodes {
			module := request.Modules[code]
			_, module.Blocks = book1FixedDailyParts(module)
			request.Modules[code] = module
		}
		doc, err := bookdocx.ReadContent(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateBook1FixedDailySource(doc, fixedDailyOptions(set, n)); err == nil || !strings.Contains(err.Error(), "fixed daily") {
			t.Fatalf("held=%t daily guard accepted complete source removal: %v", held, err)
		}
		for _, mutation := range []string{"none", "book", "language"} {
			changed := doc
			switch mutation {
			case "book":
				changed.Book = 2
			case "language":
				changed.Language = "bn"
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, changed, fixedDailyOptions(set, n)); err == nil || out.Len() != 0 {
				t.Fatalf("held=%t identity=%s allowed complete source removal", held, mutation)
			}
		}
		result, err := RenderReader(context.Background(), request, fixedDailyOptions(set, n))
		if err == nil || len(result.PDF) != 0 || len(result.HTML) != 0 {
			t.Fatalf("held=%t PDF path allowed complete source removal", held)
		}
		for _, mutation := range []string{"book", "language"} {
			changed := request
			if mutation == "book" {
				changed.Book = 2
			} else {
				changed.Language = "bn"
			}
			result, err := RenderReader(context.Background(), changed, fixedDailyOptions(set, n))
			if err == nil || len(result.PDF) != 0 || len(result.HTML) != 0 {
				t.Fatalf("held=%t PDF path allowed identity=%s with removed source", held, mutation)
			}
		}
		legacy := fixedDailyOptions(set, n)
		legacy.Book1SourceContract = Book1SourceLegacyUnbound
		if err := validateBook1FixedDailySource(doc, legacy); err != nil {
			t.Fatalf("held=%t source-free daily projection rejected: %v", held, err)
		}
		prepared, err := PrepareParentReader(doc, legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateBook1FixedDailyPrepared(prepared, legacy, false); err != nil {
			t.Fatalf("held=%t source-free prepared daily projection rejected: %v", held, err)
		}
		paired := n.PairedReferenceExpectation()
		legacy.PairedReferences = &paired
		older := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, older, legacy); err != nil || out.Len() == 0 {
			t.Fatalf("held=%t explicit unbound compatibility failed: %v", held, err)
		}
	}
}

func TestBook1FixedDailyLegacyClaimedSource(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range book1FixedDailyCodes {
			for _, mutation := range []string{"none", "injected-provider", "removed-source", "title", "missing-context", "prepared-injection", "prepared-removal"} {
				t.Run(fmt.Sprintf("held%t/%s/%s", held, code, mutation), func(t *testing.T) {
					s, set := fixedDailyFixture(t, 36, held)
					set = heldSet(s, set)
					n := NativeBindings(s, set)
					request := n.Books[0]
					module := request.Modules[code]
					switch mutation {
					case "injected-provider":
						module.Blocks = append(module.Blocks, nativeText("Untrusted fixture provider text"))
					case "removed-source":
						_, module.Blocks = book1FixedDailyParts(module)
					}
					request.Modules[code] = module
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					if mutation == "title" {
						for _, node := range doc.Nodes {
							if node.Module != nil && node.Module.Code == code {
								node.Module.Title[0].Runs[0].Text += " changed"
							}
						}
					}
					options := fixedDailyOptions(set, n)
					options.Book1SourceContract = Book1SourceLegacyUnbound
					if mutation == "missing-context" {
						options.Book1 = nil
					}
					if strings.HasPrefix(mutation, "prepared-") {
						prepared, err := PrepareParentReader(doc, options)
						if err != nil {
							t.Fatal(err)
						}
						for _, node := range prepared.Nodes {
							if node.Module == nil {
								continue
							}
							if mutation == "prepared-injection" && node.Module.Code == code {
								node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("Untrusted prepared provider text"))
							}
							if mutation == "prepared-removal" {
								_, node.Module.Content.Blocks = book1FixedDailyParts(node.Module.Content)
							}
						}
						if err := validateBook1FixedDailyPrepared(prepared, options, true); err == nil {
							t.Fatal("changed or removed prepared source accepted")
						}
						return
					}
					if mutation == "none" {
						if err := validateBook1FixedDailySource(doc, options); err != nil {
							t.Fatalf("valid claimed raw source rejected: %v", err)
						}
						prepared, err := PrepareParentReader(doc, options)
						if err != nil {
							t.Fatal(err)
						}
						if err := validateBook1FixedDailyPrepared(prepared, options, true); err != nil {
							t.Fatalf("valid claimed prepared source rejected: %v", err)
						}
						return
					}
					if err := validateBook1FixedDailySource(doc, options); err == nil || !strings.Contains(err.Error(), "fixed daily") {
						t.Fatalf("legacy mutation %s accepted by daily guard: %v", mutation, err)
					}
					var out bytes.Buffer
					err = RenderReaderHTML(&out, doc, options)
					if err == nil || out.Len() != 0 {
						t.Fatalf("legacy mutation %s reached HTML: %v", mutation, err)
					}
					if mutation != "title" {
						result, err := RenderReader(context.Background(), request, options)
						if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 {
							t.Fatalf("legacy mutation %s reached Reader output: %v", mutation, err)
						}
					}
				})
			}
		}
	}
}

func TestBook1FixedDailyLegacyProjection(t *testing.T) {
	_, set := fixedDailyFixture(t, 36, false)
	before := nativeObjectHash(set.Book1)
	projected, err := parentLegacyFixedDaily(set.Book1, true)
	if err != nil {
		t.Fatal(err)
	}
	book := projected.(Book1)
	var ids []string
	for _, section := range book.Sections {
		ids = append(ids, section.BlockID)
	}
	want := []string{"B1-014", "fixed-daily/B1-31", "B1-029", "fixed-daily/B1-34", "fixed-daily/B1-35", "B1-028", "fixed-daily/B1-36"}
	if !reflect.DeepEqual(ids, want) || before != nativeObjectHash(set.Book1) {
		t.Fatal("legacy anchors or input changed")
	}
	again, err := parentLegacyFixedDaily(book, true)
	if err != nil || !reflect.DeepEqual(again, projected) {
		t.Fatal("projection is not idempotent")
	}
	old, err := parentLegacyFixedDaily(set.Book1, false)
	if err != nil || !reflect.DeepEqual(old, set.Book1) {
		t.Fatal("explicit legacy mode changed source-free material")
	}
	old, err = parentLegacyFixedDaily(book, false)
	if err != nil || !reflect.DeepEqual(old, book) {
		t.Fatal("explicit legacy mode changed valid bound content")
	}
	for _, mutation := range []string{"title", "record", "unknown", "duplicate", "language"} {
		changed := book
		changed.Sections = append([]Section(nil), book.Sections...)
		switch mutation {
		case "title":
			changed.Sections[1].Title += " changed"
		case "record":
			changed.Sections[1].Rows = []Row{{Label: "Status", Reference: "recorded"}}
		case "unknown":
			changed.Sections[1].BlockID = "fixed-daily/unknown"
		case "duplicate":
			changed.Sections = append(changed.Sections, changed.Sections[1])
		case "language":
			changed.Metadata.Language = "bn"
		}
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, changed.Metadata, changed); err == nil || out.Len() != 0 {
			t.Fatalf("legacy accepted %s drift", mutation)
		}
		if _, err := parentLegacyFixedDaily(changed, false); err == nil {
			t.Fatalf("explicit legacy mode accepted %s drift", mutation)
		}
	}
	for _, language := range []string{"bn", "hi"} {
		s, set := fixedDailyFixture(t, 36, false)
		set.Book1.Metadata.Language = language
		n := NativeBindings(s, set)
		if !strings.Contains(strings.Join(n.Omissions[0], " "), book1FixedDailyLanguageGap) {
			t.Fatal("missing translated-source gap")
		}
		for _, code := range book1FixedDailyCodes {
			if source, _ := book1FixedDailyParts(n.Books[0].Modules[code]); len(source) != 0 {
				t.Fatal("English source inserted into another language")
			}
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		options := fixedDailyOptions(set, n)
		options.ExpectedLanguage = language
		if err := validateBook1FixedDailySource(doc, options); err == nil || !strings.Contains(err.Error(), "fixed daily source gap") {
			t.Fatalf("%s daily source gap not reported: %v", language, err)
		}
		if _, err := parentLegacyFixedDaily(set.Book1, true); err == nil || !strings.Contains(err.Error(), "fixed daily source gap") {
			t.Fatalf("%s legacy daily source gap not reported: %v", language, err)
		}
		var reader, legacy bytes.Buffer
		if err := RenderReaderHTML(&reader, doc, options); err == nil || !strings.Contains(err.Error(), "oral care forms source is unavailable") || reader.Len() != 0 {
			t.Fatalf("%s reader failed to report oral source preflight: %v", language, err)
		}
		result, err := RenderReader(context.Background(), n.Books[0], options)
		if err == nil || !strings.Contains(err.Error(), "oral care forms source is unavailable") || len(result.PDF) != 0 || len(result.HTML) != 0 || len(result.DOCX) != 0 || result.RawDocument != nil || result.PreparedDocument != nil {
			t.Fatalf("%s PDF path failed to report oral source preflight: %v", language, err)
		}
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || !strings.Contains(err.Error(), "fixed observation source") || legacy.Len() != 0 {
			t.Fatalf("%s legacy path failed to report observation source preflight: %v", language, err)
		}
	}
}

func TestBook1FixedDailyOriginalWord(t *testing.T) {
	path := os.Getenv("BOOK_FIXED_DAILY_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("set BOOK_FIXED_DAILY_SOURCE_ARCHIVE to compare the original supplied Word file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != book1FixedDailyArchiveSHA {
		t.Fatal("archive identity changed")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != book1FixedDailyWordSHA {
		t.Fatal("Word identity changed")
	}
	var envelope struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(growthLogZipMember(t, member, "word/document.xml"), &envelope); err != nil {
		t.Fatal(err)
	}
	tables, blanks := 0, 0
	for _, code := range book1FixedDailyCodes {
		for _, source := range book1FixedDailySource[code] {
			e := envelope.Body.Elements[source.D-1]
			if source.T == 0 {
				if e.XMLName.Local != "p" || growthLogXMLText(t, e.XML) != source.Text {
					t.Fatalf("source paragraph drift D%d", source.D)
				}
				continue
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
			for ri, row := range table.Rows {
				var cells []string
				for _, cell := range row.Cells {
					text := growthLogXMLText(t, cell.XML)
					cells = append(cells, text)
					if ri > 0 && text == "" {
						blanks++
					}
				}
				rows = append(rows, cells)
			}
			if !reflect.DeepEqual(rows, source.Rows) {
				t.Fatalf("source table drift D%d T%d", source.D, source.T)
			}
			tables++
		}
	}
	if tables != 13 || blanks != 80 {
		t.Fatalf("tables=%d blank cells=%d", tables, blanks)
	}
	t.Logf("verified original Word: %d tables, %d blank cells", tables, blanks)
}

func TestBook1FixedDailyMilestoneAgeBoundaries(t *testing.T) {
	wb, err := excelize.OpenFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	var milestones []developmentMilestoneRow
	for _, sheet := range wb.GetSheetList() {
		rows, err := wb.GetRows(sheet)
		if err != nil {
			t.Fatal(err)
		}
		for ri, row := range rows {
			if len(row) == 0 || row[0] != "Milestone_ID" {
				continue
			}
			columns := map[string]int{}
			for ci, label := range row {
				columns[label] = ci
			}
			for _, values := range rows[ri+1:] {
				cell := func(key string) string {
					i, ok := columns[key]
					if !ok || i >= len(values) {
						return ""
					}
					return values[i]
				}
				if cell("Milestone_ID") == "" {
					continue
				}
				age, _ := strconv.Atoi(cell("Age_Months"))
				milestones = append(milestones, developmentMilestoneRow{MilestoneID: cell("Milestone_ID"), AgeReference: cell("Age_Reference"), AgeMonths: age, Domain: cell("Domain"), ReferenceMilestone: cell("Reference_Milestone"), ConcernOrRedFlag: cell("Concern_or_Red_Flag")})
			}
		}
	}
	if len(milestones) < 30 {
		t.Fatal("real milestone source control missing")
	}
	for _, age := range []int{0, 1, 2, 11, 12, 23, 24, 35, 36, 59, 60, 203, 204, 215, 216} {
		s, set := fixedDailyFixture(t, age, false)
		rows, _ := milestoneRows(milestones, age)
		set.Book1.Sections[0].Rows = rows
		n := NativeBindings(s, set)
		_, provider := book1FixedDailyParts(n.Books[0].Modules["B1-31"])
		if !reflect.DeepEqual(provider, nativeSection(set.Book1.Sections[0])) {
			t.Fatalf("age %d changed selected milestone rows", age)
		}
		for _, row := range rows {
			found := false
			for _, source := range milestones {
				if source.AgeMonths <= age && row.Label == source.Domain && row.Reference == source.ReferenceMilestone && row.Note == source.AgeReference {
					found = true
				}
			}
			if !found {
				t.Fatalf("age %d acquired unsourced milestone", age)
			}
		}
	}
}

func fixedDailyHTMLRows(table *html.Node) [][]string {
	var rows [][]string
	for group := table.FirstChild; group != nil; group = group.NextSibling {
		if group.Data != "thead" && group.Data != "tbody" {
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

func TestBook1FixedDailyPDF(t *testing.T) {
	dir := os.Getenv("BOOK_FIXED_DAILY_PDF_DIR")
	if dir == "" {
		if os.Getenv("BOOK_FIXED_DAILY_PDF") != "1" {
			t.Skip("set BOOK_FIXED_DAILY_PDF=1 or BOOK_FIXED_DAILY_PDF_DIR for controlled native and legacy print checks")
		}
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	for _, held := range []bool{false, true} {
		s, set := fixedDailyFixture(t, 36, held)
		set = heldSet(s, set)
		n := NativeBindings(s, set)
		request := n.Books[0]
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		result, err := RenderReader(ctx, request, fixedDailyOptions(set, n))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		var legacy bytes.Buffer
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
			t.Fatal(err)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 45*time.Second)
		legacyPDF, err := PrintPDF(ctx, legacy.Bytes(), set.Book1.Metadata)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		for name, pdf := range map[string][]byte{"native": result.PDF, "legacy": legacyPDF} {
			prefix := fmt.Sprintf("%s-held-%t", name, held)
			body := result.HTML
			if name == "legacy" {
				body = legacy.Bytes()
			}
			for ext, content := range map[string][]byte{"pdf": pdf, "html": body} {
				if err := os.WriteFile(filepath.Join(dir, prefix+"."+ext), content, 0600); err != nil {
					t.Fatal(err)
				}
			}
			pages := pageBoxes(t, pdf)
			raw, err := exec.Command("pdftotext", "-raw", filepath.Join(dir, prefix+".pdf"), "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			compact := func(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), "")) }
			text := compact(string(raw))
			for _, code := range book1FixedDailyCodes {
				for _, source := range book1FixedDailyBlocks(code) {
					if source.Paragraph != nil && !strings.Contains(text, compact(source.Paragraph.Runs[0].Text)) {
						t.Errorf("%s lost printed paragraph %s", prefix, source.Source)
					}
					if source.Source == book1FixedDailyPrefix+"D704" {
						reminder := compact(source.Paragraph.Runs[0].Text)
						if count := strings.Count(text, reminder); count != 1 {
							t.Errorf("%s printed closing screen reminder %d times, want 1", prefix, count)
						}
						wholePages := 0
						for _, page := range strings.Split(string(raw), "\f") {
							wholePages += strings.Count(compact(page), reminder)
						}
						if wholePages != 1 {
							t.Errorf("%s closing screen reminder is not complete on one page", prefix)
						}
					}
					if source.Table != nil {
						for _, row := range source.Table.Rows {
							for _, cell := range row {
								if !strings.Contains(text, compact(cell)) {
									t.Errorf("%s lost printed cell %q", prefix, cell)
								}
							}
						}
					}
				}
			}
			t.Logf("FIXED_DAILY_PDF %s pages=%d pdf=%x html=%x", prefix, len(pages), sha256.Sum256(pdf), sha256.Sum256(body))
		}
	}
}
