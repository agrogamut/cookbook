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
	b, _, err := AssembleBook1(context.Background(), pool, s, asOf)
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
	const retained = "This page reports the numbers as recorded; reading a trend across visits is a clinical judgement"
	if !strings.Contains(growth.Callout.Body, retained) || strings.Contains(growth.Callout.Body, "recorded by the clinician") {
		t.Fatal("legend invents authorship or changes surrounding guidance")
	}
	native := NativeBindings(s, Set{AsOf: asOf, Book1: b})
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var nativeBody, legacy bytes.Buffer
	if err := RenderReaderHTML(&nativeBody, doc, ReaderOptions{Book1: &b, Book2: &Book2{}}); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy, Kind1, b.Metadata, b); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{nativeBody.String(), legacy.String()} {
		text := compactNodeText(parseParentHTML(t, output))
		if strings.Contains(text, "recorded by the clinician at each visit") || !strings.Contains(text, retained) || !strings.Contains(text, s.Growth[0].Interpretation) || !strings.Contains(text, "Recorded note") {
			t.Fatal("parent output invents attribution or loses recorded text")
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("recorded value or provenance changed")
	}
}
