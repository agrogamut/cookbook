package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestGrowthRecordComponentBounds(t *testing.T) {
	if os.Getenv("BOOK_GROWTH_LAYOUT_PDF") != "1" {
		t.Skip("coordinated private component layout check")
	}
	defer ShutdownBrowser()
	if baseline := os.Getenv("BOOK_GROWTH_BASELINE_HTML"); baseline != "" {
		t.Run("preserved-legacy-baseline", func(t *testing.T) {
			html, err := os.ReadFile(baseline)
			if err != nil {
				t.Fatal(err)
			}
			result := inspectGrowthComponentGeometry(t, html)
			t.Logf("preserved baseline HTML sha256=%x geometry in CSS pixels: %+v", sha256.Sum256(html), result)
			if result.Columns != 7 || result.Rows != 4 || result.Fields != 25 || result.MaxFieldExcess <= 0.1 || result.LastBoxSizing != "content-box" || !result.SplitHeader {
				t.Fatalf("preserved baseline did not expose the observed clipping: %+v", result)
			}
		})
	}
	for _, held := range []bool{false, true} {
		for _, renderer := range []string{"native", "legacy"} {
			t.Run(fmt.Sprintf("%s-held-%t", renderer, held), func(t *testing.T) {
				_, opts, set := observationFixture(t, held)
				set.Book1.Sections[0].Growth = []GrowthRow{
					{MeasuredOn: "2026-01-02", WeightKg: "12.3", HeightCm: "94.5", HeadCircumCm: "48.1", ZScores: "-0.7", Interpretation: "A fictional recorded note with several words for checking the available writing space.", MeasuredBy: "Fictional observer"},
					{MeasuredOn: "2026-11-24", WeightKg: "13.1"},
				}
				s, _ := pairReferenceFixture(t)
				s.LinkedSwallowingConcern = held
				opts.Book1 = &set.Book1
				request := NativeBindings(s, set).Books[0]
				before, _ := json.Marshal(set.Book1)
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				var pdf, html []byte
				if renderer == "native" {
					result, err := RenderReader(ctx, request, opts)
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
				after, _ := json.Marshal(set.Book1)
				if !bytes.Equal(before, after) {
					t.Fatal("render changed recorded values")
				}
				dir := os.Getenv("BOOK_GROWTH_LAYOUT_OUTPUT")
				if dir == "" {
					dir = t.TempDir()
				}
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, fmt.Sprintf("growth-%s-held-%t.pdf", renderer, held))
				text, pages := parityPDFText(t, path, pdf)
				layout, err := exec.Command("pdftotext", "-layout", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				headingCount := 0
				for _, page := range strings.Split(string(layout), "\f") {
					compact := strings.Join(strings.Fields(page), "")
					if strings.Contains(compact, "1.Understandinganthropometricmeasurements") {
						headingCount++
						if !strings.Contains(compact, "Anthropometryreferstothemeasurementofachild'sphysicalgrowth.") {
							t.Error("anthropometric heading separated from its opening paragraph")
						}
					}
				}
				if headingCount != 1 {
					t.Errorf("anthropometric headings = %d, want 1", headingCount)
				}
				if renderer == "native" {
					labels := 0
					for pageIndex, page := range strings.Split(string(layout), "\f") {
						for _, line := range strings.Split(page, "\n") {
							if strings.TrimSpace(line) != "Recorded measurements" {
								continue
							}
							labels++
							if !strings.Contains(page, "Weight") || (!strings.Contains(page, "2026-01-02") && !strings.Contains(page, "2026-11-24") && !inspectGrowthBlankContinuation(t, path, pageIndex+1)) {
								t.Error("recorded measurements label separated from table")
							}
						}
					}
					if labels < 3 {
						t.Errorf("recorded measurement labels = %d, want at least 3", labels)
					}
				}
				if err := os.WriteFile(strings.TrimSuffix(path, ".pdf")+".html", html, 0600); err != nil {
					t.Fatal(err)
				}
				for _, value := range []string{"2026-01-02", "2026-11-24", "12.3", "94.5", "48.1", "-0.7", "13.1", "A fictional recorded note with several words for checking the available writing space.", "Fictional observer"} {
					if !strings.Contains(text, strings.Join(strings.Fields(value), "")) {
						t.Errorf("recorded value missing: %q", value)
					}
				}
				bounds, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				for _, word := range []string{"height", "circumference"} {
					if !bytes.Contains(bytes.ToLower(bounds), []byte(">"+word+"</word>")) {
						t.Errorf("heading word split: %s", word)
					}
				}
				assertGrowthComponentGeometry(t, html)
				t.Logf("COMPONENT_ONLY %s pages=%d sha256=%x", filepath.Base(path), pages, sha256.Sum256(pdf))
			})
		}
	}
}

func TestGrowthRecordContinuation(t *testing.T) {
	if os.Getenv("BOOK_GROWTH_LAYOUT_PDF") != "1" {
		t.Skip("coordinated private component layout check")
	}
	defer ShutdownBrowser()
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			_, opts, set := observationFixture(t, held)
			set.Book1.Sections[0].Growth = append([]GrowthRow{{MeasuredOn: "2026-01-02", WeightKg: "12.3", HeightCm: "94.5", HeadCircumCm: "48.1", ZScores: "-0.7", Interpretation: "Fictional note", MeasuredBy: "Fictional observer"}}, make([]GrowthRow, 36)...)
			s, _ := pairReferenceFixture(t)
			s.LinkedSwallowingConcern = held
			opts.Book1 = &set.Book1
			before, err := json.Marshal(set.Book1)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := bookdocx.ReadContent(context.Background(), NativeBindings(s, set).Books[0])
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(raw, opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedObservationSourceFromRaw(raw, prepared, opts); err != nil {
				t.Fatalf("continuation source audit: %v", err)
			}
			var pair []bookdocx.Block
			for _, node := range prepared.Nodes {
				if node.Module == nil || node.Module.Code != "B1-09" {
					continue
				}
				for i, block := range node.Module.Content.Blocks {
					if block.Role == "writing-heading" && i+1 < len(node.Module.Content.Blocks) && node.Module.Content.Blocks[i+1].Role == "writing-table" {
						pair = append(pair, block, node.Module.Content.Blocks[i+1])
					}
				}
			}
			if len(pair) != 2 || pair[0].Paragraph == nil || pair[1].Table == nil {
				t.Fatal("prepared growth label and table are not paired")
			}
			dir := os.Getenv("BOOK_GROWTH_LAYOUT_OUTPUT")
			if dir == "" {
				dir = t.TempDir()
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			render := func(name string, blocks []bookdocx.Block) (string, []byte) {
				t.Helper()
				var body strings.Builder
				body.WriteString(`<section data-module="B1-09"><table class="reader-context"><tbody>`)
				readerBlocks(&body, blocks, "B1-09", readerTestLocale(t, "en"))
				body.WriteString(`</tbody></table></section>`)
				pdf, _ := readerNativePDF(t, "en", body.String())
				path := filepath.Join(dir, name+".pdf")
				parityPDFText(t, path, pdf)
				return path, pdf
			}
			path, pdf := render(fmt.Sprintf("growth-continuation-held-%t", held), pair)
			labels, continuations := inspectGrowthProbe(t, path, dir, fmt.Sprintf("growth-continuation-held-%t", held), true)
			if labels < 2 || continuations == 0 {
				t.Errorf("growth continuation absent: labels=%d blank-only=%d", labels, continuations)
			}
			table := *pair[1].Table
			table.Rows = append([][]string(nil), table.Rows[:2]...)
			negative := append([]bookdocx.Block(nil), pair...)
			negative[1].Table = &table
			negativePath, _ := render(fmt.Sprintf("growth-no-blank-held-%t", held), negative)
			if labels, _ := inspectGrowthProbe(t, negativePath, dir, fmt.Sprintf("growth-no-blank-held-%t", held), false); labels != 1 {
				t.Errorf("negative control labels = %d, want 1", labels)
			}
			after, err := json.Marshal(set.Book1)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("continuation rendering changed recorded values")
			}
			t.Logf("ISOLATED_COMPONENT continuation held=%t label_pages=%d blank_continuations=%d sha256=%x", held, labels, continuations, sha256.Sum256(pdf))

		})
	}
}

