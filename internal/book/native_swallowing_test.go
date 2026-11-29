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

func swallowingSet() Set {
	return Set{
		AsOf:  time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC),
		Book1: Book1{Metadata: Metadata{Language: "en"}, Child: ChildSummary{AgeMonths: 36}},
		Book2: Book2{Metadata: Metadata{Language: "en"}},
	}
}

func TestSwallowingGuidanceUsesRetainedConcern(t *testing.T) {
	onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
	for _, tc := range []struct {
		name       string
		conditions []profile.ClinicalCondition
		linked     bool
		want       bool
	}{
		{name: "unselected"},
		{name: "No", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "No"}}},
		{name: "selected", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}, want: true},
		{name: "case insensitive value", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "yEs"}}, want: true},
		{name: "exact field", conditions: []profile.ClinicalCondition{{TriggerField: "dysphagia_suspected", FlagValue: "Yes"}}},
		{name: "exact value", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "yesterday"}}},
		{name: "expired", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}, want: true},
		{name: "linked omission", linked: true, want: true},
		{name: "linked No", linked: true, conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "No"}}, want: true},
		{name: "conflicting history", conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}, {TriggerField: models.SwallowingConcernField, FlagValue: "No"}}, want: true},
		{name: "unrelated condition", conditions: []profile.ClinicalCondition{{TriggerField: "Fever", FlagValue: "Yes"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := swallowingSet()
			s := profile.Stored{DateOfBirth: set.AsOf.AddDate(-3, 0, 0), Conditions: tc.conditions, LinkedSwallowingConcern: tc.linked}
			cpBefore, notesBefore, err := s.ToChildProfile(set.AsOf)
			if err != nil {
				t.Fatal(err)
			}
			n := NativeBindings(s, set)
			source, _ := swallowingParts(n.Books[0].Modules["B1-08"])
			if (len(source) != 0) != tc.want {
				t.Fatalf("source paragraphs=%d, selected=%v", len(source), tc.want)
			}
			if tc.want && len(source) != 24 {
				t.Fatal("incomplete source section")
			}
			cpAfter, notesAfter, err := s.ToChildProfile(set.AsOf)
			if err != nil || !reflect.DeepEqual(cpBefore, cpAfter) || !reflect.DeepEqual(notesBefore, notesAfter) {
				t.Fatal("guidance changed profile timing or hold input")
			}
			baseline := NativeBindings(profile.Stored{}, set)
			book2Before := nativeObjectHash(baseline.Books[1])
			baseline.nativeSwallowingGuidance(s.HasRecordedSwallowingConcern())
			if nativeObjectHash(baseline.Books[1]) != book2Before {
				t.Fatal("guidance changed Book 2")
			}
			before := nativeObjectHash(n.Books)
			n.nativeSwallowingGuidance(s.HasRecordedSwallowingConcern())
			if nativeObjectHash(n.Books) != before {
				t.Fatal("binding repeated source text")
			}
		})
	}
}

func TestSwallowingGuidanceDoesNotTrustInputHistoryOrPlan(t *testing.T) {
	var s profile.Stored
	if err := json.Unmarshal([]byte(`{"LinkedSwallowingConcern":true,"recorded_swallowing_concern":true,"prescribed_plan":true}`), &s); err != nil {
		t.Fatal(err)
	}
	n := NativeBindings(s, swallowingSet())
	if source, _ := swallowingParts(n.Books[0].Modules["B1-08"]); len(source) != 0 {
		t.Fatal("caller selected guidance through a history or plan field")
	}
}

