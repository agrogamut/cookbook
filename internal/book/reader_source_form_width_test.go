package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderSourceFormWordsNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, kind := range []string{"adaptive", "screen", "follow-up", "milestones", "vaccination"} {
			t.Run(language+"/"+kind, func(t *testing.T) {
				tracker := TrackerSpec{Title: "Self-care", Parameter: "Adaptive independence", Reference: "Age/function target", Frequency: "Monthly/visit", Columns: []string{"Review date", "Age/function target", "Independent / help / not yet", "Feeding", "dressing", "hygiene", "toilet skills"}, Rows: 4, Widths: []int{12, 19, 19, 12, 14, 12, 12}}
				words := []string{"function", "Independent", "Review", "dressing", "hygiene"}
				cells := 28
				if kind == "screen" {
					tracker.Columns, tracker.Widths = []string{"Daily/weekly", "Family media target", "Actual pattern", "Meal screen", "bedtime screen", "purpose"}, []int{29, 13, 15, 13, 15, 15}
					words, cells = []string{"Daily/weekly", "Family", "Actual", "bedtime", "purpose"}, 24
				}
				if kind == "follow-up" {
					tracker.Columns, tracker.Widths, tracker.Rows = []string{"Review date", "Agreed goal", "Current result", "Parent comment"}, []int{23, 23, 28, 26}, 3
					words, cells = []string{"Review", "Agreed", "Current", "Parent", "comment"}, 12
				}
				blocks := nativeTracker(tracker)
				if kind == "milestones" {
					blocks = nativeSectionRows(Section{TemplateID: "B1-DEV-01", Widths: []int{18, 46, 12, 12, 12}, Rows: []Row{{Label: "Communication", Reference: "Developmental responsiveness and understanding", Note: "Regression in understandable communication"}}})
					words, cells = []string{"Communication", "Developmental", "responsiveness", "understanding", "Regression", "understandable", "communication", "observation", "Observed"}, 3
				}
				if kind == "vaccination" {
					blocks = nativeSectionRows(Section{TemplateID: "B1-VAX-01", Rows: []Row{{Label: "Exact source age", Reference: "Meningococcal Encephalitis"}}})
					words, cells = []string{"Meningococcal", "Encephalitis", "Reaction", "Vaccine"}, 4
				}
				before, _ := json.Marshal(blocks)
				var body strings.Builder
				readerBlocks(&body, blocks, "B1-36", readerTestLocale(t, language))
				pdf, _ := readerNativePDF(t, language, `<section class="reader-module" data-module="B1-36"><table class="reader-context"><tbody>`+body.String()+`</tbody></table></section>`)
				var text []string
				for _, page := range pageBoxes(t, pdf) {
					for _, word := range page.Words {
						text = append(text, word.Text)
						if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 {
							t.Fatalf("form word outside margins: %+v", word)
						}
					}
				}
				for _, want := range words {
					found := false
					for _, got := range text {
						if strings.Contains(got, want) {
							found = true
						}
					}
					if !found {
						t.Errorf("header or source word split: %q, words=%v", want, text)
					}
				}
				if strings.Count(body.String(), `class="write-line"`) != cells {
					t.Fatal("writing cells changed")
				}
				after, _ := json.Marshal(blocks)
				if !bytes.Equal(before, after) {
					t.Fatal("form rendering changed its source")
				}
			})
		}
	}
}

func TestReaderSourceFormLongRows(t *testing.T) {
	tracker := TrackerSpec{Columns: []string{"Review date", "Agreed goal", "Current result", "Parent comment"}, Widths: []int{23, 23, 28, 26}, Prefilled: [][]string{{"2026-11-29", "Exact recorded goal", "", strings.Repeat("Exact recorded observation. ", 100)}}}
	before, _ := json.Marshal(tracker)
	blocks := nativeTracker(tracker)
	var table *bookdocx.Table
	for _, block := range blocks {
		if block.Table != nil {
			table = block.Table
		}
	}
	if table == nil {
		t.Fatal("writing table missing")
	}
	body := readerWritingTable(*table)
	if !strings.Contains(body, "reader-field-value") || strings.Count(body, "Exact recorded observation.") != 100 || strings.Count(body, `class="write-line"`) != 1 {
		t.Fatal("long recorded row or writing cell changed")
	}
	after, _ := json.Marshal(tracker)
	if !bytes.Equal(before, after) {
		t.Fatal("form producer changed source")
	}
}
