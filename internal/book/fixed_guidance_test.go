package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func fixedGuidanceFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	set.Book1.Metadata.GenerationDate, set.Book2.Metadata.GenerationDate = set.AsOf, set.AsOf
	set.Book1.Letter = letterPage(set.Book1.Child.DisplayName)
	set.Book2.MealSections[0].Recipes[0].Ingredients = []IngredientLine{{Name: "Synthetic ingredient", Quantity: "12.50 g"}}
	set.Book2.MealSections[0].Recipes[0].Serving = "79.6 g"
	set.Book1.Sections = []Section{
		{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Growth record", Growth: []GrowthRow{{MeasuredOn: "2026-11-20", WeightKg: "12.50 kg", ZScores: "Recorded value -1.7", Interpretation: "Recorded observation only.", MeasuredBy: "Recorded clinician"}}},
		{BlockID: "B1-005", TemplateID: "B1-STAGE-01", Title: "Daily feeding reference"},
	}
	return s, set
}

func fixedGuidanceText(t *testing.T, output string) string {
	t.Helper()
	return strings.Join(strings.Fields(readerVisibleText(t, output)), " ")
}

func TestFixedGuidanceNativeAndLegacy(t *testing.T) {
	onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
	for _, tc := range []struct {
		name         string
		condition    *profile.ClinicalCondition
		linked, held bool
	}{
		{name: "general"},
		{name: "explicit no", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "No"}},
		{name: "recorded raw", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}, held: true},
		{name: "expired retained", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}, held: true},
		{name: "linked", linked: true, held: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, set := fixedGuidanceFixture(t)
			s.LinkedSwallowingConcern = tc.linked
			if tc.condition != nil {
				s.Conditions = []profile.ClinicalCondition{*tc.condition}
			}
			before := nativeObjectHash([]any{s, set})
			n := NativeBindings(s, set)
			if tc.held != n.Books[0].Modules["B1-17"].Suppressed {
				t.Fatal("portion suppression differs from recorded hold")
			}
			if tc.held && (len(n.Books[0].Modules["B1-17"].Blocks) != 0 || len(n.Books[0].RecipeReferences) != 0) {
				t.Fatal("held output regained portions or recipe references")
			}
			projected := heldSet(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			docBefore := nativeObjectHash(doc)
			var native, legacy bytes.Buffer
			paired := n.PairedReferenceExpectation()
			if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &projected.Book1, Book2: &projected.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, projected.Book1.Metadata, projected.Book1); err != nil {
				t.Fatal(err)
			}
			for name, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				text := fixedGuidanceText(t, output)
				for _, d := range []int{2, 4, 5, 6, 7, 9, 15, 16, 24, 26, 221, 224, 230, 232, 245, 254, 260} {
					want := fixedGuidanceSource[d].Text
					if d == 24 {
						want = strings.SplitN(want, ". ", 2)[1]
					}
					if !strings.Contains(text, strings.Join(strings.Fields(want), " ")) {
						t.Errorf("%s missing source D%d", name, d)
					}
				}
				for _, value := range []string{"Weight relative to age", "12.50 kg", "Recorded value -1.7", "Recorded observation only.", fixedGuidanceGrowthGap} {
					if !strings.Contains(text, value) {
						t.Errorf("%s lost %q", name, value)
					}
				}
				for _, bad := range []string{"based on your child's consultation", "always available through", "RCP-001", "unique reference codes", "based on the approved nutritional assessment", "As per personalised plan", "Follow any portions", "Approximate percentile", "Severe thinness", "Below −3 SD", "240 ml", "120 ml", "60 ml", "B1-11", "word/document.xml", fixedGuidanceWordSHA} {
					if strings.Contains(text, bad) {
						t.Errorf("%s printed forbidden %q", name, bad)
					}
				}
				if tc.held {
					if !strings.Contains(text, models.SwallowingReviewMessage) {
						t.Errorf("%s lost hold notice", name)
					}
					for _, bad := range []string{fixedGuidanceSource[317].Text, "250 ml", "Recommended portion", "Find in Book 2", "Synthetic reference dish", "BOOK 2: Recipes and Beverages"} {
						if strings.Contains(text, bad) {
							t.Errorf("%s held output printed %q", name, bad)
						}
					}
				} else {
					for _, want := range []string{fixedGuidanceSource[317].Text, fixedGuidanceSource[320].Text, fixedGuidanceSource[327].Text, fixedGuidanceSource[328].Text, fixedGuidanceSource[332].Text, "250 ml", "5 ml", "15 ml", "Varies by capacity", "where suitable", fixedGuidancePortionGap} {
						if !strings.Contains(text, want) {
							t.Errorf("%s missing portion reference %q", name, want)
						}
					}
				}
			}
			if !tc.held {
				if count := strings.Count(native.String(), `id="recipe-link-1"`); count != 1 {
					t.Fatalf("named recipe reference count=%d", count)
				}
				if !strings.Contains(native.String(), "How to use both books") || !strings.Contains(native.String(), "Recipe links") {
					t.Fatal("instructions and reference headings missing")
				}
			}
			if before != nativeObjectHash([]any{s, set}) || docBefore != nativeObjectHash(doc) {
				t.Fatal("rendering mutated source records")
			}
			boundBefore := nativeObjectHash(n.Books)
			n.nativeFixedGuidance(projected)
			if boundBefore != nativeObjectHash(n.Books) {
				t.Fatal("binding duplicated guidance or changed Book 2")
			}
		})
	}
}