type growthPDFWord struct {
	Text   string  `xml:",chardata"`
	Left   float64 `xml:"xMin,attr"`
	Top    float64 `xml:"yMin,attr"`
	Bottom float64 `xml:"yMax,attr"`
}

type growthPDFBox struct{ left, right, top, bottom float64 }

var growthSVGNumber = regexp.MustCompile(`[-+]?(?:[0-9]*\.)?[0-9]+(?:[eE][-+]?[0-9]+)?`)

func inspectGrowthBlankContinuation(t *testing.T, path string, pageNumber int) bool {
	t.Helper()
	number := strconv.Itoa(pageNumber)
	bbox, err := exec.Command("pdftotext", "-f", number, "-l", number, "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Pages []struct {
			Words []growthPDFWord `xml:"word"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(bbox, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Pages) != 1 {
		t.Fatalf("growth page %d: extracted %d pages", pageNumber, len(document.Pages))
	}
	svgPath := fmt.Sprintf("%s-blank-page-%02d.svg", strings.TrimSuffix(path, ".pdf"), pageNumber)
	if out, err := exec.Command("pdftocairo", "-f", number, "-l", number, "-svg", path, svgPath).CombinedOutput(); err != nil {
		t.Fatalf("growth page vector extraction: %v: %s", err, out)
	}
	rows := growthBlankContinuationRows(document.Pages[0].Words, growthSVGBoxes(t, svgPath, 0))
	t.Logf("COMPONENT_BLANK_CONTINUATION %s page=%d complete_blank_rows=%d", filepath.Base(path), pageNumber, rows)
	return rows > 0
}

func growthBlankContinuationRows(words []growthPDFWord, boxes []growthPDFBox) int {
	label := -1
	for i := 0; i+1 < len(words); i++ {
		if words[i].Text == "Recorded" && words[i+1].Text == "measurements" {
			if label >= 0 {
				return 0
			}
			label = i
		}
	}
	if label < 0 {
		return 0
	}
	anchors := map[string]growthPDFWord{}
	for _, word := range words[label+2:] {
		if word.Top < words[label].Bottom-1 || word.Bottom > words[label].Bottom+55 {
			continue
		}
		switch word.Text {
		case "Date", "Weight", "Height", "Head", "z-scores", "note", "Measured", "length", "circumference", "by":
			if _, exists := anchors[word.Text]; exists {
				return 0
			}
			anchors[word.Text] = word
		}
	}
	var lefts []float64
	var headerBottom float64
	for _, key := range []string{"Date", "Weight", "Height", "Head", "z-scores", "note", "Measured"} {
		word, ok := anchors[key]
		if !ok || (len(lefts) > 0 && word.Left <= lefts[len(lefts)-1]) {
			return 0
		}
		lefts = append(lefts, word.Left)
	}
	for _, word := range anchors {
		headerBottom = math.Max(headerBottom, word.Bottom)
	}
	// Later content can contain unrelated writing boxes with the same column positions.
	end := math.Inf(1)
	for _, word := range words {
		if word.Top > headerBottom {
			end = math.Min(end, word.Top)
		}
	}
	var scoped []growthPDFBox
	for _, box := range boxes {
		if box.top > headerBottom && box.bottom < end {
			scoped = append(scoped, box)
		}
	}
	rows := growthBoxRows(scoped, lefts)
	if rows*7 != len(scoped) {
		return 0
	}
	return rows
}

func TestGrowthRecordBlankContinuation(t *testing.T) {
	words := []growthPDFWord{
		{Text: "Recorded", Left: 50, Top: 90, Bottom: 100},
		{Text: "measurements", Left: 90, Top: 90, Bottom: 100},
	}
	var boxes []growthPDFBox
	for i, key := range []string{"Date", "Weight", "Height", "Head", "z-scores", "note", "Measured"} {
		left := float64(50 + i*60)
		words = append(words, growthPDFWord{Text: key, Left: left, Top: 110, Bottom: 120})
		boxes = append(boxes, growthPDFBox{left: left, right: left + 45, top: 140, bottom: 150})
	}
	for _, tc := range []struct {
		name   string
		change func(*[]growthPDFWord, *[]growthPDFBox)
		want   int
	}{
		{name: "complete", want: 1},
		{name: "orphan", change: func(_ *[]growthPDFWord, b *[]growthPDFBox) { *b = nil }},
		{name: "partial", change: func(_ *[]growthPDFWord, b *[]growthPDFBox) { *b = (*b)[:6] }},
		{name: "misaligned", change: func(_ *[]growthPDFWord, b *[]growthPDFBox) { (*b)[3].left += 9 }},
		{name: "following-content", change: func(w *[]growthPDFWord, _ *[]growthPDFBox) {
			*w = append(*w, growthPDFWord{Text: "Following", Left: 50, Top: 130, Bottom: 135})
		}},
		{name: "missing-header", change: func(w *[]growthPDFWord, _ *[]growthPDFBox) { (*w)[3].Text = "Missing" }},
		{name: "reordered-header", change: func(w *[]growthPDFWord, _ *[]growthPDFBox) { (*w)[3].Left = 40 }},
		{name: "wrong-label", change: func(w *[]growthPDFWord, _ *[]growthPDFBox) { (*w)[0].Text = "Other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pageWords := append([]growthPDFWord(nil), words...)
			pageBoxes := append([]growthPDFBox(nil), boxes...)
			if tc.change != nil {
				tc.change(&pageWords, &pageBoxes)
			}
			if got := growthBlankContinuationRows(pageWords, pageBoxes); got != tc.want {
				t.Fatalf("complete blank rows = %d, want %d", got, tc.want)
			}
		})
	}
}

func inspectGrowthProbe(t *testing.T, path, dir, name string, wantBlank bool) (int, int) {
	t.Helper()
	bbox, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Pages []struct {
			Words []growthPDFWord `xml:"word"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(bbox, &document); err != nil {
		t.Fatal(err)
	}
	labels, continuations, firstDatePages := 0, 0, 0
	for pageIndex, page := range document.Pages {
		label, hasFirstDate := -1, false
		for i, word := range page.Words {
			if word.Text == "2026-01-02" {
				hasFirstDate = true
			}
			if word.Text == "Recorded" && i+1 < len(page.Words) && page.Words[i+1].Text == "measurements" {
				if label >= 0 {
					t.Fatalf("page %d contains multiple isolated table labels", pageIndex+1)
				}
				label = i
			}
		}
		if label < 0 {
			t.Fatalf("page %d has no isolated table label", pageIndex+1)
		}
		labels++
		if hasFirstDate {
			firstDatePages++
		}
		anchors := map[string]growthPDFWord{}
		for _, word := range page.Words[label+2:] {
			if word.Top < page.Words[label].Bottom-1 || word.Bottom > page.Words[label].Bottom+55 {
				continue
			}
			switch word.Text {
			case "Date", "Weight", "Height", "Head", "z-scores", "note", "Measured", "length", "circumference", "by":
				anchors[word.Text] = word
			}
		}
		order := []string{"Date", "Weight", "Height", "Head", "z-scores", "note", "Measured"}
		var lefts []float64
		var headerBottom float64
		for _, key := range order {
			word, ok := anchors[key]
			if !ok {
				t.Fatalf("page %d missing table header %s", pageIndex+1, key)
			}
			lefts = append(lefts, word.Left)
		}
		for _, word := range anchors {
			headerBottom = math.Max(headerBottom, word.Bottom)
		}
		svgPath := filepath.Join(dir, fmt.Sprintf("%s-page-%02d.svg", name, pageIndex+1))
		if out, err := exec.Command("pdftocairo", "-f", fmt.Sprint(pageIndex+1), "-l", fmt.Sprint(pageIndex+1), "-svg", path, svgPath).CombinedOutput(); err != nil {
			t.Fatalf("page vector extraction: %v: %s", err, out)
		}
		rows := growthBoxRows(growthSVGBoxes(t, svgPath, headerBottom), lefts)
		if wantBlank && rows == 0 {
			t.Errorf("page %d has no complete blank writing row below its own header", pageIndex+1)
		}
		if !wantBlank && rows != 0 {
			t.Errorf("negative control page %d falsely detected %d blank rows", pageIndex+1, rows)
		}
		if wantBlank && !hasFirstDate && rows > 0 {
			continuations++
		}
		t.Logf("ISOLATED_COMPONENT %s page=%d complete_blank_rows=%d first_date=%t", name, pageIndex+1, rows, hasFirstDate)
	}
	if wantBlank && firstDatePages != 1 {
		t.Errorf("intact first date appears on %d pages, want 1", firstDatePages)
	}
	return labels, continuations
}

func growthSVGBoxes(t *testing.T, path string, headerBottom float64) []growthPDFBox {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoder := xml.NewDecoder(file)
	var boxes []growthPDFBox
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		element, ok := token.(xml.StartElement)
		if !ok || element.Name.Local != "path" {
			continue
		}
		attrs := map[string]string{}
		for _, attr := range element.Attr {
			attrs[attr.Name.Local] = attr.Value
		}
		for _, declaration := range strings.Split(attrs["style"], ";") {
			key, value, ok := strings.Cut(declaration, ":")
			if ok && attrs[strings.TrimSpace(key)] == "" {
				attrs[strings.TrimSpace(key)] = strings.TrimSpace(value)
			}
		}
		pathData, stroke, transform := attrs["d"], attrs["stroke"], attrs["transform"]
		if stroke == "" || stroke == "none" || !strings.Contains(pathData, " C ") || !strings.Contains(pathData, " Z") || !strings.HasPrefix(transform, "matrix(") {
			continue
		}
		coords, matrix := growthSVGNumber.FindAllString(pathData, -1), growthSVGNumber.FindAllString(transform, -1)
		if len(coords) < 16 || len(coords)%2 != 0 || len(matrix) != 6 {
			continue
		}
		values := func(raw []string) []float64 {
			out := make([]float64, len(raw))
			for i, v := range raw {
				out[i], _ = strconv.ParseFloat(v, 64)
			}
			return out
		}
		c, m := values(coords), values(matrix)
		if m[0] <= 0 || m[3] <= 0 || math.Abs(m[1])+math.Abs(m[2]) > 0.001 {
			continue
		}
		box := growthPDFBox{left: math.Inf(1), right: math.Inf(-1), top: math.Inf(1), bottom: math.Inf(-1)}
		for i := 0; i < len(c); i += 2 {
			x, y := c[i]*m[0]+m[4], c[i+1]*m[3]+m[5]
			box.left, box.right = math.Min(box.left, x), math.Max(box.right, x)
			box.top, box.bottom = math.Min(box.top, y), math.Max(box.bottom, y)
		}
		if box.top > headerBottom && box.left >= 40 && box.right <= 555 && box.right-box.left >= 10 && box.right-box.left <= 150 && box.bottom-box.top >= 5 && box.bottom-box.top <= 25 {
			boxes = append(boxes, box)
		}
	}
	return boxes
}

