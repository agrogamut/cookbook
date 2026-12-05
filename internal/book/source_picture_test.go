package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image/jpeg"
	"math"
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
)

func responsiveFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	s := profile.Stored{DisplayName: "Fictional Pair Review Child", DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC), LanguageID: "en"}
	cp, _, err := s.ToChildProfile(asOf)
	if err != nil || cp.AgeMonths != 36 {
		t.Fatalf("fixture completed age: %d %v", cp.AgeMonths, err)
	}
	child := ChildSummary{DisplayName: s.DisplayName, DateOfBirth: s.DateOfBirth.Format("2006-01-02"), AgeMonths: cp.AgeMonths, AgeLabel: "36 months"}
	meta := Metadata{Language: "en", GenerationDate: asOf, Title: "Parent book", BookVersion: "exploratory fixture"}
	return s, Set{AsOf: asOf, Book1: Book1{Child: child, Metadata: meta}, Book2: Book2{Child: child, Metadata: meta}}
}

func TestResponsiveSourceProvenance(t *testing.T) {
	if len(responsiveWord) != 59 || responsiveWord[0].D != 362 || responsiveWord[58].D != 420 {
		t.Fatal("source boundary changed")
	}
	blocks := responsiveSourceBlocks(36)
	if len(blocks) != 22 {
		t.Fatalf("source blocks = %d, want 20 nonempty elements and two pictures", len(blocks))
	}
	for i, picture := range responsivePictures {
		b := blocks[i+1]
		if b.Image == nil || fmt.Sprintf("%x", sha256.Sum256(b.Image.Data)) != picture.sha {
			t.Fatal("original image bytes changed")
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b.Image.Data))
		want := [][2]int{{500, 485}, {496, 494}}[i]
		if err != nil || cfg.Width != want[0] || cfg.Height != want[1] {
			t.Fatalf("original pixel dimensions: %+v %v", cfg, err)
		}
		if delta := b.Image.HeightTwips*cfg.Width - b.Image.WidthTwips*cfg.Height; delta < -cfg.Width/2 || delta > cfg.Width/2 {
			t.Fatal("document image dimensions distort the original aspect ratio")
		}
		if !strings.HasSuffix(b.Source, "/page12/object"+picture.object) {
			t.Fatal("picture lost its actual source placement")
		}
	}
	for _, original := range responsiveWord[1:] {
		if original.Text == "" {
			continue
		}
		found := false
		for _, b := range blocks {
			if !strings.HasSuffix(b.Source, "/D"+strconv.Itoa(original.D)) {
				continue
			}
			found = true
			if original.Kind == "p" && !reflect.DeepEqual(b.Paragraph.Runs, original.Runs) {
				t.Fatalf("source paragraph D%d changed", original.D)
			}
			if original.Kind == "tbl" {
				if !b.Table.Header || b.Table.Writable || len(b.Table.Rows) != len(original.Rows) {
					t.Fatalf("table D%d changed", original.D)
				}
				for ri, row := range original.Rows {
					for ci, cell := range row.Cells {
						if b.Table.Rows[ri][ci] != cell.Text {
							t.Fatalf("table D%d cell %d/%d changed", original.D, ri+1, ci+1)
						}
					}
				}
			}
		}
		if !found {
			t.Fatalf("source D%d missing", original.D)
		}
	}
}

