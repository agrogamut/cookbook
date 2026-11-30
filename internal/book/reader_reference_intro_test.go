package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func TestReaderReferenceIntroFullFixture(t *testing.T) {
	path := os.Getenv("BOOK_REFERENCE_FIXTURE")
	live := readerLiveRequested(t)
	if path == "" && !live {
		t.Skip("set BOOK_REFERENCE_FIXTURE to the retained assembled source fixture")
	}
	if path != "" && live {
		t.Fatal("choose one reader fixture source")
	}
	var fixture struct {
		Stored profile.Stored
		Set    Set
	}
	var data []byte
	var prepare func(*NativeSet)
	if live {
		stored, set, pool := readerLiveFixture(t)
		fixture.Stored, fixture.Set = stored, set
		prepare = func(n *NativeSet) { readerLiveBindings(t, pool, fixture.Set, n) }
	} else {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := json.Marshal(fixture)
	beforeLive := readerLiveState(fixture.Stored, fixture.Set)
	bindings := NativeBindings(fixture.Stored, fixture.Set)
	if err := NativePhotos(&bindings, fixture.Set); err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(&bindings)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	defer ShutdownBrowser()
	pair := bindings.PairedReferenceExpectation()
	result, err := RenderReader(ctx, bindings.Books[0], ReaderOptions{Book1: &fixture.Set.Book1, Book2: &fixture.Set.Book2, ExpectedBook: 1, ExpectedLanguage: fixture.Set.Book1.Metadata.Language, ExpectedChildID: &fixture.Stored.ChildID, PairedReferences: &pair})
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_REFERENCE_OUTPUT")
	if live {
		dir = t.TempDir()
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for name, contents := range map[string][]byte{"book1.pdf": result.PDF, "book1.html": result.HTML} {
			if err := readerFixtureWrite(live, filepath.Join(dir, name), contents); err != nil {
				t.Fatal(err)
			}
		}
	}
	found := map[string]bool{}
	for i, page := range pageBoxes(t, result.PDF) {
		var words []string
		for _, word := range page.Words {
			if word.YMin < 800 {
				words = append(words, word.Text)
			}
		}
		text := strings.Join(words, " ")
		for heading, first := range map[string]string{"Growth - Weight: Weight": "Age/sex reference interpretation", "Nutrition Ranking": "Active Nutrition Target"} {
			if strings.Contains(text, heading) {
				found[heading] = true
				if !strings.Contains(text, first) {
					t.Errorf("physical page %d: %q separated from %q", i+1, heading, first)
				}
			}
		}
	}
	if len(found) != 2 {
		t.Fatal("source introductions missing")
	}
	after, _ := json.Marshal(fixture)
	if !bytes.Equal(before, after) {
		t.Fatal("reader changed the assembled source")
	}
	if live && beforeLive != readerLiveState(fixture.Stored, fixture.Set) {
		t.Fatal("reader changed in-memory source context")
	}
	if live {
		t.Logf("REFERENCE_FIXTURE fresh in-process assembly PDF sha256=%x", sha256.Sum256(result.PDF))
	} else {
		t.Logf("REFERENCE_FIXTURE sha256=%x PDF sha256=%x", sha256.Sum256(data), sha256.Sum256(result.PDF))
	}
}

func TestReaderReferenceIntroNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, kind := range []string{"tracker", "empty-reference", "empty-intro", "long-reference", "nutrition", "section", "domain", "domain-empty-reference", "domain-long"} {
			t.Run(language+"/"+kind, func(t *testing.T) {
				tracker := TrackerSpec{Title: "TRACKER", Parameter: "EXACT-LABEL", Reference: "FIRST-REFERENCE", Frequency: "EXACT-FREQUENCY", Columns: []string{"DATE", "REFERENCE", "RECORDED"}, Rows: 3}
				first := "FIRST-REFERENCE"
				if kind == "empty-reference" {
					tracker.Reference = ""
					first = tracker.Frequency
				}
				if kind == "empty-intro" {
					tracker.Reference, tracker.Frequency = "", ""
					first = "REFERENCE"
				}
				if kind == "long-reference" {
					tracker.Reference += " " + strings.Repeat("Exact reference detail. ", 170)
				}
				blocks := nativeTracker(tracker)
				heading := "TRACKER: EXACT-LABEL"
				if kind == "nutrition" || kind == "section" {
					blocks = nativeSection(Section{BlockID: "B1-NUTRITION-01", Title: "EXACT-LABEL", Subtitle: "FIRST-REFERENCE", Purpose: "Exact purpose preserved."})
					heading = "B1-NUTRITION-01: EXACT-LABEL"
					if kind == "section" {
						blocks = nativeSection(Section{BlockID: "B1-023", Title: "EXACT-LABEL", Purpose: "FIRST-REFERENCE exact purpose preserved."})
						heading = "B1-023: EXACT-LABEL"
					}
				}
				if strings.HasPrefix(kind, "domain") {
					domain := DailyDomain{ID: "EXACT-DOMAIN", Domain: "Toilet training readiness", Reference: "FIRST-REFERENCE exact source reference", Goal: "FIRST-GOAL exact source goal", RedFlag: "Exact source warning", Referral: "Exact source referral", AILimit: "Exact source limitation"}
					if kind == "domain-empty-reference" {
						domain.Reference, first = "", "FIRST-GOAL"
					}
					if kind == "domain-long" {
						domain.Reference += " " + strings.Repeat("Exact reference detail. ", 170)
					}
					blocks = nativeSection(Section{BlockID: "B1-023", Domains: []DailyDomain{domain}})[1:]
					heading = "EXACT-DOMAIN: Toilet training readiness"
				}
				before, _ := json.Marshal(blocks)
				var body strings.Builder
				readerBlocks(&body, blocks, "B1-13", readerTestLocale(t, language))
				pdf, pages := readerNativePDF(t, language, `<div style="height:225mm">PRECEDING</div><table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
				found := false
				for _, page := range pages {
					text := strings.Join(strings.Fields(page), " ")
					if strings.Contains(text, heading) {
						found = true
						if !strings.Contains(text, first) && !((kind == "long-reference" || kind == "domain-long") && strings.Contains(text, "detail.")) {
							t.Errorf("heading separated from first content: %q", text)
						}
					}
				}
				if !found {
					t.Fatal("heading missing")
				}
				if (kind == "long-reference" || kind == "domain-long") && strings.Count(strings.Join(pages, " "), "detail.") != 170 {
					t.Fatal("long reference lost or duplicated")
				}
				if kind != "nutrition" && kind != "section" && !strings.HasPrefix(kind, "domain") && strings.Count(body.String(), `class="write-line"`) != 9 {
					t.Fatal("writing cells changed")
				}
				for _, page := range pageBoxes(t, pdf) {
					for _, word := range page.Words {
						if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
							t.Fatalf("intro outside body margins: %+v", word)
						}
					}
				}
				after, _ := json.Marshal(blocks)
				if !bytes.Equal(before, after) {
					t.Fatal("intro rendering changed native blocks")
				}
			})
		}
	}
}

func TestReaderReferenceTrackerContinuation(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			tracker := TrackerSpec{Title: "TRACKER", Parameter: "EXACT-LABEL", Reference: "FIRST-REFERENCE", Frequency: "EXACT-FREQUENCY", Columns: []string{"DATE", "REFERENCE", "RECORDED"}}
			for i := range 55 {
				tracker.Prefilled = append(tracker.Prefilled, []string{fmt.Sprintf("ROW-%03d", i), "Exact row reference", ""})
			}
			before, _ := json.Marshal(tracker)
			var body strings.Builder
			readerBlocks(&body, nativeTracker(tracker), "B1-13", readerTestLocale(t, language))
			_, pages := readerNativePDF(t, language, `<div style="height:225mm">PRECEDING</div><table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
			if len(pages) < 3 {
				t.Fatal("long table did not continue")
			}
			all := strings.Join(pages, " ")
			for i := range 55 {
				if strings.Count(all, fmt.Sprintf("ROW-%03d", i)) != 1 {
					t.Fatal("row lost or duplicated")
				}
			}
			for _, page := range pages {
				if strings.Contains(page, "ROW-") && (!strings.Contains(page, "REFERENCE") || !strings.Contains(page, "RECORDED")) {
					t.Fatal("continuation lost column headings")
				}
			}
			if strings.Count(body.String(), `class="write-line"`) != 55 {
				t.Fatal("long table writing cells changed")
			}
			after, _ := json.Marshal(tracker)
			if !bytes.Equal(before, after) {
				t.Fatal("native producer changed tracker source")
			}
		})
	}
}