func growthBoxRows(boxes []growthPDFBox, anchors []float64) int {
	sort.Slice(boxes, func(i, j int) bool { return boxes[i].top < boxes[j].top })
	rows := 0
	for start := 0; start < len(boxes); {
		end := start + 1
		for end < len(boxes) && math.Abs(boxes[end].top-boxes[start].top) < 1 {
			end++
		}
		group := append([]growthPDFBox(nil), boxes[start:end]...)
		sort.Slice(group, func(i, j int) bool { return group[i].left < group[j].left })
		valid := len(group) == 7
		for i := range group {
			if i >= len(anchors) || math.Abs(group[i].left-anchors[i]) > 8 || (i > 0 && group[i].left <= group[i-1].right) {
				valid = false
			}
		}
		if valid {
			rows++
		}
		start = end
	}
	return rows
}

type growthComponentGeometry struct {
	Columns, Rows, Fields                                 int
	Overflow, SplitHeader                                 bool
	TableWidth, MinFieldWidth, MaxFieldExcess, MinTextGap float64
	ColumnWidths                                          []float64
	LastBoxSizing                                         string
}

func assertGrowthComponentGeometry(t *testing.T, html []byte) {
	t.Helper()
	result := inspectGrowthComponentGeometry(t, html)
	t.Logf("growth geometry in CSS pixels: %+v", result)
	if result.Columns != 7 || result.Rows != 5 || result.Fields != 26 || result.MinFieldWidth < 5*96/25.4 || result.MinTextGap < 96/25.4 || result.Overflow || result.SplitHeader {
		t.Fatalf("growth table geometry: %+v", result)
	}
}