func TestResponsiveSourceAgeAndPreservation(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, age := range []int{0, 23, 24, 36, 47, 48, 120} {
			t.Run(fmt.Sprintf("%s/%d", language, age), func(t *testing.T) {
				_, set := responsiveFixture(t)
				set.Book1.Child.AgeMonths = age
				provider := nativeText("Synthetic provider warning retained exactly")
				photo := nativeText("Existing photograph module")
				n := NativeSet{Books: [2]bookdocx.Request{{Language: language, Modules: map[string]bookdocx.Module{"B1-28": {Blocks: []bookdocx.Block{provider}}, "B1-01": {Blocks: []bookdocx.Block{photo}}}}, {Modules: map[string]bookdocx.Module{"B2-09": {Gap: "Held"}}}}}
				before, _ := json.Marshal(n.Books[1])
				n.nativeResponsiveSource(set)
				if !reflect.DeepEqual(n.Books[0].Modules["B1-28"].Blocks[0], provider) || !reflect.DeepEqual(n.Books[0].Modules["B1-01"].Blocks[0], photo) {
					t.Fatal("provider warning or user photo module changed")
				}
				after, _ := json.Marshal(n.Books[1])
				if !bytes.Equal(before, after) {
					t.Fatal("source pictures changed held recipe output")
				}
				source, _ := responsiveParts(n.Books[0].Modules["B1-28"])
				count := 0
				for _, b := range source {
					if b.Image != nil {
						count++
					}
				}
				want := 0
				if language == "en" && age >= 24 && age <= 47 {
					want = 2
				}
				if count != want || language != "en" && len(source) != 0 {
					t.Fatalf("inapplicable source/image binding: source=%d pictures=%d", len(source), count)
				}
			})
		}
	}
	n := NativeSet{Books: [2]bookdocx.Request{{Language: "en", Modules: map[string]bookdocx.Module{}}}}
	_, set := responsiveFixture(t)
	n.nativeResponsiveSource(set)
	if len(n.Books[0].Modules) != 0 {
		t.Fatal("missing destination was enabled")
	}
}

func TestResponsiveSourceReaderBinding(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	optionsFor := func(n NativeSet) ReaderOptions {
		t.Helper()
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
			t.Fatalf("invalid fixture hold or selection state: %v", err)
		}
		pair := n.PairedReferenceExpectation()
		if pair.State != "none_selected" || pair.Reason == "" || len(pair.References) != 0 {
			t.Fatalf("unexpected paired selection outcome: %+v", pair)
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
		if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
			t.Fatalf("paired references differ from binding snapshot: %v", err)
		}
		return options
	}
	n := NativeBindings(s, set)
	opts := optionsFor(n)
	d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	beforeDoc, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	beforeSet, _ := json.Marshal(set)
	beforeBinding, _ := json.Marshal(n.Books)
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, d, opts); err != nil {
		t.Fatal(err)
	}
	body := output.String()
	start := strings.Index(body, `<section class="reader-responsive"`)
	if start < 0 {
		t.Fatal("production reader lost source block metadata")
	}
	end := strings.Index(body[start:], `</section>`)
	if end < 0 {
		t.Fatal("source section has no closing tag")
	}
	section := body[start : start+end]
	if strings.Count(section, `<img `) != 2 || strings.Count(section, `class="reader-source-page"`) != 2 || strings.Contains(section, `>B1-28`) || strings.Contains(section, "data:image/png") {
		t.Fatal("source section images, pages or visible heading changed")
	}
	for _, change := range []string{"age", "text", "pixels", "locator", "identity", "book"} {
		t.Run(change, func(t *testing.T) {
			var fresh bookdocx.ReaderDocument
			if err := json.Unmarshal(beforeDoc, &fresh); err != nil {
				t.Fatal(err)
			}
			copyTestOmissionAuthority(t, d, fresh)
			book := set.Book1
			changed := false
			for i := range fresh.Nodes {
				m := fresh.Nodes[i].Module
				if m == nil || m.Code != "B1-28" {
					continue
				}
				switch change {
				case "age":
					book.Child.AgeMonths, changed = 48, true
				case "book":
					fresh.Book, changed = 2, true
				default:
					for j := range m.Content.Blocks {
						block := &m.Content.Blocks[j]
						if change == "pixels" && block.Image != nil && strings.HasPrefix(block.Source, responsiveDriveSHA+"/") {
							block.Image.Data[100] ^= 1
							changed = true
							break
						}
						if !strings.HasSuffix(block.Source, "/D363") {
							continue
						}
						switch change {
						case "text":
							block.Paragraph.Runs[0].Text += " altered"
						case "locator":
							block.Source += "x"
						case "identity":
							block.Source = strings.Repeat("0", 64) + "/word/document.xml/D363"
						}
						changed = true
						break
					}
				}
			}
			if !changed {
				t.Fatalf("fixture did not exercise %s", change)
			}
			caseOptions := opts
			caseOptions.Book1 = &book
			want := "responsive feeding source text, picture or age binding changed"
			if change == "identity" {
				want = "responsive feeding source identity is unknown"
			} else if change == "book" {
				want = "responsive feeding source requires its English Book1 binding"
			}
			if err := validateResponsiveSource(fresh, caseOptions); err == nil || err.Error() != want {
				t.Fatalf("source guard rejected %s incorrectly: %v", change, err)
			}
			if change == "book" {
				want = "reader output does not match its expected book and language"
			}
			var rejected bytes.Buffer
			if err := RenderReaderHTML(&rejected, fresh, caseOptions); err == nil || err.Error() != want || rejected.Len() != 0 {
				t.Fatalf("reader did not reject %s before output: %v", change, err)
			}
		})
	}
	afterDoc, _ := json.Marshal(d)
	afterSet, _ := json.Marshal(set)
	afterBinding, _ := json.Marshal(n.Books)
	if !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeSet, afterSet) || !bytes.Equal(beforeBinding, afterBinding) {
		t.Fatal("source document, fixture or binding was mutated")
	}
	s.DateOfBirth = set.AsOf.AddDate(0, -48, 0)
	for _, child := range []*ChildSummary{&set.Book1.Child, &set.Book2.Child} {
		child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
		child.AgeMonths = 48
		child.AgeLabel = "48 months"
	}
	n = NativeBindings(s, set)
	opts = optionsFor(n)
	d, err = bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := RenderReaderHTML(&output, d, opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `<section class="reader-responsive"`) || strings.Contains(output.String(), `<div class="reader-source-picture-band">`) {
		t.Fatal("inapplicable pictures or responsive source changed")
	}
}

