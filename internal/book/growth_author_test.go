package book

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestGrowthLegendDoesNotInventRecordedAuthorship(t *testing.T) {
	pool := testPool(t)
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	z := -0.25
	s := profile.Stored{DisplayName: "Synthetic growth record", DateOfBirth: asOf.AddDate(-3, 0, 0), LanguageID: "en", Growth: []profile.GrowthMeasurement{{MeasuredOn: asOf, BMIForAgeZ: &z, Interpretation: "Recorded parent note; no author role supplied."}}}
	before, _ := json.Marshal(s)
	set, err := AssembleSet(context.Background(), pool, s, asOf)
	if err != nil {
		t.Fatal(err)
	}
	b := &set.Book1
	assembled, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	var growth Section
	for _, section := range b.Sections {
		if section.TemplateID == "B1-GROWTH-01" {
			growth = section
		}
	}
	if growth.Callout == nil || len(growth.Growth) != 1 || growth.Growth[0].MeasuredBy != "" || growth.Growth[0].Interpretation != s.Growth[0].Interpretation {
		t.Fatal("recorded growth note or missing author changed")
	}
	retained := []string{
		"This table preserves entered scores; their reference version was not recorded.",
		"Separately derived results identify their WHO reference.",
		"Reading a trend across visits remains a clinical judgement.",
	}
	for _, want := range retained {
		if !strings.Contains(growth.Callout.Body, want) {
			t.Fatalf("legend lost recorded/derived provenance or clinical scope: %q", want)
		}
	}
	if strings.Contains(growth.Callout.Body, "recorded by the clinician") || strings.Contains(growth.Callout.Body, "A z-score compares this child's measurement to the World Health Organization's Child Growth Standards") {
		t.Fatal("legend invents authorship or an entered score's reference")
	}
	native := NativeBindings(s, set)
	paired := native.PairedReferenceExpectation()
	options := ReaderOptions{Book1: b, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}
	if err := validatePairedReferences(native.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("assembled pair has no valid reference outcome: %v", err)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var nativeBody, legacy bytes.Buffer
	if err := RenderReaderHTML(&nativeBody, doc, options); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy, Kind1, b.Metadata, *b); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{nativeBody.String(), legacy.String()} {
		text := compactNodeText(parseParentHTML(t, output))
		if strings.Contains(text, "recorded by the clinician at each visit") || !strings.Contains(text, s.Growth[0].Interpretation) || !strings.Contains(text, "Recorded note") {
			t.Fatal("parent output invents attribution or loses recorded text")
		}
		for _, want := range retained {
			if !strings.Contains(text, want) {
				t.Fatalf("parent output lost recorded/derived provenance or clinical scope: %q", want)
			}
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("recorded value or provenance changed")
	}
	current, err := json.Marshal(set)
	if err != nil || !bytes.Equal(assembled, current) {
		t.Fatal("rendering changed the assembled pair")
	}
}