func inspectGrowthComponentGeometry(t *testing.T, html []byte) growthComponentGeometry {
	t.Helper()
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	tab, closeTab := chromedp.NewContext(browser)
	defer closeTab()
	ctx, cancel := context.WithTimeout(tab, 30*time.Second)
	defer cancel()
	document := strings.Replace(string(html), "</head>", `<style>body { width:170mm; margin:0; }</style></head>`, 1)
	var result growthComponentGeometry
	err = chromedp.Run(ctx,
		emulation.SetEmulatedMedia().WithMedia("print"),
		chromedp.Navigate("about:blank"),
		chromedp.ActionFunc(func(ctx context.Context) error {
			frame, err := page.GetFrameTree().Do(ctx)
			if err != nil {
				return err
			}
			return page.SetDocumentContent(frame.Frame.ID, document).Do(ctx)
		}),
		chromedp.Evaluate(`document.fonts.ready`, nil, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }),
		chromedp.Evaluate(`(() => {
const table = [...document.querySelectorAll('table.growth-table, table.reader-writing')].find(t => t.textContent.includes('Recorded note') && t.textContent.includes('Measured by'));
if (!table) return {Columns:0, Rows:0, Fields:0, Overflow:true};
const headerRow = [...table.tHead.rows].find(r => r.cells.length === 7);
if (!headerRow) return {Columns:0, Rows:0, Fields:0, Overflow:true};
const bounds = table.getBoundingClientRect(), body = document.body.getBoundingClientRect();
const rows = [...table.tBodies].flatMap(b => [...b.rows]), fields = [...table.querySelectorAll('.write-line')];
let splitHeader = false, headerWords = 0;
for (const header of headerRow.cells) {
 const walker = document.createTreeWalker(header, NodeFilter.SHOW_TEXT);
 let node;
 while ((node = walker.nextNode())) {
  for (const word of node.textContent.matchAll(/[A-Za-z]+(?:-[A-Za-z]+)*/g)) {
   headerWords++;
   const range = document.createRange(); range.setStart(node, word.index); range.setEnd(node, word.index + word[0].length);
   if (range.getClientRects().length !== 1) splitHeader = true;
  }
 }
}
if (!headerWords) splitHeader = true;
const textOverflow = [...table.querySelectorAll('th, td')].some(cell => {
 const range = document.createRange(); range.selectNodeContents(cell);
 const c = cell.getBoundingClientRect();
 return [...range.getClientRects()].some(r => r.width > 0 && (r.left < c.left - .5 || r.right > c.right + .5));
});
const textRects = cell => {
 const walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT), rects = [];
 let n;
 while ((n = walk.nextNode())) {
  if (!n.textContent.trim()) continue;
  const range = document.createRange(); range.selectNodeContents(n);
  rects.push(...range.getClientRects());
 }
 return rects.filter(r => r.width > 0 && r.height > 0);
};
const cells = [...rows[0].cells], gaps = [];
for (let i=0; i<cells.length-1; i++) {
 for (const a of textRects(cells[i])) for (const b of textRects(cells[i+1])) {
  if (Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top) > 1) gaps.push(b.left-a.right);
 }
}
return {Columns:headerRow.cells.length, Rows:rows.length, Fields:fields.length,
 TableWidth:bounds.width, ColumnWidths:[...headerRow.cells].map(c=>c.getBoundingClientRect().width),
 MinFieldWidth:Math.min(...fields.map(f=>f.getBoundingClientRect().width)),
 MaxFieldExcess:Math.max(...fields.map(f=>f.getBoundingClientRect().right-f.closest('td').getBoundingClientRect().right)),
 MinTextGap:gaps.length ? Math.min(...gaps) : 0,
 LastBoxSizing:getComputedStyle(fields.at(-1)).boxSizing,
 SplitHeader:splitHeader, Overflow: textOverflow || bounds.left < body.left - .1 || bounds.right > body.right + .1 || fields.some(f => {
  const r=f.getBoundingClientRect(), c=f.closest('td').getBoundingClientRect();
  return r.width <= 0 || r.height <= 0 || r.left < c.left - .1 || r.right > c.right + .1 || r.right > body.right + .1;
 })};
})()`, &result),
	)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
