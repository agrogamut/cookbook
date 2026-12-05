package book

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func parityPDFText(t *testing.T, path string, pdf []byte) (string, int) {
	t.Helper()
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("qpdf", "--check", path).CombinedOutput(); err != nil {
		t.Fatalf("PDF structure: %v: %s", err, output)
	}
	text, err := exec.Command("pdftotext", "-raw", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(text)), ""), strings.Count(string(text), "\f")
}

func parityPDFBounds(t *testing.T, path string) {
	t.Helper()
	output, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Pages []struct {
			Width  float64 `xml:"width,attr"`
			Height float64 `xml:"height,attr"`
			Words  []struct {
				Text   string  `xml:",chardata"`
				Left   float64 `xml:"xMin,attr"`
				Right  float64 `xml:"xMax,attr"`
				Top    float64 `xml:"yMin,attr"`
				Bottom float64 `xml:"yMax,attr"`
			} `xml:"word"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(output, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Pages) == 0 {
		t.Fatal("no page geometry extracted")
	}
	for i, page := range document.Pages {
		for _, word := range page.Words {
			if word.Left < -1 || word.Top < -1 || word.Right > page.Width+1 || word.Bottom > page.Height+1 {
				t.Errorf("page %d word outside sheet: %q", i+1, word.Text)
			}
		}
	}
}

func TestMainParityNativePDF(t *testing.T) {
	if os.Getenv("BOOK_PARITY_PDF") != "1" {
		t.Skip("set BOOK_PARITY_PDF=1 for same-input main and reader PDF comparison")
	}
	defer ShutdownBrowser()
	root := os.Getenv("BOOK_PARITY_EVIDENCE")
	if root == "" {
		root = t.TempDir()
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				set := paritySet(t, language)
				if number == 2 {
					set = parityBook2(t, language)
				} else {
					set.Book1.Child.AgeMonths = 36
					set.Book1.ConstipationSelected, set.Book1.FoodRefusalSelected = true, true
					set.Book1.ToiletTrainingSelected, set.Book1.BedWettingSelected = true, true
					for i := range set.Book1.Sections {
						switch set.Book1.Sections[i].BlockID {
						case "B1-017", "B1-019", "B1-023", "B1-024":
							paritySelectedSection(&set.Book1.Sections[i])
						}
					}
				}
				dir := filepath.Join(root, language, fmt.Sprintf("book%d", number))
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				input, _ := json.MarshalIndent(set, "", "  ")
				if err := os.WriteFile(filepath.Join(dir, "same-set.json"), input, 0600); err != nil {
					t.Fatal(err)
				}
				before, after := parityBookHTML(t, set, number)
				outputs := map[string]string{}
				pages := map[string]int{}
				for _, mode := range []struct{ name, html string }{{"main", before}, {"reader", after}} {
					ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
					want := `parent page blocked at document/title: unresolved code "PARITY_B2_Metadata_Title"`
					if number == 1 {
						want = `parent page blocked at document/td: unresolved code "PARITY_B1_001_Title"`
						if mode.name == "reader" {
							want = `parent page blocked at B1-01.output.blocks/td: unresolved code "B1-001"`
						}
					}
					if pdf, err := PrintPDF(ctx, []byte(mode.html), Metadata{Language: language}); err == nil || err.Error() != want || len(pdf) != 0 {
						cancel()
						t.Fatalf("public %s rejection = %v, want %s; bytes=%d", mode.name, err, want, len(pdf))
					}
					browser, err := sharedBrowser()
					if err != nil {
						cancel()
						t.Fatal(err)
					}
					pdf, err := printIn(ctx, browser, []byte(mode.html), Metadata{Language: language})
					cancel()
					if err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(dir, mode.name+".pdf")
					outputs[mode.name], pages[mode.name] = parityPDFText(t, path, pdf)
					if mode.name == "reader" {
						parityPDFBounds(t, path)
						if number == 1 {
							formattingTrackerPages(t, path, set.Book1)
						}
					}
				}
				markers := map[string]bool{}
				for _, marker := range printedParityMarkers(t, before) {
					markers[marker] = true
				}
				var mainMissing []string
				native := NativeBindings(profile.Stored{}, set)
				raw, err := json.Marshal(native.Books[number-1])
				if err != nil {
					t.Fatal(err)
				}
				sourceAfter, err := json.MarshalIndent(set, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if string(sourceAfter) != string(input) {
					t.Fatal("same-set source changed during rendering")
				}
				for marker := range markers {
					if strings.HasSuffix(marker, "Stage_Prev_StageName") || strings.HasSuffix(marker, "Stage_Next_StageName") {
						if !strings.Contains(string(sourceAfter), marker) || strings.Contains(outputs["reader"], marker) {
							t.Errorf("source-only stage name changed or printed: %s", marker)
						}
						continue
					}
					rawOnly := marker == "PARITY_B2_SafetySOP_0_EvidenceTitle" || marker == "PARITY_B2_SafetySOP_0_EvidenceAuthority" || marker == "PARITY_B2_SafetySOP_0_EvidenceYear"
					if rawOnly {
						if !strings.Contains(string(raw), marker) || strings.Contains(outputs["reader"], marker) {
							t.Errorf("raw-only field changed or printed: %s", marker)
						}
						continue
					}
					if !strings.Contains(strings.ToLower(outputs["main"]), strings.ToLower(marker)) {
						mainMissing = append(mainMissing, marker)
					}
					if !strings.Contains(outputs["reader"], marker) {
						t.Errorf("reader PDF lost main HTML field: %s", marker)
					}
				}
				sort.Strings(mainMissing)
				receipt := map[string]any{"parent_copy": false, "fixture_scope": "source-marker component comparison", "main_pages": pages["main"], "reader_pages": pages["reader"], "source_fields": len(markers), "main_pdf_missing_fields": mainMissing}
				data, _ := json.MarshalIndent(receipt, "", "  ")
				if err := os.WriteFile(filepath.Join(dir, "receipt.json"), data, 0600); err != nil {
					t.Fatal(err)
				}
				t.Logf("same-input PDF comparison: %s", data)
			})
		}
	}
}

func formattingTrackerPages(t *testing.T, path string, book Book1) {
	t.Helper()
	text, err := exec.Command("pdftotext", "-raw", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(string(text), "\f")
	for _, section := range book.Sections {
		trackers := append([]TrackerSpec(nil), section.Trackers...)
		for _, domain := range section.Domains {
			if domain.Tracker != nil {
				trackers = append(trackers, *domain.Tracker)
			}
		}
		for _, tracker := range trackers {
			if tracker.Alarm == "" {
				continue
			}
			found := false
			for _, page := range pages {
				compact := strings.Join(strings.Fields(page), "")
				if strings.Contains(compact, strings.Join(strings.Fields(tracker.Alarm), "")) {
					found = true
					if !strings.Contains(compact, "Warning:whenthisneedsattention") {
						t.Errorf("%s tracker alarm prints without its warning label", section.BlockID)
					}
				}
			}
			if !found {
				t.Errorf("%s tracker alarm missing", section.BlockID)
			}
		}
	}

}

func TestReaderRestoredWritingFormsNativeOverflow(t *testing.T) {
	defer ShutdownBrowser()
	for _, tc := range []struct{ language, text string }{{"en", "Synthetic source text"}, {"bn", "পরীক্ষামূলক সংশ্লিষ্ট তথ্য"}, {"hi", "परीक्षण हेतु संबंधित जानकारी"}} {
		t.Run(tc.language, func(t *testing.T) {
			var long strings.Builder
			for i := 0; i < 80; i++ {
				fmt.Fprintf(&long, "%s VALUE-%03d 0.005 g\n", tc.text, i)
			}
			block := nativeWritingTable([]string{"Record", "Source reference", "Observation"}, [][]string{{"SYN-001", long.String(), ""}, {"SYN-002", "12.50 g", ""}}, 0)
			pdf, pages := readerNativePDF(t, tc.language, readerTable(*block.Table))
			all := strings.Join(pages, "\n")
			for i := 0; i < 80; i++ {
				if strings.Count(all, fmt.Sprintf("VALUE-%03d", i)) != 1 {
					t.Fatalf("long form lost or repeated record %d", i)
				}
			}
			for i, page := range pages {
				if strings.Contains(page, "VALUE-") && (!strings.Contains(page, "SYN-001") || !strings.Contains(page, "Source reference")) {
					t.Errorf("long form lost record or field identity on page %d", i+1)
				}
			}
			path := filepath.Join(t.TempDir(), "form.pdf")
			parityPDFText(t, path, pdf)
			parityPDFBounds(t, path)
		})
	}
}

func TestNativeMaximumSourceSleepTracker(t *testing.T) {
	sources, err := LoadBlockSources(context.Background(), testPool(t))
	if err != nil {
		t.Fatal(err)
	}
	var sleep MonitoringTemplate
	maximum := 0
	for _, source := range sources.AllMonitoring {
		maximum = max(maximum, len(trackerFromMonitoring(source).Columns))
		if source.TemplateID == "PM-SLEEP-01" {
			sleep = source
		}
	}
	tracker := trackerFromMonitoring(sleep)
	if maximum != 8 || len(tracker.Columns) != maximum || tracker.Rows != 4 {
		t.Fatalf("source maximum changed: maximum=%d sleep=%+v", maximum, tracker)
	}
	blocks := nativeTracker(tracker)
	tables := writableTables(blocks)
	if len(tables) != 1 || len(tables[0].Rows) != 33 {
		t.Fatal("sleep tracker lost source fields or records")
	}
	for i, row := range tables[0].Rows[1:] {
		if row[0] != fmt.Sprint(i/8+1) || row[1] != tracker.Columns[i%8] || row[2] != "" {
			t.Fatalf("source record/field/writing cell changed at %d: %v", i, row)
		}
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			var body strings.Builder
			readerContextStart(&body, tracker.Title, "tracker")
			readerBlocks(&body, blocks, "B1-47", nil, readerBlockContext{language: language})
			body.WriteString("</tbody></table>")
			if got := strings.Count(body.String(), `class="write-line"`); got != 32 {
				t.Fatalf("writing cells = %d, want 32", got)
			}
			pdf, pages := readerNativePDF(t, language, body.String())
			path := filepath.Join(t.TempDir(), "sleep.pdf")
			text, count := parityPDFText(t, path, pdf)
			parityPDFBounds(t, path)
			compact := func(value string) string { return strings.Join(strings.Fields(value), "") }
			for _, field := range tracker.Columns {
				if got := strings.Count(text, compact(field)); got < 4 {
					t.Errorf("source field %q printed %d times, want at least four records", field, got)
				}
			}
			for _, value := range []string{tracker.Title, tracker.Parameter, tracker.Reference, tracker.Frequency, tracker.Alarm, tracker.Review} {
				if !strings.Contains(text, compact(value)) {
					t.Errorf("source context missing: %s", value)
				}
			}
			for i, page := range pages {
				if !strings.Contains(page, tracker.Title) {
					t.Errorf("continuation page %d lost tracker ownership", i+1)
				}
			}
			t.Logf("%s: source PM-SLEEP-01, 8 fields, 4 records, 32 writing cells, %d pages", language, count)
		})
	}
}
