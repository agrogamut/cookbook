package book

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestSwallowingGuidancePrivatePDF(t *testing.T) {
	if os.Getenv("BOOK_SWALLOWING_PDF") != "1" {
		t.Skip("set BOOK_SWALLOWING_PDF=1 only in the coordinated private PDF window")
	}
	defer ShutdownBrowser()
	input, err := os.ReadFile(os.Getenv("BOOK_SWALLOWING_FIXTURE"))
	if err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("BOOK_SWALLOWING_FIXTURE_SHA256"); expected == "" || fmt.Sprintf("%x", sha256.Sum256(input)) != expected {
		t.Fatal("private provider snapshot must match its frozen hash")
	}
	var fixture struct {
		Stored profile.Stored
		Set    Set
	}
	if err := json.Unmarshal(input, &fixture); err != nil {
		t.Fatal(err)
	}
	cp, _, err := fixture.Stored.ToChildProfile(fixture.Set.AsOf)
	if err != nil || fixture.Stored.DisplayName != "Fictional Pair Review Child" || len(fixture.Set.Book1.Sections) == 0 || fixture.Set.Book1.Metadata.Language != "en" || cp.AgeMonths != fixture.Set.Book1.Child.AgeMonths || fixture.Stored.HasRecordedSwallowingConcern() {
		t.Fatal("expected an assembled English provider snapshot without a recorded swallowing concern")
	}
	dir := os.Getenv("BOOK_SWALLOWING_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "input-fixture.json"), input, 0600); err != nil {
		t.Fatal(err)
	}
	for _, selected := range []bool{false, true} {
		name := "unselected"
		s := fixture.Stored
		if selected {
			name = "selected"
			s.Conditions = append(append([]profile.ClinicalCondition(nil), s.Conditions...), profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "chronic"})
		}
		set := parentFixtureHeldSet(s, fixture.Set)
		n := NativeBindings(s, set)
		localizePDFFixture(t, &n)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		result, err := RenderReader(ctx, n.Books[0], currentPDFFixtureOptions(t, s, set, n, 1))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+".pdf")
		text, pages := parityPDFText(t, path, result.PDF)
		parityPDFBounds(t, path)
		if err := os.WriteFile(filepath.Join(dir, name+".html"), result.HTML, 0600); err != nil {
			t.Fatal(err)
		}
		compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
		for _, p := range swallowingSource.Blocks[2:] {
			count := strings.Count(text, compact(p.Text))
			want := 0
			if selected {
				want = 1
			}
			if count != want {
				t.Errorf("%s D%d printed %d times, want %d", name, p.D, count, want)
			}
		}
		if strings.Contains(text, "MC-013") {
			t.Fatal("internal source code printed")
		}
		plain, err := exec.Command("pdftotext", "-layout", path, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		sourcePage := 0
		if selected {
			for i, page := range strings.Split(string(plain), "\f") {
				if !strings.Contains(compact(page), "SuspectedSwallowingDifficulty") {
					continue
				}
				sourcePage = i + 1
				for _, p := range swallowingSource.Blocks[2:] {
					if !strings.Contains(compact(page), compact(p.Text)) {
						t.Errorf("D%d moved off the complete guidance page", p.D)
					}
				}
			}
			if sourcePage == 0 {
				t.Fatal("source heading missing from PDF")
			}
		}
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), plain, 0600); err != nil {
			t.Fatal(err)
		}
		receipt, err := json.MarshalIndent(map[string]any{
			"classification": "private layout probe over assembled provider snapshot, not a new engine run or parent copy",
			"fixture_sha256": fmt.Sprintf("%x", sha256.Sum256(input)), "selected": selected,
			"pdf_sha256": fmt.Sprintf("%x", sha256.Sum256(result.PDF)), "pages": pages,
			"word_sha256": swallowingWordSHA, "source_range": "D251-D275",
			"source_page":                 sourcePage,
			"raw_concern_label_elsewhere": strings.Contains(text, "Dysphagia_Suspected"),
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+"-receipt.json"), receipt, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
