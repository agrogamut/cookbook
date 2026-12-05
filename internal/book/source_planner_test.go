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
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func plannerBinding(t *testing.T, stored *profile.Stored, set *Set, held bool) (NativeSet, ReaderOptions) {
	t.Helper()
	if held {
		stored.LinkedSwallowingConcern = true
		*set = heldSet(*stored, *set)
		cp, _, err := stored.ToChildProfile(set.AsOf)
		if err != nil || len(cp.Allergens) != 0 || len(cp.ClinicalFlags) != 0 || cp.DietType != "" || !cp.RecordedSwallowingConcern || cp.ClinicalMarker != "" || cp.SpecialCareCondition != "" || cp.RegionCulture != "" || cp.CuisineCode != "" {
			t.Fatalf("held fictional profile does not use the no-database path: %+v %v", cp, err)
		}
		result, err := engine.Run(context.Background(), nil, cp)
		if err != nil {
			t.Fatalf("held fictional selection: %v", err)
		}
		set.Book2.SelectionRuns = []SelectionRun{selectionRun("", result)}
	} else {
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	}
	if err := validateHeldAssembly(*stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("fictional assembly telemetry: %v", err)
	}
	n := NativeBindings(*stored, *set)
	pair := n.PairedReferenceExpectation()
	wantState := "none_selected"
	if held {
		wantState = "held"
	}
	if pair.State != wantState || pair.Reason == "" || len(pair.References) != 0 {
		t.Fatalf("fictional same-binding pair outcome: %+v", pair)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("fictional same-binding pair: %v", err)
	}
	return n, options
}

func plannerFullFixture(t *testing.T, ids []string, held bool) (profile.Stored, *Set, NativeSet, bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	stored, set := responsiveFixture(t)
	set.Book1.PlannerRows = ids
	n, options := plannerBinding(t, &stored, &set, held)
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatalf("read fictional binding: %v", err)
	}
	return stored, &set, n, d, options
}

func plannerModule(t *testing.T, d *bookdocx.ReaderDocument) *bookdocx.ReaderModule {
	t.Helper()
	for _, node := range d.Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			return node.Module
		}
	}
	t.Fatal("fictional document lacks planner module")
	return nil
}

func plannerFixture(t *testing.T, ids []string, held bool) (Book1, bookdocx.ReaderDocument) {
	t.Helper()
	s, set := responsiveFixture(t)
	set.Book1.PlannerRows = ids
	n, _ := plannerBinding(t, &s, &set, held)
	d := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1", TemplateSHA256: parentBook1MasterSHA}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-49", Title: plannerTestTitle(), Content: n.Books[0].Modules["B1-49"]}}}}
	return set.Book1, d
}

func plannerTestTitle() []bookdocx.ReaderParagraph {
	return []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Complete daily planner"}}}}}
}

func plannerHTMLTables(t *testing.T, output string) [][][]string {
	t.Helper()
	var tables [][][]string
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "table" {
			isPlanner := false
			for _, a := range n.Attr {
				if a.Key == "class" && strings.Contains(a.Val, "planner-table") {
					isPlanner = true
				}
			}
			if isPlanner {
				var rows [][]string
				var scan func(*html.Node)
				scan = func(c *html.Node) {
					if c.Type == html.ElementNode && c.Data == "tr" {
						var row []string
						for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
							if cell.Type == html.ElementNode {
								row = append(row, compactNodeText(cell))
							}
						}
						rows = append(rows, row)
						return
					}
					for child := c.FirstChild; child != nil; child = child.NextSibling {
						scan(child)
					}
				}
				scan(n)
				tables = append(tables, rows)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(parseParentHTML(t, output))
	return tables
}

func plannerVisibleText(t *testing.T, output string) string {
	t.Helper()
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "style" || n.Data == "script") {
			return
		}
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(parseParentHTML(t, output))
	return strings.Join(strings.Fields(text.String()), " ")
}

