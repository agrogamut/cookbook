package book

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestRecordedGrowthPlanOmissionAndBook2Isolation(t *testing.T) {
	b1, b2 := recordedParentBooks()
	s := profile.Stored{}
	set := Set{Book1: b1, Book2: b2}
	before := NativeBindings(s, set)
	if !before.Books[0].Modules["B1-12"].Suppressed {
		t.Fatal("absent plan module was not omitted")
	}
	if len(insertRecordedGrowthPlan(nil, nil)) != 0 {
		t.Fatal("absent plan inserted a legacy section")
	}
	s.GrowthPlan = &profile.GrowthPlan{Plan: "A recorded plan only.", RecordedBy: "Recorded author", Source: "Original note"}
	set.Book1.Sections = insertRecordedGrowthPlan(b1.Sections, s.GrowthPlan)
	after := NativeBindings(s, set)
	m := after.Books[0].Modules["B1-12"]
	if m.Suppressed || m.Gap != "" || len(m.Blocks) != 1 || len(m.Blocks[0].Table.Rows) != 3 {
		t.Fatalf("plan-only module: %+v", m)
	}
	for _, row := range m.Blocks[0].Table.Rows {
		if row[0] == "Recorded growth target" || row[0] == "Recorded target date" {
			t.Fatal("missing target/date synthesized")
		}
	}
	oldBook2, _ := json.Marshal(before.Books[1])
	newBook2, _ := json.Marshal(after.Books[1])
	if !bytes.Equal(oldBook2, newBook2) {
		t.Fatal("Book 1 plan changed Book 2")
	}
	for _, cell := range nativeBlockCells(m.Blocks, nativeModulePath(1, "B1-12")) {
		binding := after.fallback.Bindings[cell.Path]
		if binding.Identity == nil || !binding.Identity.Passthrough || binding.Identity.Value != *cell.Value {
			t.Fatal("recorded plan could reach localization")
		}
	}
}

func TestRecordedGrowthPlanRenderingAndTranslationPrivacy(t *testing.T) {
	b1, b2 := recordedParentBooks()
	p := &profile.GrowthPlan{Target: "Recorded 12.50 kg <target>", TargetDate: "2027-01-02", Plan: "Original line one.\nOriginal line two.", RecordedBy: "Supplied author", Source: "Note & page 2"}
	b1.Sections = insertRecordedGrowthPlan(b1.Sections, p)
	var out bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b1.Metadata, b1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	page := out.String()
	for _, want := range []string{"Recorded 12.50 kg &lt;target&gt;", p.TargetDate, p.Plan, p.RecordedBy, "Note &amp; page 2"} {
		if !strings.Contains(page, want) {
			t.Fatalf("legacy render lost %q", want)
		}
	}
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var texts []textNode
	collectTextNodes(doc, &texts)
	for _, text := range texts {
		if strings.Contains(text.core, p.RecordedBy) || strings.Contains(text.core, p.Plan) || strings.Contains(text.core, p.Target) {
			t.Fatal("recorded plan sent to translation")
		}
	}
	options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
	labels, err := newParentLabels(options)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateParentRecordedOptions(options, labels); err != nil {
		t.Fatal(err)
	}
	var reader bytes.Buffer
	if err := RenderReaderHTML(&reader, recordedParentDocument(1, b1, b2), options); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{p.Target, p.TargetDate, p.Plan, p.RecordedBy, p.Source} {
		for _, line := range strings.Split(value, "\n") {
			if !strings.Contains(compactNodeText(parseParentHTML(t, reader.String())), line) {
				t.Fatalf("reader lost recorded value %q", line)
			}
		}
	}
}

func TestRecordedGrowthPlanNativeTranslationPrivacy(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			p := &profile.GrowthPlan{Target: "Recorded 12.50 kg", Plan: "Original wording: ওজন, वजन", RecordedBy: "Supplied author", Source: "Note 2"}
			n := NativeBindings(profile.Stored{GrowthPlan: p}, Set{Book1: Book1{Metadata: Metadata{Language: language}}})
			module := n.Books[0].Modules["B1-12"]
			n.Books[0].Modules = map[string]bookdocx.Module{"B1-12": module}
			d := &translateFakeDrafter{transform: func(text string) string { return "changed " + text }}
			if err := LocalizeNative(context.Background(), &n, d); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(module)
			after, _ := json.Marshal(n.Books[0].Modules["B1-12"])
			if d.calls != 0 || !bytes.Equal(before, after) {
				t.Fatal("recorded plan reached translation or changed")
			}
		})
	}
}
