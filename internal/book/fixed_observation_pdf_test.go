package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestObservationSourcePrivatePDF(t *testing.T) {
	if os.Getenv("BOOK_OBSERVATION_PDF") != "1" {
		t.Skip("coordinated private component PDF check")
	}
	originalOutput, outputSet := os.LookupEnv("BOOK_OBSERVATION_OUTPUT")
	t.Cleanup(func() {
		restored, restoredSet := os.LookupEnv("BOOK_OBSERVATION_OUTPUT")
		if restored != originalOutput || restoredSet != outputSet {
			t.Error("observation output environment was not restored")
		}
	})
	t.Setenv("BOOK_OBSERVATION_OUTPUT", "")
	defer ShutdownBrowser()
	dir := os.Getenv("BOOK_OBSERVATION_OUTPUT")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, held := range []bool{false, true} {
		for _, renderer := range []string{"native", "legacy"} {
			t.Run(fmt.Sprintf("%s-held-%t", renderer, held), func(t *testing.T) {
				req, opts, set := observationFixture(t, held)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				var pdf, html []byte
				if renderer == "native" {
					result, err := RenderReader(ctx, req, opts)
					if err != nil {
						t.Fatal(err)
					}
					pdf, html = result.PDF, result.HTML
				} else {
					var out bytes.Buffer
					if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err != nil {
						t.Fatal(err)
					}
					html = out.Bytes()
					var err error
					pdf, err = PrintPDF(ctx, html, set.Book1.Metadata)
					if err != nil {
						t.Fatal(err)
					}
				}
				name := fmt.Sprintf("component-%s-held-%t", renderer, held)
				path := filepath.Join(dir, name+".pdf")
				text, pages := parityPDFText(t, path, pdf)
				parityPDFBounds(t, path)
				pageText, err := exec.Command("pdftotext", "-layout", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				for _, page := range strings.Split(string(pageText), "\f") {
					page = compact(page)
					if strings.Contains(page, compact("Prematurity, chronic illness")) && !strings.Contains(page, compact("A single measurement does not establish a diagnosis.")) {
						t.Fatal("assessment limitation stranded on another page")
					}
					if strings.Contains(page, compact("BMI = Weight")) && !strings.Contains(page, compact("measurement conversion must be applied")) {
						t.Fatal("BMI calculation separated from conversion caveat")
					}
				}
				bounds, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
				if err != nil || !bytes.Contains(bytes.ToLower(bounds), []byte(">approximate</word>")) {
					t.Fatal("observation heading splits within a word")
				}
				if err := os.WriteFile(filepath.Join(dir, name+".html"), html, 0600); err != nil {
					t.Fatal(err)
				}
				for _, want := range []string{"A. Bowel Movement Record", "B. Urination and Bed-Wetting Record", "Withholding or soiling", "Daytime urinary pattern", "BMI = Weight (kg) ÷ [Height (m) × Height (m)]", "A single measurement does not establish a diagnosis."} {
					if !strings.Contains(strings.ToLower(text), strings.ToLower(compact(want))) {
						t.Errorf("PDF lost%q", want)
					}
				}
				for _, bad := range []string{observationReferenceGap, observationInputGap, "6.4–11.7", "18.2 (boys)", "3rd–97th percentile envelope", "B1-09", "B1-39"} {
					if strings.Contains(text, compact(bad)) {
						t.Errorf("unreleased reference%q", bad)
					}
				}
				t.Logf("COMPONENT_ONLY %s pages=%d sha256=%x", name, pages, sha256.Sum256(pdf))
			})
		}
	}
	t.Run("explicit-legacy-unbound", func(t *testing.T) {
		req, opts, _ := observationFixture(t, false)
		removeObservationSources(&req, "B1-09", "B1-39")
		opts.Book1SourceContract = Book1SourceLegacyUnbound
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		mixed, err := RenderReader(ctx, req, opts)
		if err == nil || err.Error() != "oral source claim requires current source contract" || !reflect.DeepEqual(mixed, ReaderResult{}) {
			t.Fatalf("mixed legacy source claim was not rejected without output: %v", err)
		}
		legacy := oralSourceFreeRequest(t)
		doc, err := bookdocx.ReadContent(ctx, legacy)
		if err != nil {
			t.Fatal(err)
		}
		if observationSourceClaimed(doc) || oralSourceClaimed(doc) {
			t.Fatal("legacy fixture contains current source claims")
		}
		if err := validateObservationSource(doc, opts); err != nil {
			t.Fatalf("source-free legacy observation rejected: %v", err)
		}
		result, err := RenderReader(ctx, legacy, opts)
		if err != nil || len(result.PDF) == 0 {
			t.Fatalf("explicit legacy PDF rejected: %v", err)
		}
	})
}