func TestFixedGuidanceRejectsSourceDrift(t *testing.T) {
	for _, change := range []string{"text", "table", "source", "role and source", "missing paragraph", "missing module", "wrong module", "duplicate module", "language", "master", "title", "unknown tag"} {
		t.Run(change, func(t *testing.T) {
			s, set := fixedGuidanceFixture(t)
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			if err := validateFixedGuidance(doc, options); err != nil {
				t.Fatalf("positive control: %v", err)
			}
			for i := range doc.Nodes {
				m := doc.Nodes[i].Module
				if m == nil || m.Code != "B1-11" {
					continue
				}
				for j := range m.Content.Blocks {
					b := &m.Content.Blocks[j]
					if !strings.HasPrefix(b.Source, fixedGuidancePrefix) {
						continue
					}
					switch change {
					case "text":
						b.Paragraph.Runs[0].Text += " changed"
					case "source":
						b.Source = "unknown-source"
					case "role and source":
						b.Role, b.Source = "", ""
					case "missing paragraph":
						m.Content.Blocks = append(m.Content.Blocks[:j], m.Content.Blocks[j+1:]...)
					case "unknown tag":
						m.Content.Blocks = append(m.Content.Blocks, bookdocx.Block{Source: "unknown-source", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "unknown"}}}})
					}
					break
				}
				switch change {
				case "table":
					for _, b := range m.Content.Blocks {
						if strings.HasPrefix(b.Source, fixedGuidancePrefix) && b.Table != nil {
							b.Table.Rows[1][1] = "invented value"
							break
						}
					}
				case "missing module":
					doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
				case "wrong module":
					m.Code = "B1-12"
				case "duplicate module":
					doc.Nodes = append(doc.Nodes, doc.Nodes[i])
				case "language":
					doc.Language = "bn"
				case "master":
					doc.TemplateSHA256 = "changed"
				case "title":
					m.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Changed title"}}}}}
				}
				break
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
				t.Fatal("source drift reached output")
			}
		})
	}
}

