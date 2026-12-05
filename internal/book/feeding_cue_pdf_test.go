package book

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func localizePDFFixture(t *testing.T, native *NativeSet) {
	t.Helper()
	if err := LocalizeNative(context.Background(), native, aidraft.Disabled); err != nil {
		t.Fatal(err)
	}
}

func currentPDFFixtureOptions(t *testing.T, stored profile.Stored, set Set, native NativeSet, number int) ReaderOptions {
	t.Helper()
	options := parentFixtureOptions(t, stored, set, native, number)
	options.ExpectedChildID = &stored.ChildID
	if number == 2 {
		var err error
		options.Book2Signoff, err = native.Book2SignoffExpectation(set.Book2)
		if err != nil {
			t.Fatal(err)
		}
	}
	return options
}

func TestFeedingCuePDF(t *testing.T) {
	if os.Getenv("BOOK_FEEDING_CUE_PDF") != "1" {
		t.Skip("set BOOK_FEEDING_CUE_PDF=1 for isolated local PDF verification")
	}
	pool := testPool(t)
	defer ShutdownBrowser()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	dir := os.Getenv("BOOK_FEEDING_CUE_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, selected := range []bool{false, true} {
		name := "cleared"
		if selected {
			name = "selected"
		}
		t.Run(name, func(t *testing.T) {
			s := profile.Stored{ChildID: "TEST-FEEDING-CUE-PDF-36", DisplayName: "Fictional Selection Test", DateOfBirth: asOf.AddDate(-3, 0, 0), LanguageID: "en", CreatedBy: "test"}
			if selected {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.FeedingCueConcernField, FlagValue: "Present", Class: "chronic"}}
			}
			if err := profile.Save(ctx, pool, s); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = pool.Exec(context.Background(), `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID)
			})
			s, err := profile.Load(ctx, pool, s.ChildID)
			if err != nil {
				t.Fatal(err)
			}
			set, err := AssembleSet(ctx, pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			n := NativeBindings(s, set)
			localizePDFFixture(t, &n)
			request, err := json.MarshalIndent(n.Books, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+"-requests.json"), request, 0600); err != nil {
				t.Fatal(err)
			}
			result, err := RenderReader(ctx, n.Books[0], currentPDFFixtureOptions(t, s, set, n, 1))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name+".pdf")
			text, _ := parityPDFText(t, path, result.PDF)
			parityPDFBounds(t, path)
			for _, p := range feedingCueSource.Blocks[2:] {
				want := 0
				if selected {
					want = 1
				}
				if count := strings.Count(text, strings.Join(strings.Fields(p.Text), "")); count != want {
					t.Errorf("%s D%d printed %d times, want %d", name, p.D, count, want)
				}
			}
			if strings.Contains(text, "MC-014") || strings.Contains(text, models.FeedingCueConcernField) {
				t.Fatal("internal trigger printed")
			}
			if selected {
				plain, err := exec.Command("pdftotext", "-layout", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				completePage := false
				for _, page := range strings.Split(string(plain), "\f") {
					compact := strings.Join(strings.Fields(page), "")
					complete := true
					for _, p := range feedingCueSource.Blocks[2:] {
						complete = complete && strings.Contains(compact, strings.Join(strings.Fields(p.Text), ""))
					}
					completePage = completePage || complete
				}
				if !completePage {
					t.Fatal("fixed guidance split across pages")
				}
			}
			if err := os.WriteFile(filepath.Join(dir, name+".html"), result.HTML, 0600); err != nil {
				t.Fatal(err)
			}
			paired, err := RenderReader(ctx, n.Books[1], currentPDFFixtureOptions(t, s, set, n, 2))
			if err != nil {
				t.Fatal(err)
			}
			pairedPath := filepath.Join(dir, name+"-book2.pdf")
			pairedText, _ := parityPDFText(t, pairedPath, paired.PDF)
			parityPDFBounds(t, pairedPath)
			for _, p := range feedingCueSource.Blocks[2:] {
				if strings.Contains(pairedText, strings.Join(strings.Fields(p.Text), "")) {
					t.Fatalf("invented Book 2 counterpart for D%d", p.D)
				}
			}
		})
	}
}