func TestPlannerSelectedRowsNativeLegacyAndHold(t *testing.T) {
	ids := []string{"wf61e882-t86-r3", "wf61e882-t81-r5", "wf61e882-t82-r2", "wf61e882-t81-r4"}
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			_, set, _, d, options := plannerFullFixture(t, ids, held)
			b := &set.Book1
			before, _ := json.Marshal(b)
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, d, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, b.Metadata, *b); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{native.String(), legacy.String()} {
				tables := plannerHTMLTables(t, output)
				if len(tables) != 3 {
					t.Fatalf("tables=%d", len(tables))
				}
				want := [][]string{{"Morning", "Brushing", "", ""}, {"Breakfast", "Meal", "", ""}}
				if held {
					want = want[:1]
				}
				if !reflect.DeepEqual(tables[0][2:], want) {
					t.Fatalf("schedule rows=%#v", tables[0])
				}
				if !reflect.DeepEqual(tables[1][2:], [][]string{{"Breakfast", "", "", "", ""}}) {
					t.Fatalf("intake fields changed: %#v", tables[1])
				}
				if !reflect.DeepEqual(tables[2][2:], [][]string{{"", "", "", "", "", ""}}) {
					t.Fatalf("medication blank cells changed: %#v", tables[2])
				}
				if !strings.Contains(tables[1][0][0], plannerText(1259)) || !strings.Contains(tables[2][0][0], plannerText(1269)) {
					t.Fatal("continuation qualifier absent")
				}
				text := plannerVisibleText(t, output)
				for _, di := range []int{1259, 1269, 1271, 1272, 1273, 1274, 1275, 1276, 1277, 1285} {
					if !strings.Contains(text, plannerText(di)) {
						t.Fatalf("lost D%d", di)
					}
				}
				if strings.Contains(text, "wf61e882") || strings.Contains(text, "B1-49") {
					for _, token := range []string{"wf61e882", "B1-49"} {
						if i := strings.Index(text, token); i >= 0 {
							start := max(0, i-80)
							end := min(len(text), i+len(token)+80)
							t.Errorf("private ID %q in %q", token, text[start:end])
						}
					}
				}
				for _, row := range tables[0][2:] {
					if len(row) > 0 && row[0] == "Dinner" {
						t.Fatal("unselected schedule row printed")
					}
				}
			}
			after, _ := json.Marshal(b)
			if !bytes.Equal(before, after) {
				t.Fatal("model mutated")
			}
			prepared, err := PrepareParentReader(d, options)
			if err != nil {
				t.Fatal(err)
			}
			a, err := PreparedPlannerSelection(prepared, options)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"wf61e882-t81-r4", "wf61e882-t81-r5", "wf61e882-t82-r2", "wf61e882-t86-r3"}
			if held {
				want = []string{want[0], want[2], want[3]}
				if !reflect.DeepEqual(a.Suppressed, []string{ids[1]}) {
					t.Fatal(a)
				}
			}
			if !reflect.DeepEqual(a.Effective, want) || !reflect.DeepEqual(a.Requested, ids) {
				t.Fatal(a)
			}
		})
	}
}

func TestPlannerAbsentAllWithheldAndInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []string
		held bool
		gap  string
	}{
		{"absent", nil, false, plannerMissing}, {"empty", []string{}, true, plannerMissing},
		{"all withheld", []string{"wf61e882-t81-r5", "wf61e882-t81-r6", "wf61e882-t81-r8", "wf61e882-t81-r10", "wf61e882-t81-r13"}, true, plannerHeldEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, set, _, d, options := plannerFullFixture(t, tc.rows, tc.held)
			b := &set.Book1
			for _, native := range []bool{true, false} {
				var out bytes.Buffer
				var err error
				if native {
					err = RenderReaderHTML(&out, d, options)
				} else {
					err = RenderHTML(&out, Kind1, b.Metadata, *b)
				}
				if err != nil {
					t.Fatal(err)
				}
				if len(plannerHTMLTables(t, out.String())) != 0 || strings.Contains(compactNodeText(parseParentHTML(t, out.String())), tc.gap) != (tc.gap == plannerHeldEmpty) {
					t.Fatal("missing selection or hold became a blank form")
				}
			}
		})
	}
	for _, ids := range [][]string{{"unknown"}, {"wf61e882-t81-r1"}, {"wf61e882-t81-r5", "wf61e882-t81-r5"}, {"wf61e882-t81-r5", "unknown"}} {
		for _, held := range []bool{false, true} {
			_, set, _, d, options := plannerFullFixture(t, ids, held)
			b := &set.Book1
			if err := validatePlannerSource(d, options, plannerRaw); err == nil {
				t.Fatal("invalid selected rows passed the planner guard")
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
				t.Fatal("invalid selected row accepted")
			}
			if err := RenderHTML(&out, Kind1, b.Metadata, *b); err == nil || out.Len() != 0 {
				t.Fatal("legacy invalid selection accepted")
			}
		}
	}
}

func TestPlannerSourceTamperingBlocksBeforeOutput(t *testing.T) {
	for _, mutation := range []string{"value", "label", "qualifier", "identity", "missing", "module", "language", "unselected"} {
		t.Run(mutation, func(t *testing.T) {
			_, set, _, d, options := plannerFullFixture(t, []string{"wf61e882-t86-r2"}, false)
			b := &set.Book1
			m := plannerModule(t, &d)
			switch mutation {
			case "value", "label", "identity":
				for i := range m.Content.Blocks {
					block := &m.Content.Blocks[i]
					if block.Table == nil {
						continue
					}
					if mutation == "value" {
						block.Table.Rows[1][1] = "2 mg"
					}
					if mutation == "label" {
						block.Table.Rows[0][1] = "Dose"
					}
					if mutation == "identity" {
						block.Source += "x"
					}
				}
			case "qualifier":
				for i := range m.Content.Blocks {
					if m.Content.Blocks[i].Source == plannerSourcePrefix+"D1269" {
						m.Content.Blocks[i].Paragraph.Runs[0].Text = "Use any medicine."
					}
				}
			case "missing":
				for i, block := range m.Content.Blocks {
					if strings.HasPrefix(block.Source, plannerSourcePrefix) {
						m.Content.Blocks = append(m.Content.Blocks[:i], m.Content.Blocks[i+1:]...)
						break
					}
				}
			case "module":
				m.Code = "B1-40"
			case "language":
				d.Language = "bn"
			case "unselected":
				b.PlannerRows = nil
			}
			if err := validatePlannerSource(d, options, plannerRaw); err == nil {
				t.Fatal("changed source passed the planner guard")
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
				t.Fatal("changed source printed")
			}
			if _, err := PreparedPlannerSelection(d, options); err == nil {
				t.Fatal("changed source audited as effective")
			}
		})
	}
}

func TestPlannerOptionCopiesRowsAndHasNoDefaults(t *testing.T) {
	ids := []string{"wf61e882-t81-r2"}
	opt := WithPlannerRows(ids)
	ids[0] = "unknown"
	var a, b assembleOptions
	opt(&a)
	a.plannerRows[0] = "changed"
	opt(&b)
	if !reflect.DeepEqual(b.plannerRows, []string{"wf61e882-t81-r2"}) {
		t.Fatal("options share caller storage")
	}
	var empty assembleOptions
	if len(empty.plannerRows) != 0 || empty.toiletTrainingSelected {
		t.Fatal("default selection inferred")
	}
	WithToiletTrainingSelected(true)(&empty)
	if !empty.toiletTrainingSelected {
		t.Fatal("explicit context lost")
	}
	if len(PlannerRowChoices()) != 9 {
		t.Fatal("source catalog incomplete")
	}
	rows, blanks := 0, 0
	for _, table := range PlannerRowChoices() {
		for _, r := range table.Rows {
			rows++
			for _, cell := range r.Cells {
				if cell == "" {
					blanks++
				}
			}
		}
	}
	if rows != 60 || blanks != 135 {
		t.Fatalf("source rows=%d blanks=%d", rows, blanks)
	}
}