func TestFixedGuidanceHeldInjectionAndSuppression(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	s.LinkedSwallowingConcern = true
	set = heldSet(s, set)
	for _, injection := range []string{"portion", "recipe blank", "reference", "hold notice"} {
		t.Run(injection, func(t *testing.T) {
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateFixedGuidance(doc, ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}); err != nil {
				t.Fatal(err)
			}
			if injection == "portion" {
				doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-17", Content: bookdocx.Module{Blocks: fixedGuidanceExpected("B1-17")}}})
			}
			if injection == "reference" {
				doc.RecipeReferences = []bookdocx.RecipeReference{{Title: "Unreleased recipe"}}
			}
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-03" {
					continue
				}
				if injection == "recipe blank" {
					node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeTable([]string{"Recipe", "Portion"}, []string{"", ""}))
				}
				if injection == "hold notice" {
					node.Module.Content.Blocks = node.Module.Content.Blocks[1:]
				}
			}
			if err := validateFixedGuidance(doc, ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}); err == nil {
				t.Fatal("held injection accepted")
			}
		})
	}
	n := NativeSet{Books: [2]bookdocx.Request{{Language: "en", Modules: map[string]bookdocx.Module{"B1-17": {Suppressed: true, Gap: "retained suppression"}}}}}
	before := nativeObjectHash(n.Books)
	n.nativeFixedGuidance(Set{})
	if before != nativeObjectHash(n.Books) {
		t.Fatal("explicit suppression reopened")
	}
}

func TestFixedGuidanceRejectsSurroundingInjection(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
			for _, position := range []string{"before", "after", "duplicate"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, position), func(t *testing.T) {
					s, set := fixedGuidanceFixture(t)
					set.Book1.Letter.Body = []string{"Recorded letter text."}
					if held {
						s.LinkedSwallowingConcern = true
						set = heldSet(s, set)
					}
					n := NativeBindings(s, set)
					options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					if err := validateFixedGuidance(doc, options); err != nil {
						t.Fatalf("recorded source positive control: %v", err)
					}
					if position == "duplicate" {
						doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText("unverified extra")}}}})
					} else {
						m := n.Books[0].Modules[code]
						injected := nativeText("unverified extra")
						if position == "before" {
							m.Blocks = append([]bookdocx.Block{injected}, m.Blocks...)
						} else {
							m.Blocks = append(m.Blocks, injected)
						}
						n.Books[0].Modules[code] = m
						result, err := RenderReader(context.Background(), n.Books[0], options)
						if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
							t.Fatal("unverified surrounding block reached reader output")
						}
						if held && code == "B1-17" {
							doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: m}})
						} else {
							doc, err = bookdocx.ReadContent(context.Background(), n.Books[0])
							if err != nil {
								t.Fatal(err)
							}
						}
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
						t.Fatal("unverified surrounding block or duplicate reached HTML")
					}
				})
			}
		}
	}
}

func TestFixedGuidanceRecordedProviderAndGap(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, gap := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%t/gap=%t", held, gap), func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				set.Book1.Letter.Body = []string{"Recorded custom letter."}
				if gap {
					set.Book1.Sections = nil
				}
				if held {
					s.LinkedSwallowingConcern = true
					set = heldSet(s, set)
				}
				n := NativeBindings(s, set)
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err != nil {
					t.Fatal(err)
				}
				visible := fixedGuidanceText(t, out.String())
				if !strings.Contains(visible, "Recorded custom letter.") {
					t.Fatal("recorded letter was lost")
				}
				if !gap && !strings.Contains(visible, "Recorded observation only.") {
					t.Fatal("recorded growth observation was lost")
				}
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := ValidatePreparedFixedGuidance(prepared, options); err != nil {
					t.Fatalf("prepared source positive control: %v", err)
				}
				for _, node := range prepared.Nodes {
					if node.Module != nil && (node.Module.Code == "B1-02" || node.Module.Code == "B1-03" || node.Module.Code == "B1-11" || (!held && node.Module.Code == "B1-17")) {
						if !reflect.DeepEqual(fixedGuidanceParts(node.Module.Content.Blocks), fixedGuidanceExpectedFor(node.Module.Code, held)) {
							t.Fatal("prepared source differs from the verified source")
						}
					}
				}
				for _, mutation := range []string{"title", "provider", "duplicate", "missing", "wrong module"} {
					body, err := json.Marshal(prepared)
					if err != nil {
						t.Fatal(err)
					}
					var changed bookdocx.ReaderDocument
					if err := json.Unmarshal(body, &changed); err != nil {
						t.Fatal(err)
					}
					for i, node := range changed.Nodes {
						if node.Module == nil || node.Module.Code != "B1-11" {
							continue
						}
						switch mutation {
						case "title":
							node.Module.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Changed title"}}}}}
						case "provider":
							node.Module.Content.Blocks = append([]bookdocx.Block{nativeText("Unverified provider text")}, node.Module.Content.Blocks...)
						case "duplicate":
							changed.Nodes = append(changed.Nodes, node)
						case "missing":
							changed.Nodes = append(changed.Nodes[:i], changed.Nodes[i+1:]...)
						case "wrong module":
							node.Module.Code = "B1-12"
						}
						break
					}
					if err := ValidatePreparedFixedGuidance(changed, options); err == nil {
						t.Fatalf("prepared %s change accepted", mutation)
					}
				}
				module := n.Books[0].Modules["B1-11"]
				module.Blocks[0] = nativeText("Altered provider or gap text")
				n.Books[0].Modules["B1-11"] = module
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
					t.Fatal("altered provider or gap reached reader output")
				}
				doc, err = bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				out.Reset()
				if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
					t.Fatal("altered provider or gap reached HTML")
				}
			})
		}
	}
}