func TestSwallowingGuidanceRetainsProviderAndExactSource(t *testing.T) {
	set := swallowingSet()
	set.Book1.Sections = []Section{{BlockID: "B1-008", Title: "Feeding textures", Prose: []string{"Existing provider safety."}}}
	off := NativeBindings(profile.Stored{}, set)
	on := NativeBindings(profile.Stored{LinkedSwallowingConcern: true}, set)
	source, provider := swallowingParts(on.Books[0].Modules["B1-08"])
	if !reflect.DeepEqual(provider, off.Books[0].Modules["B1-08"].Blocks) {
		t.Fatal("source binding removed provider content")
	}
	if !reflect.DeepEqual(source, swallowingSourceBlocks()) || swallowingSource.AgeRange != nil {
		t.Fatal("source changed or numeric Word applicability was invented")
	}
	for i, b := range source {
		path := fmt.Sprintf("/Books/0/Modules/B1-08/Blocks/%d/Paragraph/Runs/0/Text", len(provider)+i)
		owner := on.fallback.Bindings[path].Owner
		if owner.ArchiveSHA256 != swallowingArchiveSHA || owner.MemberSHA256 != swallowingWordSHA || !strings.Contains(owner.Field, b.Source) {
			t.Fatalf("missing source owner at %s: %+v", path, owner)
		}
	}
}

func swallowingReader(t *testing.T, selected bool) (bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	s := profile.Stored{LinkedSwallowingConcern: selected}
	set := swallowingSet()
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	if selected {
		hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
		set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	}
	set = heldSet(s, set)
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	return d, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
}

func TestSwallowingGuidanceActualReaderContent(t *testing.T) {
	for _, selected := range []bool{false, true} {
		d, opts := swallowingReader(t, selected)
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, d, opts); err != nil {
			t.Fatal(err)
		}
		nodes := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
			return n.Type == html.ElementNode && compactAttr(n, "class") == "reader-swallowing-source"
		})
		if len(nodes) != 0 && !selected || len(nodes) != 1 && selected {
			t.Fatalf("selected=%v source sections=%d", selected, len(nodes))
		}
		if !selected {
			if strings.Contains(out.String(), "These signs do not establish a diagnosis") {
				t.Fatal("unselected guidance leaked into reader")
			}
			continue
		}
		var text strings.Builder
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.TextNode {
				text.WriteString(n.Data)
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(nodes[0])
		for _, p := range swallowingSource.Blocks[2:] {
			if count := strings.Count(text.String(), p.Text); count != 1 {
				t.Errorf("D%d occurs %d times, want once", p.D, count)
			}
		}
		for _, forbidden := range []string{"MC-013", "Dysphagia_Suspected", "clinical_flags", swallowingWordSHA, "Input field:"} {
			if strings.Contains(text.String(), forbidden) {
				t.Errorf("internal value printed: %s", forbidden)
			}
		}
		warning := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
			return n.Type == html.ElementNode && compactAttr(n, "class") == "callout warning"
		})
		if len(warning) == 0 {
			t.Fatal("urgent warning lost its presentation")
		}
	}
}

func TestSwallowingGuidanceRejectsSourceDrift(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*bookdocx.ReaderDocument, *bookdocx.ReaderModule)
	}{
		{"text", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks[len(m.Content.Blocks)-1].Paragraph.Runs[1].Text = "Changed warning"
		}},
		{"locator", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks[len(m.Content.Blocks)-1].Source += "changed"
		}},
		{"identity", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks[len(m.Content.Blocks)-1].Source = "wrong-source"
		}},
		{"missing warning", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks = m.Content.Blocks[:len(m.Content.Blocks)-1]
		}},
		{"duplicate", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) {
			m.Content.Blocks = append(m.Content.Blocks, swallowingSourceBlocks()...)
		}},
		{"language", func(d *bookdocx.ReaderDocument, _ *bookdocx.ReaderModule) { d.Language = "bn" }},
		{"destination", func(_ *bookdocx.ReaderDocument, m *bookdocx.ReaderModule) { m.Code = "B1-54" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, opts := swallowingReader(t, true)
			for _, node := range d.Nodes {
				if node.Module != nil && node.Module.Code == "B1-08" {
					tc.edit(&d, node.Module)
					break
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, opts); err == nil || out.Len() != 0 {
				t.Fatal("changed source produced a parent document")
			}
		})
	}
}

