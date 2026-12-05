package book

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func calculatedFixture() (profile.Stored, Book1, Book2) {
	no, weight, height, score := false, 12.0, 87.0, 9.123456
	s := profile.Stored{DateOfBirth: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), Sex: "female", Growth: []profile.GrowthMeasurement{{MeasuredOn: time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC), WeightKg: &weight, HeightCm: &height, WeightForAgeZ: &score, MeasurementPosition: "standing", Edema: &no}}}
	b1, b2 := recordedParentBooks()
	b1.Child.DateOfBirth, b1.Child.Sex = "2020-01-01", s.Sex
	for i := range b1.Sections {
		if b1.Sections[i].BlockID == "B1-003" {
			b1.Sections[i].Growth = growthRows(s.Growth)
		}
	}
	attachCalculatedGrowth(&b1, s)
	return s, b1, b2
}

func TestCalculatedGrowthRenderingPreservesRecordedValues(t *testing.T) {
	s, b1, b2 := calculatedFixture()
	before, _ := json.Marshal(s)
	n := NativeBindings(s, Set{Book1: b1, Book2: b2})
	blocks := n.Books[0].Modules["B1-09"].Blocks
	if len(blocks) < 2 {
		t.Fatal("derived blocks missing")
	}
	for _, cell := range nativeBlockCells(blocks, nativeModulePath(1, "B1-09")) {
		binding := n.fallback.Bindings[cell.Path]
		if strings.Contains(*cell.Value, "Derived WHO") && (binding.Identity == nil || !binding.Identity.Passthrough) {
			t.Fatal("derived output reaches translation")
		}
	}
	var out bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&out, Kind1, b1.Metadata, b1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Derived WHO growth calculations", "who-growth-lms-restricted-v1", "weight for age", "head circumference missing", "b776d8a12b1c97369c748b561159fd2ec4f4db58"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("legacy output missing", want)
		}
	}
	after, _ := json.Marshal(s)
	if string(before) != string(after) || *s.Growth[0].WeightForAgeZ != 9.123456 {
		t.Fatal("entered score changed")
	}
}

func TestCalculatedGrowthRejectsTampering(t *testing.T) {
	_, b1, b2 := calculatedFixture()
	options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
	doc := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-09", Content: bookdocx.Module{Blocks: calculatedGrowthBlocks(b1)}}}}}
	doc.Book = 1
	if err := validateCalculatedGrowth(doc, options); err != nil {
		t.Fatal(err)
	}
	doc.Nodes[0].Module.Content.Blocks[1].Table.Rows[1][2] = "0.00"
	if err := validateCalculatedGrowth(doc, options); err == nil {
		t.Fatal("modified score accepted")
	}
	doc.Nodes[0].Module.Content.Blocks = nil
	if err := validateCalculatedGrowth(doc, options); err == nil {
		t.Fatal("deleted calculation accepted")
	}
	doc.Nodes[0].Module.Content.Blocks = calculatedGrowthBlocks(b1)
	for i := range b1.Sections {
		if b1.Sections[i].BlockID == calculatedGrowthID {
			b1.Sections[i].GrowthCalculations[0].Result.InputSHA256 = "stale"
		}
	}
	if err := validateCalculatedGrowth(doc, options); err == nil {
		t.Fatal("stale source hash accepted")
	}
}

func currentCalculatedFixture(t *testing.T) (profile.Stored, Set, bookdocx.Request, ReaderOptions) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	source, _, _ := calculatedFixture()
	s.Sex, s.DateOfBirth, s.Growth = source.Sex, source.DateOfBirth, source.Growth
	set.Book1.Child.Sex, set.Book1.Child.DateOfBirth = s.Sex, "2020-01-01"
	set.Book2.Child = set.Book1.Child
	set.Book1.Sections = []Section{{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Recorded measurements", Callout: &Callout{Heading: "What is a z-score?", Body: historicalGrowthLegend}, Growth: growthRows(s.Growth)}}
	attachCalculatedGrowth(&set.Book1, s)
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	return s, set, n.Books[0], ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
}

func TestCalculatedGrowthCurrentReaderPipeline(t *testing.T) {
	_, set, req, options := currentCalculatedFixture(t)
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePreparedObservationSource(prepared, options, true); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Derived WHO growth") || !strings.Contains(out.String(), "reference version was not recorded") {
		t.Fatal("calculation or historical provenance legend lost")
	}

	assertCalculatedGrowthHTMLRecords(t, set.Book1, out.String(), true)
	var legacy bytes.Buffer
	if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
		t.Fatal(err)
	}
	assertCalculatedGrowthHTMLRecords(t, set.Book1, legacy.String(), false)
}