func TestFixedGuidanceTitleStructure(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedGuidanceFixture(t)
		if held {
			s.LinkedSwallowingConcern = true
			set = heldSet(s, set)
		}
		n := NativeBindings(s, set)
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
		legacyOptions := options
		legacyOptions.Book1SourceContract = Book1SourceLegacyUnbound
		raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, raw, options); err != nil || out.Len() == 0 {
			t.Fatalf("held=%t raw positive control: %v", held, err)
		}
		out.Reset()
		if err := RenderReaderHTML(&out, raw, legacyOptions); err != nil || out.Len() == 0 {
			t.Fatalf("held=%t bound legacy raw positive control: %v", held, err)
		}
		prepared, err := PrepareParentReader(raw, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidatePreparedFixedGuidance(prepared, options); err != nil {
			t.Fatalf("held=%t prepared positive control: %v", held, err)
		}
		if err := ValidatePreparedFixedGuidance(prepared, legacyOptions); err != nil {
			t.Fatalf("held=%t bound legacy prepared positive control: %v", held, err)
		}
		for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
			if held && code == "B1-17" {
				continue
			}
			for _, mutation := range []string{"empty paragraph", "empty run", "split run", "paragraph style", "bold", "italic", "source slot"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, mutation), func(t *testing.T) {
					for _, stage := range []struct {
						name string
						doc  bookdocx.ReaderDocument
					}{{"raw", raw}, {"prepared", prepared}} {
						body, err := json.Marshal(stage.doc)
						if err != nil {
							t.Fatal(err)
						}
						var changed bookdocx.ReaderDocument
						if err := json.Unmarshal(body, &changed); err != nil {
							t.Fatal(err)
						}
						found := false
						for _, node := range changed.Nodes {
							if node.Module == nil || node.Module.Code != code {
								continue
							}
							found = true
							title := &node.Module.Title
							if len(*title) != 1 || len((*title)[0].Runs) != 1 {
								t.Fatalf("unexpected %s master title structure", stage.name)
							}
							switch mutation {
							case "empty paragraph":
								*title = append(*title, bookdocx.ReaderParagraph{})
							case "empty run":
								(*title)[0].Runs = append((*title)[0].Runs, bookdocx.Run{})
							case "split run":
								text := (*title)[0].Runs[0].Text
								(*title)[0].Runs = []bookdocx.Run{{Text: text[:1]}, {Text: text[1:]}}
							case "paragraph style":
								(*title)[0].Style = "Changed"
							case "bold":
								(*title)[0].Runs[0].Bold = true
							case "italic":
								(*title)[0].Runs[0].Italic = true
							case "source slot":
								(*title)[0].SourceSlot = "changed"
							}
							break
						}
						if !found {
							t.Fatalf("%s target missing", code)
						}
						for _, checkOptions := range []ReaderOptions{options, legacyOptions} {
							if stage.name == "raw" {
								out.Reset()
								err = RenderReaderHTML(&out, changed, checkOptions)
								if err == nil || !strings.Contains(err.Error(), "fixed guidance master title changed") || out.Len() != 0 {
									t.Fatalf("raw title mutation was not rejected before output: %v", err)
								}
							} else if err := ValidatePreparedFixedGuidance(changed, checkOptions); err == nil || !strings.Contains(err.Error(), "prepared fixed guidance master title changed") {
								t.Fatalf("prepared title mutation was not rejected: %v", err)
							}
						}
					}
				})
			}
		}
	}
}