func TestSwallowingGuidanceUnavailableLanguage(t *testing.T) {
	set := swallowingSet()
	set.Book1.Metadata.Language = "bn"
	n := NativeBindings(profile.Stored{LinkedSwallowingConcern: true}, set)
	if source, _ := swallowingParts(n.Books[0].Modules["B1-08"]); len(source) != 0 {
		t.Fatal("English guidance was presented as a translation")
	}
	if !strings.Contains(strings.Join(n.Omissions[0], "\n"), "MC-013: exact supplied swallowing guidance is available only in English") {
		t.Fatal("missing language was not reported")
	}
}

func TestSwallowingGuidanceDoesNotImportAnotherRulesAgeRange(t *testing.T) {
	for _, age := range []int{0, 5, 36, 216, 217} {
		set := swallowingSet()
		set.Book1.Child.AgeMonths = age
		n := NativeBindings(profile.Stored{LinkedSwallowingConcern: true}, set)
		source, _ := swallowingParts(n.Books[0].Modules["B1-08"])
		if !reflect.DeepEqual(source, swallowingSourceBlocks()) {
			t.Fatalf("age %d imported an unsupported numeric section gate", age)
		}
	}
}

func TestSwallowingGuidanceDeduplicatesOnlyExactProse(t *testing.T) {
	warning := nativeText("Unique provider safety warning.")
	warning.Role = "warning-body"
	heading := nativeText("Provider warning")
	heading.Role = "warning-heading"
	table := nativeTable([]string{"Safety", "Unique provider safety"})
	before := []bookdocx.Block{nativeText("B1-008: Feeding texture"), nativeText(swallowingSource.Blocks[3].Text), heading, warning, table}
	hash := nativeObjectHash(before)
	after := swallowingUniqueProvider(before)
	if !reflect.DeepEqual(after, []bookdocx.Block{nativeText("Feeding texture"), heading, warning, table}) || hash != nativeObjectHash(before) {
		t.Fatal("deduplication changed unique safety content or mutated provider blocks")
	}
}

func TestSwallowingGuidanceSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_SWALLOWING_WORD_ZIP")
	if path == "" {
		t.Skip("set BOOK_SWALLOWING_WORD_ZIP to verify the supplied archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != swallowingArchiveSHA {
		t.Fatal("wrong supplied archive")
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
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	member := read(archive, swallowingSource.Member)
	if fmt.Sprintf("%x", sha256.Sum256(member)) != swallowingWordSHA {
		t.Fatal("wrong supplied Word member")
	}
	var doc struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				Inner   string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(read(member, "word/document.xml"), &doc); err != nil {
		t.Fatal(err)
	}
	for _, expected := range swallowingSource.Blocks {
		el := doc.Body.Elements[expected.D-1]
		decoder := xml.NewDecoder(strings.NewReader("<p>" + el.Inner + "</p>"))
		var text strings.Builder
		style, list := "", false
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			switch start.Name.Local {
			case "t":
				var value string
				if err := decoder.DecodeElement(&value, &start); err != nil {
					t.Fatal(err)
				}
				text.WriteString(value)
			case "br":
				text.WriteString("\n")
			case "tab":
				text.WriteString("\t")
			case "pStyle":
				for _, attr := range start.Attr {
					if attr.Name.Local == "val" {
						style = attr.Value
					}
				}
			case "numPr":
				list = true
			}
		}
		if el.XMLName.Local != "p" || text.String() != expected.Text || list != expected.List || style != expected.Style {
			t.Errorf("D%d differs from exact supplied source", expected.D)
		}
		var runs strings.Builder
		for _, run := range expected.Runs {
			runs.WriteString(run.Text)
		}
		if runs.String() != text.String() {
			t.Errorf("D%d rendered runs differ from exact supplied source", expected.D)
		}
	}
}
