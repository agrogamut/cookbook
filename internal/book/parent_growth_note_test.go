package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestParentGrowthNoteDoesNotAttributeClinicianAuthorship(t *testing.T) {
	for _, measuredBy := range []string{"", "Parent"} {
		t.Run(measuredBy, func(t *testing.T) {
			const note = "Parent reported no change; review requested, no diagnosis recorded."
			b1, b2 := recordedParentBooks()
			stored := []profile.GrowthMeasurement{{MeasuredOn: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), Interpretation: note, MeasuredBy: measuredBy}}
			b1.Sections[1].Growth = growthRows(stored)
			before, _ := json.Marshal(b1)
			doc := recordedParentDocument(1, b1, b2)
			var native, legacy bytes.Buffer
			options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
			if err := RenderReaderHTML(&native, doc, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTMLWithBook1SourceContract(&legacy, Kind1, b1.Metadata, b1, Book1SourceLegacyUnbound); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{native.String(), legacy.String()} {
				text := compactNodeText(parseParentHTML(t, output))
				for _, want := range []string{"Recorded note", "Measured by", note, measuredBy} {
					if !strings.Contains(text, want) {
						t.Fatalf("lost recorded growth field %q", want)
					}
				}
				if strings.Contains(text, "Clinician note") {
					t.Fatal("growth note promoted to clinician authorship")
				}
			}
			after, _ := json.Marshal(b1)
			if !bytes.Equal(before, after) || stored[0].Interpretation != note || stored[0].MeasuredBy != measuredBy {
				t.Fatal("source growth record changed")
			}
		})
	}
}

func TestParentGrowthNoteLabelKeepsRecordedAndSourceGuards(t *testing.T) {
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-09", Content: bookdocx.Module{
		Blocks: []bookdocx.Block{nativeWritingTable([]string{"Recorded note", "Measured by"}, [][]string{{"NT06", "Parent"}}, 0)},
	}}}}}
	var out bytes.Buffer
	options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, Book1SourceContract: Book1SourceLegacyUnbound}
	if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "/recorded/") || out.Len() != 0 {
		t.Fatalf("raw recorded note lost validation: %v", err)
	}
	source := nativeTable([]string{"Clinician note", "Exact supplied source wording"})
	source.Source = "supplied Word"
	doc.Nodes[0].Module.Content.Blocks = []bookdocx.Block{source}
	prepared, err := PrepareParentReader(doc, ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := prepared.Nodes[0].Module.Content.Blocks[0]
	if got.Source != source.Source || got.Table.Rows[0][0] != "Clinician note" || got.Table.Rows[0][1] != "Exact supplied source wording" {
		t.Fatal("source-tagged table was relabelled")
	}
}