func TestFixedGuidanceRejectsEntryClaims(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedGuidanceFixture(t)
		if held {
			s.LinkedSwallowingConcern = true
			set = heldSet(s, set)
		}
		n := NativeBindings(s, set)
		pair := n.PairedReferenceExpectation()
		current := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
		legacy := current
		legacy.Book1SourceContract = Book1SourceLegacyUnbound
		var olderOutput bytes.Buffer
		older := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
		if err := RenderReaderHTML(&olderOutput, older, legacy); err != nil || olderOutput.Len() == 0 {
			t.Fatalf("source-free older reader control: %v", err)
		}
		raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := PrepareParentReader(raw, current)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidatePreparedFixedGuidanceFromRaw(raw, prepared, legacy); err != nil {
			t.Fatalf("bound legacy raw-to-prepared positive control: %v", err)
		}
		rawWithoutDOCX := raw
		rawWithoutDOCX.DOCX = nil
		for _, options := range []ReaderOptions{current, legacy} {
			if err := ValidatePreparedFixedGuidanceFromRaw(rawWithoutDOCX, prepared, options); err != nil {
				t.Fatalf("byte-free raw audit control: %v", err)
			}
		}
		alteredRaw := rawWithoutDOCX
		alteredRaw.RecipeReferences = append(append([]bookdocx.RecipeReference(nil), raw.RecipeReferences...), bookdocx.RecipeReference{RecipeID: "unexpected"})
		if err := ValidatePreparedFixedGuidanceFromRaw(alteredRaw, prepared, current); err == nil {
			t.Fatal("raw-only paired-reference drift passed the audit")
		}
		foreignRaw, foreignPrepared := raw, prepared
		foreignRaw.Book, foreignPrepared.Book = 2, 2
		if err := validateFixedGuidance(foreignRaw, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("raw source claim accepted in another book: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(foreignPrepared, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("prepared source claim accepted in another book: %v", err)
		}
		oldOtherBook := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}}
		if err := validateFixedGuidance(oldOtherBook, legacy); err != nil {
			t.Fatalf("source-free other book control: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(oldOtherBook, legacy); err != nil {
			t.Fatalf("source-free prepared other book control: %v", err)
		}
		oldOtherBook.Nodes = []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-01", Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}}}}}}}
		if err := validateFixedGuidance(oldOtherBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("wrong-book entry source accepted: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(oldOtherBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("wrong-book prepared entry source accepted: %v", err)
		}
		var wrongBookOutput bytes.Buffer
		if err := RenderReaderHTML(&wrongBookOutput, oldOtherBook, legacy); err == nil || wrongBookOutput.Len() != 0 {
			t.Fatal("wrong-book entry source reached HTML")
		}
		for _, stage := range []struct {
			name string
			doc  bookdocx.ReaderDocument
		}{{"raw", raw}, {"prepared", prepared}} {
			for _, moved := range []bool{false, true} {
				for _, target := range []string{"B1-11", "B1-12"} {
					t.Run(fmt.Sprintf("held=%t/%s/moved=%t/%s", held, stage.name, moved, target), func(t *testing.T) {
						body, err := json.Marshal(stage.doc)
						if err != nil {
							t.Fatal(err)
						}
						var changed bookdocx.ReaderDocument
						if err := json.Unmarshal(body, &changed); err != nil {
							t.Fatal(err)
						}
						for _, node := range changed.Nodes {
							if node.Module == nil {
								continue
							}
							if moved {
								var keep []bookdocx.Block
								for _, block := range node.Module.Content.Blocks {
									if len(fixedGuidanceParts([]bookdocx.Block{block})) == 0 {
										keep = append(keep, block)
									}
								}
								node.Module.Content.Blocks = keep
							}
						}
						if moved {
							if stage.name == "raw" {
								err = validateFixedGuidance(changed, legacy)
							} else {
								err = ValidatePreparedFixedGuidance(changed, legacy)
							}
							if err != nil {
								t.Fatalf("source-free older positive control: %v", err)
							}
							if stage.name == "prepared" {
								if err := ValidatePreparedFixedGuidanceFromRaw(raw, changed, legacy); err == nil || !strings.Contains(err.Error(), "lost its verified source binding") {
									t.Fatalf("stripped prepared legacy source accepted: %v", err)
								}
								wrongBook := changed
								wrongBook.Book = 2
								if err := ValidatePreparedFixedGuidanceFromRaw(raw, wrongBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
									t.Fatalf("stripped prepared source changed books: %v", err)
								}
							} else if err := ValidatePreparedFixedGuidanceFromRaw(changed, changed, legacy); err != nil {
								t.Fatalf("source-free raw-to-prepared older control: %v", err)
							}
						}
						found := false
						for _, node := range changed.Nodes {
							if node.Module != nil && node.Module.Code == target {
								found = true
								node.Module.Content.Entries = append(node.Module.Content.Entries, bookdocx.Entry{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}})
							}
						}
						if !found {
							t.Fatal("entry target missing")
						}
						for _, options := range []ReaderOptions{current, legacy} {
							if stage.name == "raw" {
								err = validateFixedGuidance(changed, options)
								var out bytes.Buffer
								renderErr := RenderReaderHTML(&out, changed, options)
								if renderErr == nil || out.Len() != 0 {
									t.Fatal("entry source reached HTML")
								}
							} else {
								err = ValidatePreparedFixedGuidance(changed, options)
							}
							if err == nil || !strings.Contains(err.Error(), "source cannot appear inside an entry") {
								t.Fatalf("entry source did not reach the intended guard: %v", err)
							}
						}
					})
				}
			}
		}
		module := n.Books[0].Modules["B1-12"]
		module.Gap = ""
		module.Entries = append(module.Entries, bookdocx.Entry{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}})
		n.Books[0].Modules["B1-12"] = module
		result, err := RenderReader(context.Background(), n.Books[0], current)
		if err == nil || !strings.Contains(err.Error(), "source cannot appear inside an entry") || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
			t.Fatal("entry source reached reader output")
		}
	}
}

