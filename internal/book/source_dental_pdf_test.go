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

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func TestDentalPrivatePDF(t *testing.T) {
	dir := os.Getenv("BOOK_DENTAL_PDF_DIR")
	if dir == "" {
		t.Skip("set BOOK_DENTAL_PDF_DIR for private source-form PDF checks")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, held := range []bool{false, true} {
		s, set := responsiveFixture(t)
		s.LinkedSwallowingConcern = held
		set = heldSet(s, set)
		n := NativeBindings(s, set)
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		// This fixture isolates the two source modules; it is not a full-book acceptance run.
		var nodes []bookdocx.ReaderNode
		for _, node := range doc.Nodes {
			if m := node.Module; m != nil && (dentalTitle(m.Code) != "" || held && m.Code == "B1-03") {
				nodes = append(nodes, node)
			}
		}
		doc.Nodes = nodes
		var native, legacy bytes.Buffer
		if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language}); err != nil {
			t.Fatal(err)
		}
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
			t.Fatal(err)
		}
		for route, body := range map[string][]byte{"native": native.Bytes(), "legacy": legacy.Bytes()} {
			name := fmt.Sprintf("dental-%s-held-%t", route, held)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			pdf, err := PrintPDF(ctx, body, set.Book1.Metadata)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name+".pdf")
			text, pages := parityPDFText(t, path, pdf)
			parityPDFBounds(t, path)
			layout, err := exec.Command("pdftotext", "-layout", path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			joined, warningJoined, toothIntro, visitIntro := false, false, false, false
			for _, page := range strings.Split(string(layout), "\f") {
				p := compact(page)
				if strings.Contains(p, "Parent'sQuestionsandObservations") && strings.Contains(p, "Keeppreviousdentalrecordsandtreatmentdetailstogether.") {
					joined = true
				}
				if strings.Contains(p, "ToothEruptionObservations") && strings.Contains(p, "shouldnotautomaticallybeattributedtoteething.") {
					warningJoined = true
				}
				if strings.Contains(p, "ToothEruptionRecord") && strings.Contains(p, "Tootheruptionistheprocess") {
					toothIntro = true
				}
				if strings.Contains(p, "DentalVisitRecord") && strings.Contains(p, "Regulardentalvisitshelpmonitor") {
					visitIntro = true
				}
			}
			if !joined {
				t.Errorf("%s: dental record reminder separated from questions table", name)
			}
			if !warningJoined {
				t.Errorf("%s: teething warning separated from observations", name)
			}
			if !toothIntro || !visitIntro {
				t.Errorf("%s: dental heading separated from its introduction", name)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".html"), body, 0600); err != nil {
				t.Fatal(err)
			}
			for _, code := range []string{"B1-42", "B1-45"} {
				if !strings.Contains(text, compact(dentalRecordGap(code))) || strings.Contains(text, compact(dentalOriginalGap(code))) {
					t.Errorf("%s: %s input-scope notice is missing or misstates a record", name, code)
				}
				for _, e := range dentalElements(code) {
					if e.Kind == "p" {
						want := e.Text
						if e.Style == "Heading1" {
							want = dentalTitle(code)
						}
						if !strings.Contains(text, compact(want)) {
							t.Errorf("%s: D%d text missing", name, e.D)
						}
					} else {
						for _, row := range e.Rows {
							for _, value := range row {
								if value != "" && !strings.Contains(text, compact(value)) {
									t.Errorf("%s: T%d cell missing %q", name, e.Table, value)
								}
							}
						}
					}
				}
			}
			if held && !strings.Contains(text, compact(models.SwallowingReviewMessage)) {
				t.Fatal("PDF hold missing")
			}
			if strings.Contains(text, "B1-42") || strings.Contains(text, "B1-45") || strings.Contains(text, dentalWordSHA) {
				t.Fatal("internal identity printed")
			}
			t.Logf("COMPONENT_ONLY %s pages=%d sha256=%x", name, pages, sha256.Sum256(pdf))
			if held {
				continue
			}
			stress := bytes.Replace(body, []byte("</head>"), []byte(`<style>.dental-source .dental-reference tbody tr,.dental-source table[data-source$="/T64"] tbody tr{height:52mm}</style></head>`), 1)
			ctx, cancel = context.WithTimeout(context.Background(), 40*time.Second)
			continued, err := PrintPDF(ctx, stress, set.Book1.Metadata)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			continuedPath := filepath.Join(dir, name+"-continued.pdf")
			parityPDFText(t, continuedPath, continued)
			plain, err := exec.Command("pdftotext", "-layout", continuedPath, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			seen, treatmentPages := 0, 0
			for _, page := range strings.Split(string(plain), "\f") {
				text := compact(page)
				if strings.Contains(text, "Lowerjaw(mandible)") && strings.Contains(text, "Upperjaw(maxilla)") {
					seen++
					if !strings.Contains(text, compact(dentalSource.Blocks[3].Text)) {
						t.Fatal("continued eruption table lost general-range qualifier")
					}
				}
				if strings.Contains(text, "Procedure/advice") {
					treatmentPages++
					if !strings.Contains(text, "Recordonlyproceduresactuallyperformedorrecommendationsgivenbythedentist.") {
						t.Fatal("treatment table lost actual-procedure restriction")
					}
				}
			}
			if seen < 3 {
				t.Fatalf("%s: continuation stress did not span reference tables: %d", route, seen)
			}
			if treatmentPages < 2 {
				t.Fatalf("%s: treatment continuation did not span pages: %d", route, treatmentPages)
			}
			t.Logf("PAGINATION_STRESS_ONLY %s continued reference pages=%d sha256=%x", route, seen, sha256.Sum256(continued))
		}
	}
}