func calculatedGrowthExpectedRows(b Book1) [][]string {
	var rows [][]string
	for _, section := range b.Sections {
		if section.BlockID == calculatedGrowthID {
			rows = append(rows, section.CalculatedGrowthRows()...)
		}
	}
	return rows
}

func assertCalculatedGrowthHTMLRecords(t *testing.T, b Book1, output string, native bool) {
	t.Helper()
	assertCalculatedGrowthScope(t, fixedGuidanceText(t, output))
	records := compactHTMLNodes(t, output, func(node *html.Node) bool {
		if native {
			return node.Data == "div" && compactClass(node, "reader-short-record") && strings.Contains(compactNodeText(node), "Reference rows")
		}
		return node.Data == "table" && compactClass(node, "calculated-growth-record")
	})
	rows := calculatedGrowthExpectedRows(b)
	if len(rows) == 0 || len(records) != len(rows) {
		t.Fatalf("native=%t: got %d separate calculation records, want %d", native, len(records), len(rows))
	}
	for index, record := range records {
		if native {
			for child := record.FirstChild; child != nil; child = child.NextSibling {
				if child.Data == "table" {
					record = child
					break
				}
			}
		}
		var heading string
		for child := record.FirstChild; child != nil; child = child.NextSibling {
			if child.Data == "thead" {
				heading = strings.TrimSpace(compactNodeText(child))
			}
		}
		row := rows[index]
		want := [][]string{{"Indicator", row[1]}, {"Derived z", row[2]}, {"Percentile", row[3]}, {"Status", row[4]}, {"Reference rows", row[5]}}
		if heading != "Visit: "+row[0] || !reflect.DeepEqual(compactRows(record), want) {
			t.Fatalf("native=%t record %d: visit, score or complete source association changed: %q, %q", native, index, heading, compactRows(record))
		}
	}
}

func assertCalculatedGrowthScope(t *testing.T, output string) {
	t.Helper()
	text := strings.Join(strings.Fields(output), "")
	for _, want := range []string{"Derived WHO results, where available, appear separately with their reference sources.", "No growth-trend interpretation or classification is calculated."} {
		if !strings.Contains(text, strings.Join(strings.Fields(want), "")) {
			t.Errorf("calculated output lost scope %q", want)
		}
	}
	for _, stale := range []string{"Reference-system selection remains unavailable.", "No new percentile, z-score, growth trend or classification is calculated for this child."} {
		if strings.Contains(text, strings.Join(strings.Fields(stale), "")) {
			t.Errorf("calculated output contains stale scope %q", stale)
		}
	}
}

func TestCalculatedGrowthRejectsTransplantedValidSnapshots(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Book1, profile.Stored)
	}{
		{"child date", func(b *Book1, _ profile.Stored) { b.Child.DateOfBirth = "2021-01-01" }},
		{"child sex", func(b *Book1, _ profile.Stored) { b.Child.Sex = "male" }},
		{"child name", func(b *Book1, _ profile.Stored) { b.Child.DisplayName = "Other child" }},
		{"same birth different visit", func(b *Book1, s profile.Stored) {
			weight := 19.0
			s.Growth[0].WeightKg = &weight
			for i := range b.Sections {
				if b.Sections[i].BlockID == calculatedGrowthID {
					b.Sections[i].GrowthCalculations = profile.CalculateGrowth(s)
				}
			}
		}},
		{"other birth valid calculation", func(b *Book1, s profile.Stored) {
			s.DateOfBirth = s.DateOfBirth.AddDate(0, 1, 0)
			for i := range b.Sections {
				if b.Sections[i].BlockID == calculatedGrowthID {
					b.Sections[i].GrowthCalculations = profile.CalculateGrowth(s)
				}
			}
		}},
		{"recorded visit", func(b *Book1, _ profile.Stored) { b.Sections[0].Growth[0].WeightKg = "19.0 kg" }},
		{"deleted derived section", func(b *Book1, _ profile.Stored) { b.Sections = b.Sections[:1] }},
		{"deserialized model", func(b *Book1, _ profile.Stored) {
			raw, _ := json.Marshal(b)
			var copied Book1
			_ = json.Unmarshal(raw, &copied)
			*b = copied
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, set, req, options := currentCalculatedFixture(t)
			tc.change(&set.Book1, s)
			options.Book1 = &set.Book1
			for _, section := range set.Book1.Sections {
				for _, visit := range section.GrowthCalculations {
					if !visit.Valid() {
						t.Fatal("test must use valid standalone calculation")
					}
				}
			}
			if err := validateCalculatedGrowthBook(&set.Book1); err == nil {
				t.Fatal("source transplant accepted")
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
				t.Fatal("transplant reached legacy HTML")
			}
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PrepareParentReader(doc, options); err == nil {
				t.Fatal("transplant reached prepared reader")
			}
			if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
				t.Fatal("transplant reached native HTML")
			}
			result, err := RenderReader(context.Background(), req, options)
			if err == nil || len(result.HTML)+len(result.PDF)+len(result.DOCX) != 0 {
				t.Fatal("transplant reached native output")
			}
		})
	}
}