func TestFixedGuidanceWholeSourceRemoval(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, removed := range []string{"B1-02", "B1-03", "B1-11", "B1-17", "all"} {
			if held && removed == "B1-17" {
				continue
			}
			t.Run(fmt.Sprintf("held=%t/remove=%s", held, removed), func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				if held {
					s.LinkedSwallowingConcern = true
					set = heldSet(s, set)
				}
				n := NativeBindings(s, set)
				request := n.Books[0]
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
				good, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateFixedGuidance(good, options); err != nil {
					t.Fatalf("positive control: %v", err)
				}
				for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
					if removed != "all" && removed != code {
						continue
					}
					m := request.Modules[code]
					if m.Suppressed {
						continue
					}
					var kept []bookdocx.Block
					for _, block := range m.Blocks {
						if !strings.HasPrefix(block.Source, "fixed-guidance/") {
							kept = append(kept, block)
						}
					}
					if len(kept) == 0 {
						kept = []bookdocx.Block{nativeText("Source content removed for test.")}
					}
					m.Blocks = kept
					request.Modules[code] = m
				}
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatalf("test request must be structurally valid: %v", err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
					t.Fatal("missing source reached reader HTML")
				}
				result, err := RenderReader(context.Background(), request, options)
				if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
					t.Fatal("missing source reached reader output")
				}
				if removed == "all" {
					options.Book1SourceContract = Book1SourceLegacyUnbound
					out.Reset()
					if err := RenderReaderHTML(&out, doc, options); err != nil || out.Len() == 0 {
						t.Fatalf("explicit legacy compatibility failed: %v", err)
					}
				}
			})
		}
	}
}