func TestPlannerPreservesOtherSourceAndBlocksUnscopedHeldContent(t *testing.T) {
	for _, rows := range [][]string{nil, {}, {"wf61e882-t87-r2"}, {"wf61e882-t81-r5"}} {
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			s, set := responsiveFixture(t)
			set.Book1.PlannerRows = rows
			set.Book1.Sections = []Section{{BlockID: "B1-032", TemplateID: "B1-DAILY-01", Title: "Recorded provider section", Purpose: "Exact provider purpose remains visible."}}
			n, options := plannerBinding(t, &s, &set, false)
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(d, options)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedPlannerSelection(prepared, options); err != nil {
				t.Fatalf("unchanged prepared provider content rejected: %v", err)
			}
			for _, native := range []bool{true, false} {
				var out bytes.Buffer
				var err error
				if native {
					err = RenderReaderHTML(&out, d, options)
				} else {
					err = RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1)
				}
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(compactNodeText(parseParentHTML(t, out.String())), "Exact provider purpose remains visible.") {
					t.Fatal("existing provider source was discarded")
				}
				want := 0
				if len(rows) > 0 {
					want = 1
				}
				if len(plannerHTMLTables(t, out.String())) != want {
					t.Fatal("selected planner source mismatch")
				}
			}
			n, options = plannerBinding(t, &s, &set, true)
			d, err = bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePlannerSource(d, options, plannerRaw); err == nil || !strings.Contains(err.Error(), "unscoped daily planner content") {
				t.Fatalf("held provider source passed the planner guard: %v", err)
			}
			for _, native := range []bool{true, false} {
				var out bytes.Buffer
				var err error
				if native {
					err = RenderReaderHTML(&out, d, options)
				} else {
					err = RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1)
				}
				if err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "unscoped daily planner content") {
					t.Fatal("unscoped held source reached output or lacked diagnostic")
				}
			}
		})
	}
}

func TestPlannerProviderBindingRejectsTampering(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, mutation := range []string{"extra", "altered", "removed", "duplicate-gap"} {
			t.Run(fmt.Sprintf("selected=%t/%s", selected, mutation), func(t *testing.T) {
				s, set := responsiveFixture(t)
				set.Book1.Sections = []Section{{BlockID: "B1-032", Title: "Provider section", Purpose: "Provider purpose"}}
				if selected {
					set.Book1.PlannerRows = []string{"wf61e882-t87-r2"}
				}
				n, options := plannerBinding(t, &s, &set, false)
				module := n.Books[0].Modules["B1-49"]
				switch mutation {
				case "extra":
					module.Blocks = append(module.Blocks, nativeText("Unverified addition"))
				case "altered":
					module.Blocks[1].Paragraph.Runs[0].Text = "Altered provider section"
				case "removed":
					module.Blocks = append(module.Blocks[:1], module.Blocks[3:]...)
				case "duplicate-gap":
					module.Blocks = append(module.Blocks, nativeText(plannerScheduleGap))
				}
				n.Books[0].Modules["B1-49"] = module
				d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				if err := validatePlannerSource(d, options, plannerRaw); err == nil {
					t.Fatal("altered provider source passed the planner guard")
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
					t.Fatal("altered provider source reached HTML output")
				}
				if _, err := PreparedPlannerSelection(d, options); err == nil {
					t.Fatal("altered provider source was audited")
				}
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
					t.Fatal("altered provider source reached reader output")
				}
			})
		}
	}
}

