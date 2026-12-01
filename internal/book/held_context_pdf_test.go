package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/models"
)

func TestHeldContextPrivatePDF(t *testing.T) {
	if os.Getenv("BOOK_HELD_CONTEXT_PDF") != "1" {
		t.Skip("coordinated private component PDF check")
	}
	defer ShutdownBrowser()
	dir := os.Getenv("BOOK_HELD_CONTEXT_OUTPUT")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, held := range []bool{false, true} {
		s, set := heldContextFixture(t)
		s.LinkedSwallowingConcern = held
		set = heldContextTestProjection(t, s, set)
		n := NativeBindings(s, set)
		pair := n.PairedReferenceExpectation()
		wantPair := "available"
		if held {
			wantPair = "held"
		}
		if pair.State != wantPair {
			t.Fatalf("paired outcome %q, want %q", pair.State, wantPair)
		}
		for book, req := range n.Books {
			if book == 1 {
				continue
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
			if err := validatePairedReferences(req.RecipeReferences, options); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			result, err := RenderReader(ctx, req, options)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			name := fmt.Sprintf("component-native-held-%t-book%d", held, book+1)
			path := filepath.Join(dir, name+".pdf")
			text, pages := parityPDFText(t, path, result.PDF)
			parityPDFBounds(t, path)
			if err := os.WriteFile(filepath.Join(dir, name+".html"), result.HTML, 0600); err != nil {
				t.Fatal(err)
			}
			if held {
				for _, bad := range []string{"Meal-wise feeding plan", "detailed recipe stays in Book 2", "are scored against", "Allergen information is shown with each recipe", "behind every recipe in this book"} {
					if strings.Contains(text, compact(bad)) {
						t.Errorf("%s: retained%s", name, bad)
					}
				}
				if !strings.Contains(text, compact(models.SwallowingReviewMessage)) {
					t.Error("PDF hold missing")
				}
				if book == 0 {
					for _, want := range []string{heldScopeExpected, set.Book1.Sections[0].Stage.Current.TextureMinimum, set.Book1.Sections[0].Stage.Current.HygieneRule, "Meals, if breastfed", "Meals, if not breastfed"} {
						if !strings.Contains(text, compact(want)) {
							t.Errorf("PDF lost%s", want)
						}
					}
				}
			} else if !strings.Contains(text, compact("Meal-wise feeding plan")) || strings.Contains(text, compact(heldScopeExpected)) {
				t.Error("ordinary PDF changed")
			}
			t.Logf("COMPONENT_ONLY %s pages=%d sha256=%x", name, pages, sha256.Sum256(result.PDF))
		}
	}
	for _, renderer := range []string{"native", "legacy"} {
		t.Run("continued-"+renderer, func(t *testing.T) {
			s, set := heldContextFixture(t)
			s.LinkedSwallowingConcern = true
			set = heldSet(s, set)
			sec := set.Book1.Sections[0]
			stage := *sec.Stage.Current
			// Synthetic pagination stress is separate from the exact source-row probe above.
			stage.HygieneRule = strings.Repeat("SYNTHETIC-CONTINUED-ROW ", 500)
			page := *sec.Stage
			page.Current = &stage
			sec.Stage = &page
			var pdf []byte
			if renderer == "native" {
				var body strings.Builder
				readerBlocks(&body, nativeSection(sec), "B1-19", readerTestLocale(t, "en"))
				pdf, _ = readerNativePDF(t, "en", `<table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
			} else {
				set.Book1.Sections = []Section{sec}
				var html bytes.Buffer
				if err := RenderHTML(&html, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				var err error
				pdf, err = PrintPDF(ctx, html.Bytes(), set.Book1.Metadata)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, "component-continued-"+renderer+".pdf")
			parityPDFText(t, path, pdf)
			parityPDFBounds(t, path)
			plain, err := exec.Command("pdftotext", "-layout", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			for i, page := range strings.Split(string(plain), "\f") {
				if !strings.Contains(page, "SYNTHETIC-CONTINUED-ROW") {
					continue
				}
				seen++
				for _, want := range []string{heldScopeExpected, stage.DisplayAge, stage.ReviewStatus, "36-59 months"} {
					if !strings.Contains(strings.ToLower(compact(page)), strings.ToLower(compact(want))) {
						t.Errorf("%s continuation%d missing scope/age/status %q", renderer, i+1, want)
					}
				}
			}
			if seen < 2 {
				t.Fatal("fixture did not exercise physical continuation")
			}
			t.Logf("COMPONENT_ONLY continued-%s pages-with-row=%d sha256=%x", renderer, seen, sha256.Sum256(pdf))
		})
	}
}