func TestFixedGuidanceRejectsGenerationContextMismatch(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	n := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		options ReaderOptions
	}{
		{"missing context", ReaderOptions{}},
		{"language mismatch", ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "bn"}}, ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"hold mismatch", ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}, RecipeHold: &models.RecipeHold{Message: models.SwallowingReviewMessage}}, ExpectedBook: 1, ExpectedLanguage: "en"}},
		{"unknown contract", ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en", Book1SourceContract: Book1SourceContract(255)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, tc.options); err == nil || out.Len() != 0 {
				t.Fatal("untrusted generation context reached output")
			}
			result, err := RenderReader(context.Background(), n.Books[0], tc.options)
			if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
				t.Fatal("untrusted generation context reached reader output")
			}
		})
	}
	for _, field := range []string{"book", "language"} {
		t.Run("document "+field, func(t *testing.T) {
			spoofed := doc
			if field == "book" {
				spoofed.Book = 2
			} else {
				spoofed.Language = "bn"
			}
			options := ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en"}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, spoofed, options); err == nil || out.Len() != 0 {
				t.Fatal("spoofed document identity reached HTML")
			}
			request := n.Books[0]
			if field == "book" {
				request.Book = 2
			} else {
				request.Language = "bn"
			}
			result, err := RenderReader(context.Background(), request, options)
			if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
				t.Fatal("spoofed request identity reached reader output")
			}
		})
	}
}

func TestFixedGuidanceSourceAndModelIsolation(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	set.Book1.Letter.Body = []string{"A separately recorded letter remains present."}
	before := nativeObjectHash([]any{fixedGuidanceSource, s, set})
	first, second := NativeBindings(s, set), NativeBindings(s, set)
	for _, b := range first.Books[0].Modules["B1-17"].Blocks {
		if b.Table != nil {
			b.Table.Rows[1][1] = "changed"
		}
	}
	if before != nativeObjectHash([]any{fixedGuidanceSource, s, set}) {
		t.Fatal("source or input aliases mutable blocks")
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		if !reflect.DeepEqual(fixedGuidanceParts(second.Books[0].Modules[code].Blocks), fixedGuidanceExpected(code)) {
			t.Fatal("separate binding mutated")
		}
	}
	for _, model := range []any{set.Book1, &set.Book1} {
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, model); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), set.Book1.Letter.Body[0]) {
			t.Fatal("recorded letter lost")
		}
	}
	if !reflect.DeepEqual(fixedGuidanceSource[319].Rows[3:6], [][]string{{"1 measuring cup", "240 ml"}, {"½ measuring cup", "120 ml"}, {"¼ measuring cup", "60 ml"}}) {
		t.Fatal("raw cup source changed")
	}
	for _, block := range fixedGuidanceExpected("B1-17") {
		if block.Table == nil || !strings.Contains(block.Source, "/D319/") {
			continue
		}
		want := [][]string{{"Measurement", "Approximate equivalent"}, {"1 teaspoon", "5 ml"}, {"1 tablespoon", "15 ml"}, {"1 small bowl (katori)", "Varies by size"}, {"1 glass", "Varies by capacity"}}
		if !reflect.DeepEqual(block.Table.Rows, want) {
			t.Fatal("household source table changed beyond withholding all three cup rows")
		}
	}
	if set.Book2.MealSections[0].Recipes[0].Ingredients[0].Quantity != "12.50 g" || set.Book2.MealSections[0].Recipes[0].Serving != "79.6 g" {
		t.Fatal("recipe amounts changed")
	}
	if before != nativeObjectHash([]any{fixedGuidanceSource, s, set}) {
		t.Fatal("legacy rendering mutated records")
	}
}