func TestCalculatedGrowthActualAssembly(t *testing.T) {
	pool := testPool(t)
	s, _, _, _ := currentCalculatedFixture(t)
	asOf := time.Date(2022, 1, 2, 0, 0, 0, 0, time.UTC)
	s.LanguageID, s.DietType = "en", "Vegetarian"
	before, _ := json.Marshal(s.Growth)
	set, err := AssembleSet(context.Background(), pool, s, asOf)
	if err != nil {
		t.Fatal(err)
	}
	b := set.Book1
	if err := validateCalculatedGrowthBook(&b); err != nil {
		t.Fatal(err)
	}

	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "reference version was not recorded") || !strings.Contains(out.String(), "Derived WHO growth") {
		t.Fatal("assembled provenance or scores missing")
	}
	assertCalculatedGrowthHTMLRecords(t, b, out.String(), true)
	var legacy bytes.Buffer
	if err := RenderHTML(&legacy, Kind1, b.Metadata, b); err != nil {
		t.Fatal(err)
	}
	assertCalculatedGrowthHTMLRecords(t, b, legacy.String(), false)
	after, _ := json.Marshal(s.Growth)
	if !bytes.Equal(before, after) {
		t.Fatal("assembly changed recorded growth")
	}
	if root := os.Getenv("GROWTH_CALCULATION_PDF_DIR"); root != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		defer cancel()
		result, err := RenderReader(ctx, n.Books[0], options)
		if err != nil {
			t.Fatal(err)
		}
		if raw, err := PrintPDF(ctx, legacy.Bytes(), b.Metadata); err == nil || len(raw) != 0 {
			t.Fatal("unbound legacy HTML accepted source claims")
		}
		pairResult, err := RenderLegacyPair(ctx, set, pair)
		if err != nil {
			t.Fatal(err)
		}
		pdf := pairResult[0].PDF
		for name, data := range map[string][]byte{"assembled-native.pdf": result.PDF, "assembled-native.html": result.HTML, "assembled-legacy.pdf": pdf, "assembled-legacy.html": legacy.Bytes()} {
			if len(data) == 0 {
				t.Fatal("empty", name)
			}
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(name, ".pdf") {
				path := filepath.Join(root, name)
				parityPDFText(t, path, data)
				parityPDFBounds(t, path)
				assertWHOChartTitlePages(t, ctx, path, n.Books[0].Modules["B1-10"].Blocks)
				extracted, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				assertCalculatedGrowthScope(t, string(extracted))
				for _, section := range b.Sections {
					if section.BlockID != calculatedGrowthID {
						continue
					}
					headers := section.CalculatedGrowthHeaders()
					for _, row := range section.CalculatedGrowthRows() {
						want := "Visit:" + row[0]
						for i := 1; i < len(row); i++ {
							want += headers[i] + row[i]
						}
						want = strings.Join(strings.Fields(want), "")
						occurrences := 0
						for _, page := range strings.Split(string(extracted), "\f") {
							occurrences += strings.Count(strings.Join(strings.Fields(page), ""), want)
						}
						if occurrences != 1 {
							t.Errorf("%s: complete %s record with reference rows occurs on one page %d times, want 1", name, row[1], occurrences)
						}
					}
				}
			}
		}
	}
}