func TestPlannerRejectsExtraBlocksWithoutProvider(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, rows := range [][]string{nil, {"wf61e882-t87-r2"}, {"wf61e882-t81-r5"}} {
			t.Run(fmt.Sprintf("held=%t/rows=%v", held, rows), func(t *testing.T) {
				_, _, _, d, options := plannerFullFixture(t, rows, held)
				m := &plannerModule(t, &d).Content
				m.Blocks = append(m.Blocks, nativeText(plannerMissing))
				if m.Gap != "" {
					m.Blocks = append([]bookdocx.Block{nativeText(m.Gap)}, m.Blocks...)
					m.Gap = ""
				}
				if err := validatePlannerSource(d, options, plannerRaw); err == nil {
					t.Fatal("extra or duplicated gap passed the planner guard")
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
					t.Fatal("extra or duplicated gap reached output")
				}
			})
		}
	}
}

func TestPlannerPreparedAuditRejectsForgedOtherModuleTitle(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.PlannerRows = []string{"wf61e882-t87-r2"}
	set.Book1.Sections = []Section{{BlockID: "B1-032", Title: "Provider section", Purpose: "Review B1-04."}}
	n, options := plannerBinding(t, &s, &set, false)
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range d.Nodes {
		if node.Module != nil && node.Module.Code == "B1-04" {
			node.Module.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Forged navigation title"}}}}}
		}
	}
	before, _ := json.Marshal(d)
	prepared, err := PrepareParentReader(d, options)
	if err == nil {
		if _, err := PreparedPlannerSelection(prepared, options); err == nil {
			t.Fatal("forged module title changed the audited provider text")
		}
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
		t.Fatal("forged module title changed printed provider text")
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(before, after) {
		t.Fatal("provider validation mutated the source document")
	}
}

func TestPlannerPreparedAuditRejectsForgedProviderAlias(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.PlannerRows = []string{"wf61e882-t87-r2"}
	set.Book1.Sections = []Section{{BlockID: "B1-032", Title: "Provider section", Purpose: "Review B1-04."}}
	n, options := plannerBinding(t, &s, &set, false)
	raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareParentReader(raw, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PreparedPlannerSelection(prepared, options); err != nil {
		t.Fatalf("valid prepared projection rejected: %v", err)
	}
	changed := false
	for _, node := range prepared.Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			for _, block := range node.Module.Content.Blocks {
				if block.Role == "intro-body" && block.Paragraph != nil {
					block.Paragraph.Runs[0].Text = "Review forged navigation title."
					changed = true
				}
			}
		}
	}
	if !changed {
		t.Fatal("provider purpose not found")
	}
	if _, err := PreparedPlannerSelection(prepared, options); err == nil {
		t.Fatal("forged prepared provider alias reached audit")
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, prepared, options); err == nil || out.Len() != 0 {
		t.Fatal("forged provider alias reached output")
	}
}

func TestPlannerLegacyRejectsClaimedSource(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			b, claimed := plannerFixture(t, []string{"wf61e882-t87-r2"}, held)
			options := ReaderOptions{Book1: &b, Book1SourceContract: Book1SourceLegacyUnbound}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, claimed, options); err == nil || out.Len() != 0 {
				t.Fatal("legacy selected planner reached output")
			}
			b.PlannerRows = nil
			out.Reset()
			if err := RenderReaderHTML(&out, claimed, options); err == nil || out.Len() != 0 {
				t.Fatal("legacy claimed planner source reached output")
			}
			old := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
			if err := validatePlannerSource(old, options, plannerRaw); err != nil {
				t.Fatalf("source-free legacy document rejected: %v", err)
			}
		})
	}
}