func TestFixedGuidanceLocaleAndLegacyTagControls(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		s, set := fixedGuidanceFixture(t)
		set.Book1.Metadata.Language = language
		n := NativeBindings(s, set)
		for _, module := range n.Books[0].Modules {
			if len(fixedGuidanceParts(module.Blocks)) != 0 {
				t.Fatal("invented source translation")
			}
		}
		if !strings.Contains(strings.Join(n.Omissions[0], " "), "English source only") {
			t.Fatal("missing locale gap")
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		options := ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: language}
		var output bytes.Buffer
		if err := RenderReaderHTML(&output, doc, options); err == nil || output.Len() != 0 {
			t.Fatal("unavailable language reached reader HTML")
		}
		result, err := RenderReader(context.Background(), n.Books[0], options)
		if err == nil || len(result.HTML) != 0 || len(result.DOCX) != 0 || len(result.PDF) != 0 {
			t.Fatal("unavailable language reached reader output")
		}
		output.Reset()
		if err := RenderHTML(&output, Kind1, set.Book1.Metadata, set.Book1); err == nil || output.Len() != 0 {
			t.Fatal("unavailable language reached legacy output")
		}
		legacy, err := parentLegacyFixedGuidance(set.Book1, language, false)
		if err != nil || !reflect.DeepEqual(legacy, set.Book1) {
			t.Fatal("explicit older legacy context changed its source-free model")
		}
	}
	s, set := fixedGuidanceFixture(t)
	_ = s
	for _, section := range []Section{{BlockID: "B1-FIXED-11"}, {BlockID: "unknown", TemplateID: fixedGuidanceTemplate}} {
		set.Book1.Sections = []Section{section}
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
			t.Fatal("untrusted legacy source tag accepted")
		}
	}
	for _, section := range []Section{{BlockID: "B1-FIXED-99", TemplateID: fixedGuidanceTemplate}, {BlockID: "B1-FIXED-17", TemplateID: fixedGuidanceTemplate, RecipeHold: &models.RecipeHold{Message: models.SwallowingReviewMessage}}} {
		if _, err := fixedGuidanceLegacyBlocks(section); err == nil {
			t.Fatal("unknown or held template bound")
		}
	}
}

func TestFixedGuidanceNativeProvenance(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	n := NativeBindings(s, set)
	for _, expected := range []string{"D238-241/T9", "D257-259/T11/T12", "T16 cup entries are withheld", "D329-331/T18"} {
		if !strings.Contains(strings.Join(n.Omissions[0], "\n"), expected) {
			t.Fatalf("source decision missing from operator omissions: %s", expected)
		}
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		for i, block := range n.Books[0].Modules[code].Blocks {
			if !strings.HasPrefix(block.Source, fixedGuidancePrefix) {
				continue
			}
			for _, cell := range nativeBlockCells([]bookdocx.Block{block}, nativeModulePath(1, code)) {
				path := strings.Replace(cell.Path, "/Blocks/0/", fmt.Sprintf("/Blocks/%d/", i), 1)
				owner := n.fallback.Bindings[path].Owner
				if strings.HasPrefix(block.Source, fixedGuidancePrefix+"display/") {
					if owner.Source != "presentation/book1-fixed-guidance" || owner.Revision != fixedGuidanceAssetSHA || owner.ArchiveSHA256 != "" || owner.MemberSHA256 != "" {
						t.Fatalf("display decision has incorrect source ownership at %s", path)
					}
				} else if owner.Source != "supplied-word/"+code || owner.ArchiveSHA256 != fixedGuidanceArchiveSHA || owner.MemberSHA256 != fixedGuidanceWordSHA {
					t.Fatalf("Word source ownership missing at %s", path)
				}
				if owner.EnglishSHA256 != nativeHash(*cell.Value) {
					t.Fatalf("source ownership missing at %s", path)
				}
			}
		}
	}
	data, err := json.Marshal(n.Books[0])
	if err != nil || !bytes.Contains(data, []byte(fixedGuidanceWordSHA)) {
		t.Fatal("source identity not serialized")
	}
}