func TestResponsiveSourceDuplicateProviderText(t *testing.T) {
	intro := nativeText(responsiveWord[2].Text)
	heading := nativeText("B1-007: Responsive feeding")
	warning := nativeText("Unique provider safety warning")
	warning.Role = "warning-body"
	table := nativeTable([]string{"Safety", "Unique provider condition"})
	title := nativeText("B1-007: Feeding Approach")
	before := []bookdocx.Block{intro, heading, nativeText("Responsive feeding"), title, warning, table}
	after := responsiveUniqueProvider(before)
	if !reflect.DeepEqual(after, []bookdocx.Block{nativeText("Feeding Approach"), warning, table}) || len(before) != 6 || !reflect.DeepEqual(before[3], title) {
		t.Fatal("duplicate filtering removed unique safety or mutated native content")
	}
}

func TestResponsiveSourceNativePDF(t *testing.T) {
	if os.Getenv("BOOK_SOURCE_PICTURE_NATIVE") != "1" {
		t.Skip("set BOOK_SOURCE_PICTURE_NATIVE=1 for private full-reader PDF verification")
	}
	defer ShutdownBrowser()
	s, set := responsiveFixture(t)
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	fixtureScope := "deterministic source-only fixture; assembled provider content absent"
	var inputFixture []byte
	if path := os.Getenv("BOOK_SOURCE_PICTURE_FIXTURE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var fixture struct {
			Stored profile.Stored
			Set    Set
		}
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
		cp, _, err := fixture.Stored.ToChildProfile(fixture.Set.AsOf)
		if err != nil || cp.AgeMonths != 36 || fixture.Stored.DisplayName != s.DisplayName || !fixture.Stored.DateOfBirth.Equal(s.DateOfBirth) || fixture.Set.Book1.Child.DisplayName != s.DisplayName || fixture.Set.Book1.Child.DateOfBirth != s.DateOfBirth.Format("2006-01-02") || fixture.Set.Book1.Child.AgeMonths != cp.AgeMonths || !fixture.Set.Book1.Metadata.GenerationDate.Equal(fixture.Set.AsOf) || fixture.Set.Book1.Metadata.Language != "en" || len(fixture.Stored.Conditions) != 0 || len(fixture.Set.Book1.Sections) == 0 {
			t.Fatal("external fixture differs from agreed fictional source-backed record")
		}
		inputFixture = data
		s, set = fixture.Stored, fixture.Set
		fixtureScope = "supplied assembled fictional same-record snapshot; no browser equality claim"
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid fixture hold or selection state: %v", err)
	}
	n := NativeBindings(s, set)
	if err := NativePhotos(&n, set); err != nil {
		t.Fatal(err)
	}
	pair := n.PairedReferenceExpectation()
	if len(inputFixture) == 0 && (pair.State != "none_selected" || pair.Reason == "" || len(pair.References) != 0) {
		t.Fatalf("unexpected default paired selection outcome: %+v", pair)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("paired references differ from binding snapshot: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := RenderReader(ctx, n.Books[0], options)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_SOURCE_PICTURE_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if len(inputFixture) > 0 {
		if err := os.WriteFile(filepath.Join(dir, "input-fixture.json"), inputFixture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixture, _ := json.MarshalIndent(struct {
		Stored profile.Stored
		Set    Set
	}{s, set}, "", "  ")
	for name, data := range map[string][]byte{"exploratory.pdf": result.PDF, "exploratory.html": result.HTML, "exploratory.docx": result.DOCX, "fixture.json": fixture} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "exploratory.pdf")
	text, pages := parityPDFText(t, path, result.PDF)
	parityPDFBounds(t, path)
	bounds, err := exec.CommandContext(ctx, "pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var geometry struct {
		Pages []struct {
			Width  float64 `xml:"width,attr"`
			Height float64 `xml:"height,attr"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(bounds, &geometry); err != nil || len(geometry.Pages) != pages {
		t.Fatalf("PDF page geometry: %v", err)
	}
	for i, page := range geometry.Pages {
		if math.Abs(page.Width-595.28) > 1 || math.Abs(page.Height-841.89) > 1 {
			t.Errorf("page %d is not A4 portrait: %.2fx%.2f", i+1, page.Width, page.Height)
		}
	}
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, b := range responsiveWord[1:] {
		if b.Text == "" {
			continue
		}
		if b.Kind == "p" && !strings.Contains(text, compact(b.Text)) {
			t.Errorf("PDF lost source paragraph D%d", b.D)
		}
		for _, row := range b.Rows {
			for _, cell := range row.Cells {
				if !strings.Contains(text, compact(cell.Text)) {
					t.Errorf("PDF lost table D%d cell %q", b.D, cell.Text)
				}
			}
		}
	}
	inventory, err := exec.CommandContext(ctx, "pdfimages", "-list", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var imagePages []int
	for _, line := range strings.Split(string(inventory), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || f[2] != "image" {
			continue
		}
		if f[3] == "500" && f[4] == "485" || f[3] == "496" && f[4] == "494" {
			p, _ := strconv.Atoi(f[0])
			imagePages = append(imagePages, p)
		}
	}
	if len(imagePages) != 2 || imagePages[0] != imagePages[1] {
		t.Fatalf("expected two original pictures on one page: %v", imagePages)
	}
	page := strconv.Itoa(imagePages[0])
	if output, err := exec.CommandContext(ctx, "pdfimages", "-f", page, "-l", page, "-j", path, filepath.Join(dir, "embedded")).CombinedOutput(); err != nil {
		t.Fatalf("extract printed images: %v: %s", err, output)
	}
	files, err := filepath.Glob(filepath.Join(dir, "embedded-*.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	extracted := map[string]bool{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		extracted[fmt.Sprintf("%x", sha256.Sum256(data))] = true
	}
	for _, picture := range responsivePictures {
		if !extracted[picture.sha] {
			t.Errorf("PDF does not retain original JPEG object %s", picture.object)
		}
	}
	receipt, _ := json.MarshalIndent(map[string]any{"status": "exploratory full-reader output; visual review required", "fixture_scope": fixtureScope, "as_of": set.AsOf, "fixture_sha256": fmt.Sprintf("%x", sha256.Sum256(fixture)), "input_fixture_sha256": fmt.Sprintf("%x", sha256.Sum256(inputFixture)), "pdf_sha256": fmt.Sprintf("%x", sha256.Sum256(result.PDF)), "pages": pages, "picture_pages": imagePages, "parent_copy": false}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "receipt.json"), receipt, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("private exploratory receipt: %s", receipt)
}