func TestPlannerLegacyRejectsPartialClaimsWithoutContext(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, inEntry := range []bool{false, true} {
			for _, withContext := range []bool{false, true} {
				t.Run(fmt.Sprintf("held=%t/entry=%t/context=%t", held, inEntry, withContext), func(t *testing.T) {
					s, set := responsiveFixture(t)
					n, _ := plannerBinding(t, &s, &set, held)
					block := nativeText("unverified content")
					block.Source = "planner/unverified-source"
					module := bookdocx.Module{Blocks: []bookdocx.Block{block}}
					if inEntry {
						module = bookdocx.Module{Entries: []bookdocx.Entry{{ID: "unverified", Blocks: []bookdocx.Block{block}}}}
					}
					n.Books[0].Modules["B1-49"] = module
					options := ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound}
					if withContext {
						options.Book1 = &set.Book1
					}
					d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err == nil {
						var out bytes.Buffer
						if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
							t.Fatal("legacy source claim reached HTML output")
						}
					}
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || len(result.PDF) != 0 || len(result.DOCX) != 0 || len(result.HTML) != 0 {
						t.Fatal("legacy source claim reached reader output")
					}
				})
			}
		}
	}
}

func TestPlannerRawAndPreparedProjectionsAndTitle(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, selected := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%t/selected=%t", held, selected), func(t *testing.T) {
				s, set := responsiveFixture(t)
				if selected {
					set.Book1.PlannerRows = []string{"wf61e882-t87-r2"}
				}
				if !held {
					set.Book1.Sections = []Section{{BlockID: "B1-032", Title: "Provider section", Purpose: "Review B1-04."}}
				}
				n, options := plannerBinding(t, &s, &set, held)
				raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				original, _ := json.Marshal(raw)
				if err := validatePlannerSource(raw, options, plannerRaw); err != nil {
					t.Fatalf("valid raw source: %v", err)
				}
				prepared, err := PrepareParentReader(raw, options)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := PreparedPlannerSelection(prepared, options); err != nil {
					t.Fatalf("valid prepared source: %v", err)
				}
				if !held {
					if _, err := PreparedPlannerSelection(raw, options); err == nil {
						t.Fatal("raw provider source accepted as prepared output")
					}
					if err := validatePlannerSource(prepared, options, plannerRaw); err == nil {
						t.Fatal("prepared provider projection accepted as raw source")
					}
				}
				for _, doc := range []bookdocx.ReaderDocument{raw, prepared} {
					for name, mutate := range map[string]func(*bookdocx.ReaderModule){
						"changed text":    func(m *bookdocx.ReaderModule) { m.Title[0].Runs[0].Text = "Altered planner title" },
						"extra empty run": func(m *bookdocx.ReaderModule) { m.Title[0].Runs = append(m.Title[0].Runs, bookdocx.Run{}) },
						"extra paragraph": func(m *bookdocx.ReaderModule) { m.Title = append(m.Title, bookdocx.ReaderParagraph{}) },
						"run style":       func(m *bookdocx.ReaderModule) { m.Title[0].Runs[0].Bold = true },
						"paragraph style": func(m *bookdocx.ReaderModule) { m.Title[0].Style = "Heading1" },
					} {
						body, _ := json.Marshal(doc)
						var altered bookdocx.ReaderDocument
						if err := json.Unmarshal(body, &altered); err != nil {
							t.Fatal(err)
						}
						copyTestOmissionAuthority(t, doc, altered)
						for _, node := range altered.Nodes {
							if node.Module != nil && node.Module.Code == "B1-49" {
								mutate(node.Module)
							}
						}
						var out bytes.Buffer
						if err := RenderReaderHTML(&out, altered, options); err == nil || out.Len() != 0 {
							t.Fatalf("%s reached output", name)
						}
						if _, err := PreparedPlannerSelection(altered, options); err == nil {
							t.Fatalf("%s reached audit", name)
						}
					}
				}
				after, _ := json.Marshal(raw)
				if !bytes.Equal(original, after) {
					t.Fatal("planner validation changed the source document")
				}
			})
		}
	}
}

