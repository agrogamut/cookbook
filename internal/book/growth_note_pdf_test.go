package book

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func growthNoteControl(t *testing.T) (bookdocx.Request, ReaderOptions, []GrowthRow) {
	t.Helper()
	s, set := responsiveFixture(t)
	measurements := []profile.GrowthMeasurement{
		{MeasuredOn: set.AsOf, Interpretation: "Parent note control <text> & punctuation.", MeasuredBy: "Parent"},
		{MeasuredOn: set.AsOf.AddDate(0, 0, -1), Interpretation: "Unattributed note control."},
	}
	rows := growthRows(measurements)
	set.Book1.Sections = []Section{{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Growth note control (test record)", Growth: rows}}
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	request := n.Books[0]
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	source, _ := growthLogParts(request.Modules["B1-13"])
	if !reflect.DeepEqual(source, growthLogBlocks()) {
		t.Fatal("recorded notes changed the fixed Word form")
	}
	return request, options, rows
}

func TestGrowthNoteSameRecordPDF(t *testing.T) {
	if os.Getenv("BOOK_GROWTH_NOTE_PDF") != "1" {
		t.Skip("set BOOK_GROWTH_NOTE_PDF=1 for same-record native and legacy PDF checks")
	}
	defer ShutdownBrowser()
	request, options, rows := growthNoteControl(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	native, err := RenderReader(ctx, request, options)
	if err != nil {
		t.Fatal(err)
	}
	var legacyHTML bytes.Buffer
	if err := RenderHTML(&legacyHTML, Kind1, options.Book1.Metadata, *options.Book1); err != nil {
		t.Fatal(err)
	}
	legacy, err := PrintPDF(ctx, legacyHTML.Bytes(), options.Book1.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_GROWTH_NOTE_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	input, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "controlled-record.json"), input, 0600); err != nil {
		t.Fatal(err)
	}
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, code := range []string{"B1-09", "B1-11", "B1-13"} {
		modules := compactHTMLNodes(t, string(native.HTML), func(n *html.Node) bool {
			for _, attr := range n.Attr {
				if attr.Key == "data-module" && attr.Val == code {
					return true
				}
			}
			return false
		})
		if len(modules) != 1 {
			t.Fatalf("expected one growth module %s, got %d", code, len(modules))
		}
		for _, row := range rows {
			if strings.Count(compact(compactNodeText(modules[0])), compact(row.Interpretation)) != 1 {
				t.Fatalf("%s changed or duplicated the recorded note %q", code, row.Interpretation)
			}
		}
	}
	for name, data := range map[string][]byte{"native": native.PDF, "legacy": legacy} {
		path := filepath.Join(dir, name+".pdf")
		text, _ := parityPDFText(t, path, data)
		parityPDFBounds(t, path)
		if !strings.Contains(strings.ToLower(text), "recordednote") || strings.Contains(strings.ToLower(text), "cliniciannote") {
			t.Fatalf("%s PDF assigns unsupported authorship", name)
		}
		wantCopies := 1
		if name == "native" {
			wantCopies = 3
		}
		for _, row := range rows {
			if strings.Count(text, compact(row.Interpretation)) != wantCopies {
				t.Fatalf("%s PDF changed or duplicated the recorded note %q, want %d copies", name, row.Interpretation, wantCopies)
			}
		}
		pages, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		if name == "native" {
			reminder := compact(fixedGuidanceSource[332].Text)
			if strings.Count(compact(string(pages)), reminder) != 1 {
				t.Fatal("portion reminder missing or duplicated")
			}
			for _, page := range strings.Split(string(pages), "\f") {
				if !strings.Contains(compact(page), reminder) {
					continue
				}
				for d := 323; d <= 328; d++ {
					if !strings.Contains(compact(page), compact(fixedGuidanceSource[d].Text)) {
						t.Fatalf("portion reminder separated from retained guidance D%d", d)
					}
				}
			}
		}
		found := false
		for i, page := range strings.Split(string(pages), "\f") {
			if !strings.Contains(compact(page), compact(rows[0].Interpretation)) {
				continue
			}
			if !strings.Contains(strings.ToLower(compact(page)), "recordednote") || !strings.Contains(compact(page), compact(rows[1].Interpretation)) {
				t.Fatalf("%s notes separated from their neutral heading", name)
			}
			number := strconv.Itoa(i + 1)
			if output, err := exec.CommandContext(ctx, "qpdf", path, "--pages", ".", number, "--", filepath.Join(dir, name+"-page-"+number+".pdf")).CombinedOutput(); err != nil {
				t.Fatalf("extract %s page: %v %s", name, err, output)
			}
			if output, err := exec.CommandContext(ctx, "pdftoppm", "-f", number, "-l", number, "-scale-to", "1600", "-png", "-singlefile", path, filepath.Join(dir, name+"-page-"+number)).CombinedOutput(); err != nil {
				t.Fatalf("capture %s page: %v %s", name, err, output)
			}
			found = true
		}
		if !found {
			t.Fatalf("%s recorded note page missing", name)
		}
	}
}
