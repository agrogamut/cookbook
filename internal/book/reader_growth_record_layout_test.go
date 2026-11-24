package book

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderGrowthRecordNativeWords(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			section := Section{TemplateID: "B1-GROWTH-01", Growth: []GrowthRow{
				{MeasuredOn: "2026-11-23", Interpretation: "Unattributed note control."},
				{MeasuredOn: "2026-11-24", Interpretation: "Parent note control <text> & punctuation.", MeasuredBy: "Parent"},
			}}
			blocks := nativeSectionRows(section)
			if language == "en" {
				blocks = append(blocks, growthLogBlocks()...)
			}
			doc := readerFixture(t, 1, language)
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B1-13" {
					node.Module.Content = bookdocx.Module{Blocks: blocks}
					doc.Nodes = []bookdocx.ReaderNode{node}
					break
				}
			}
			if len(doc.Nodes) != 1 {
				t.Fatal("source longitudinal module missing")
			}
			if err := validateGrowthLog(doc); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(doc)
			body := string(readerBody(doc, readerTestLocale(t, language)))
			if strings.Count(body, `class="write-line"`) != 30 {
				t.Fatal("recorded or blank writing fields changed")
			}
			pdf, pages := readerNativePDF(t, language, "<style>"+growthLogCSS+"</style>"+body)
			wantPages := 1
			if language == "en" {
				wantPages = 2
				if !strings.Contains(pages[0], "LONGITUDINAL GROWTH RECORD") || strings.Contains(pages[0], "Unattributed") {
					t.Fatal("supplied source page no longer separate from recorded values")
				}
			}
			if len(pages) != wantPages {
				t.Fatalf("record/source pages=%d, want %d", len(pages), wantPages)
			}
			path := filepath.Join(t.TempDir(), "records.pdf")
			if err := os.WriteFile(path, pdf, 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := exec.Command("pdftotext", "-raw", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{section.Growth[0].Interpretation, section.Growth[1].Interpretation, "Recorded note", "Measured by"} {
				if !strings.Contains(strings.Join(strings.Fields(string(raw)), ""), strings.Join(strings.Fields(value), "")) {
					t.Fatalf("recorded value missing: %q", value)
				}
			}
			bbox, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			var positioned struct {
				Pages []struct {
					Words []struct {
						Text   string  `xml:",chardata"`
						Left   float64 `xml:"xMin,attr"`
						Right  float64 `xml:"xMax,attr"`
						Top    float64 `xml:"yMin,attr"`
						Bottom float64 `xml:"yMax,attr"`
					} `xml:"word"`
				} `xml:"body>doc>page"`
			}
			if err := xml.Unmarshal(bbox, &positioned); err != nil || len(positioned.Pages) != wantPages {
				t.Fatalf("record bounds unavailable: %v", err)
			}
			words := map[string]bool{}
			for _, word := range positioned.Pages[wantPages-1].Words {
				words[word.Text] = true
				if word.Left < 20*72/25.4-1 || word.Right > 190*72/25.4+1 {
					t.Errorf("record text outside horizontal margins: %q", word.Text)
				}
				if word.Top < 22*72/25.4-2 || word.Bottom > 277*72/25.4+1 {
					t.Errorf("record text outside vertical margins: %q", word.Text)
				}
			}
			for _, whole := range []string{"Date", "Weight", "Height", "length", "Head", "circumference", "Recorded", "z-scores", "note", "Measured", "by", "2026-11-23", "2026-11-24", "Unattributed", "punctuation."} {
				if !words[whole] {
					t.Errorf("observed record word split across lines: %q", whole)
				}
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("layout changed the source record")
			}
		})
	}
}