func TestPlannerCurrentMasterIdentity(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, rows := range [][]string{nil, {"wf61e882-t87-r2"}, {"wf61e882-t81-r5"}} {
			t.Run(fmt.Sprintf("held=%t/rows=%v", held, rows), func(t *testing.T) {
				s, set := responsiveFixture(t)
				set.Book1.PlannerRows = rows
				n, options := plannerBinding(t, &s, &set, held)
				d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				before, _ := json.Marshal(d)
				if err := validatePlannerSource(d, options, plannerRaw); err != nil {
					t.Fatalf("raw source rejected: %v", err)
				}
				prepared, err := PrepareParentReader(d, options)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := PreparedPlannerSelection(prepared, options); err != nil {
					t.Fatalf("prepared source rejected: %v", err)
				}
				for name, mutate := range map[string]func(*bookdocx.ReaderDocument){
					"empty version":                func(v *bookdocx.ReaderDocument) { v.Version = "" },
					"changed version":              func(v *bookdocx.ReaderDocument) { v.Version = "v2" },
					"empty master":                 func(v *bookdocx.ReaderDocument) { v.TemplateSHA256 = "" },
					"changed master":               func(v *bookdocx.ReaderDocument) { v.TemplateSHA256 = strings.Repeat("a", 64) },
					"removed content and metadata": func(v *bookdocx.ReaderDocument) { v.Nodes = nil; v.Version = ""; v.TemplateSHA256 = "" },
				} {
					t.Run(name, func(t *testing.T) {
						for _, original := range []bookdocx.ReaderDocument{d, prepared} {
							bad := original
							mutate(&bad)
							var out bytes.Buffer
							if err := RenderReaderHTML(&out, bad, options); err == nil || out.Len() != 0 {
								t.Fatal("untrusted master identity reached output")
							}
							if _, err := PreparedPlannerSelection(bad, options); err == nil {
								t.Fatal("untrusted master identity reached audit")
							}
						}
					})
				}
				for _, version := range []string{"", "v2"} {
					request := n.Books[0]
					request.Version = version
					result, err := RenderReader(context.Background(), request, options)
					if err == nil || len(result.PDF) != 0 || len(result.DOCX) != 0 || len(result.HTML) != 0 {
						t.Fatal("untrusted request version reached reader output")
					}
				}
				after, _ := json.Marshal(d)
				if !bytes.Equal(before, after) {
					t.Fatal("identity validation mutated the original document")
				}
			})
		}
	}
}

func TestPlannerNativeMasterAndUnavailableLanguage(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.PlannerRows = []string{"wf61e882-t87-r2"}
	n, options := plannerBinding(t, &s, &set, false)
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, d, options); err != nil {
		t.Fatal(err)
	}
	if len(plannerHTMLTables(t, out.String())) != 1 {
		t.Fatal("selected form not bound in actual master")
	}
	for _, language := range []string{"bn", "hi"} {
		set.Book1.Metadata.Language = language
		set.Book2.Metadata.Language = language
		n, options = plannerBinding(t, &s, &set, false)
		options.ExpectedLanguage = language
		d, err = bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		if err = validatePlannerSource(d, options, plannerRaw); err == nil || err.Error() != "selected daily planner forms are available only in the supplied English source" {
			t.Fatalf("unverified translation passed the planner guard: %v", err)
		}
		out.Reset()
		if err = RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "Book 1 oral care forms source is unavailable") {
			t.Fatalf("unverified translation passed the earlier source guard: %v", err)
		}
	}
}

func TestPlannerRenderReaderRejectsChangedSourceBeforePrinting(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.PlannerRows = []string{"wf61e882-t86-r2"}
	n, options := plannerBinding(t, &s, &set, false)
	valid, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var before bytes.Buffer
	if err := RenderReaderHTML(&before, valid, options); err != nil || before.Len() == 0 {
		t.Fatalf("valid planner did not render before mutation: %v", err)
	}
	m := n.Books[0].Modules["B1-49"]
	for _, block := range m.Blocks {
		if block.Table != nil {
			block.Table.Rows[1][1] = "2 mg"
			break
		}
	}
	n.Books[0].Modules["B1-49"] = m
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePlannerSource(d, options, plannerRaw); err == nil || !strings.Contains(err.Error(), "daily planner differs") {
		t.Fatalf("changed source passed planner guard: %v", err)
	}
	result, err := RenderReader(context.Background(), n.Books[0], options)
	if err == nil || !reflect.DeepEqual(result, ReaderResult{}) || !strings.Contains(err.Error(), "daily planner differs") {
		t.Fatalf("changed source did not stop before printing: %v", err)
	}
}

func TestPlannerWholeBindingAbsence(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, rows := range [][]string{{"wf61e882-t87-r2"}, {"wf61e882-t81-r5"}} {
			t.Run(fmt.Sprintf("held=%t/rows=%s", held, rows[0]), func(t *testing.T) {
				_, _, n, d, options := plannerFullFixture(t, rows, held)
				var before bytes.Buffer
				if err := RenderReaderHTML(&before, d, options); err != nil || before.Len() == 0 {
					t.Fatalf("valid planner did not render before removal: %v", err)
				}
				var kept []bookdocx.ReaderNode
				for _, node := range d.Nodes {
					if node.Module == nil || node.Module.Code != "B1-49" {
						kept = append(kept, node)
					}
				}
				d.Nodes = kept
				if err := validatePlannerSource(d, options, plannerRaw); err == nil || !strings.Contains(err.Error(), "daily planner") {
					t.Fatalf("missing module passed the planner guard: %v", err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, d, options); err == nil || out.Len() != 0 {
					t.Fatal("missing selected module reached output")
				}
				if _, err := PreparedPlannerSelection(d, options); err == nil || !strings.Contains(err.Error(), "daily planner") {
					t.Fatalf("missing selected module was audited: %v", err)
				}
				n.Books[0].Modules["B1-49"] = bookdocx.Module{Suppressed: true, Gap: "Synthetic removed source"}
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || !reflect.DeepEqual(result, ReaderResult{}) || !strings.Contains(err.Error(), "daily planner") {
					t.Fatalf("missing selected module reached print path: %v", err)
				}
			})
		}
	}
	_, set, _, _, options := plannerFullFixture(t, nil, false)
	b := &set.Book1
	older := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, older, options); err == nil || out.Len() != 0 {
		t.Fatal("current unselected document lacks required source gap")
	}
	if err := RenderReaderHTML(&out, older, ReaderOptions{Book1: b, Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
		t.Fatalf("unselected compatible unbound document rejected: %v", err)
	}
	for _, wrong := range []bookdocx.Document{{Book: 2, Language: "en"}, {Book: 1, Language: "bn"}, {Book: 0, Language: ""}} {
		var bad bytes.Buffer
		if err := RenderReaderHTML(&bad, bookdocx.ReaderDocument{Document: wrong}, options); err == nil || bad.Len() != 0 {
			t.Fatal("document-local identity or source deletion bypassed the current contract")
		}
	}
}

func TestPlannerSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_PLANNER_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("set BOOK_PLANNER_SOURCE_ARCHIVE to verify the original supplied archive")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487" {
		t.Fatal("archive changed")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != plannerWordSHA {
		t.Fatal("Word changed")
	}
	doc := growthLogZipMember(t, member, "word/document.xml")
	var envelope struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(doc, &envelope); err != nil {
		t.Fatal(err)
	}
	for _, source := range plannerSource {
		e := envelope.Body.Elements[source.D-1]
		if e.XMLName.Local != source.Kind || growthLogXMLText(t, e.XML) != source.Text {
			t.Fatalf("D%d differs", source.D)
		}
		if source.Table == 0 {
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
		for _, row := range table.Rows {
			var cells []string
			for _, cell := range row.Cells {
				cells = append(cells, growthLogXMLText(t, cell.XML))
			}
			rows = append(rows, cells)
		}
		if !reflect.DeepEqual(rows, source.Rows) {
			t.Fatalf("T%d fields differ", source.Table)
		}
	}
}
