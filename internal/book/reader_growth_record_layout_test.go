package book

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderGrowthRecordNativeWords(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, code := range []string{"B1-09", "B1-11", "B1-13"} {
			t.Run(language+"/"+code, func(t *testing.T) {
				section := Section{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Growth: []GrowthRow{
					{MeasuredOn: "2026-11-23", Interpretation: "Unattributed note control."},
					{MeasuredOn: "2026-11-24", Interpretation: "Parent note control <text> & punctuation.", MeasuredBy: "Parent"},
					{MeasuredOn: "2026-11-24", Interpretation: "Fictional parent observation for layout verification."},
				}}
				blocks := nativeSectionRows(section)
				if language == "en" && code == "B1-13" {
					blocks = append(blocks, growthLogBlocks()...)
				}
				doc := readerFixture(t, 1, language)
				for _, node := range doc.Nodes {
					if node.Module != nil && node.Module.Code == code {
						node.Module.Content = bookdocx.Module{Blocks: blocks}
						doc.Nodes = []bookdocx.ReaderNode{node}
						break
					}
				}
				if len(doc.Nodes) != 1 {
					t.Fatal("source growth module missing")
				}
				if err := validateGrowthLog(doc); err != nil {
					t.Fatal(err)
				}
				before, _ := json.Marshal(doc)
				body := string(readerBody(doc, readerTestLocale(t, language)))
				if strings.Count(body, `class="write-line"`) != 35 {
					t.Fatal("recorded or blank writing fields changed")
				}
				pdf, pages := readerNativePDF(t, language, "<style>"+growthLogCSS+"</style>"+body)
				wantPages := 1
				if language == "en" && code == "B1-13" {
					wantPages = 2
					if !strings.Contains(pages[0], "LONGITUDINAL GROWTH RECORD") || strings.Contains(pages[0], "Unattributed") {
						t.Fatal("supplied source page no longer separate from recorded values")
					}
				}
				if len(pages) != wantPages {
					t.Fatalf("record/source pages=%d, want %d", len(pages), wantPages)
				}
				path := filepath.Join(t.TempDir(), "records.pdf")
				if err := os.WriteFile(path, pdf, 0600); err != nil {
					t.Fatal(err)
				}
				raw, err := exec.Command("pdftotext", "-raw", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				for _, value := range []string{section.Growth[0].Interpretation, section.Growth[1].Interpretation, section.Growth[2].Interpretation, "Recorded note", "Measured by"} {
					if !strings.Contains(strings.Join(strings.Fields(string(raw)), ""), strings.Join(strings.Fields(value), "")) {
						t.Fatalf("recorded value missing: %q", value)
					}
				}
				bbox, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				var positioned struct {
					Pages []struct {
						Words []struct {
							Text   string  `xml:",chardata"`
							Left   float64 `xml:"xMin,attr"`
							Right  float64 `xml:"xMax,attr"`
							Top    float64 `xml:"yMin,attr"`
							Bottom float64 `xml:"yMax,attr"`
						} `xml:"word"`
					} `xml:"body>doc>page"`
				}
				if err := xml.Unmarshal(bbox, &positioned); err != nil || len(positioned.Pages) != wantPages {
					t.Fatalf("record bounds unavailable: %v", err)
				}
				words := map[string]bool{}
				for _, word := range positioned.Pages[wantPages-1].Words {
					words[word.Text] = true
					if word.Left < 20*72/25.4-1 || word.Right > 190*72/25.4+1 {
						t.Errorf("record text outside horizontal margins: %q", word.Text)
					}
					if word.Top < 22*72/25.4-2 || word.Bottom > 277*72/25.4+1 {
						t.Errorf("record text outside vertical margins: %q", word.Text)
					}
				}
				for _, whole := range []string{"Date", "Weight", "Height", "length", "Head", "circumference", "Recorded", "z-scores", "note", "Measured", "by", "2026-11-23", "2026-11-24", "Unattributed", "punctuation.", "observation", "verification."} {
					if !words[whole] {
						t.Errorf("observed record word split across lines: %q", whole)
					}
				}
				assertGrowthRecordWritingSpace(t, doc, code)
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("layout changed the source record")
				}
			})
		}
	}
}

func assertGrowthRecordWritingSpace(t *testing.T, doc bookdocx.ReaderDocument, code string) {
	t.Helper()
	var document bytes.Buffer
	opts := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: doc.Language, Title: readerCatalog.Items["growth_metadata_title"].Canonical}}, Book1SourceContract: Book1SourceLegacyUnbound, ExpectedBook: 1, ExpectedLanguage: doc.Language}
	if err := RenderReaderHTML(&document, doc, opts); err != nil {
		t.Fatal(err)
	}
	html := strings.Replace(document.String(), "</head>", `<style>body { width:170mm; margin:0; }</style></head>`, 1)
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	ctx, closeTab := chromedp.NewContext(browser)
	defer closeTab()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var metrics struct {
		Fields, Rows                           int
		MinRowHeight, MinFieldHeight, RowWidth float64
		Overflow                               bool
	}
	err = chromedp.Run(ctx,
		emulation.SetEmulatedMedia().WithMedia("print"),
		chromedp.Navigate("about:blank"),
		chromedp.ActionFunc(func(ctx context.Context) error {
			frame, err := page.GetFrameTree().Do(ctx)
			if err != nil {
				return err
			}
			return page.SetDocumentContent(frame.Frame.ID, html).Do(ctx)
		}),
		chromedp.Evaluate(`document.fonts.ready`, nil, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }),
		chromedp.Evaluate(`(() => {
const table = document.querySelector('[data-module="`+code+`"] .reader-writing');
const rows = [...table.tBodies[0].rows], fields = [...table.querySelectorAll('.write-line')];
return {Fields:fields.length, Rows:rows.length,
 MinRowHeight:Math.min(...rows.map(r=>r.getBoundingClientRect().height)),
 MinFieldHeight:Math.min(...fields.map(f=>f.getBoundingClientRect().height)),
 RowWidth:[...rows.at(-1).querySelectorAll('.write-line')].reduce((n,f)=>n+f.getBoundingClientRect().width,0),
 Overflow:fields.some(f=>{const r=f.getBoundingClientRect(), c=f.closest('td').getBoundingClientRect();return r.left<c.left-.1||r.right>c.right+.1;})};
})()`, &metrics),
	)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Fields != 35 || metrics.Rows != 6 || metrics.MinRowHeight < 7.4*96/25.4-.1 || metrics.MinFieldHeight < 5*96/25.4-.1 || metrics.RowWidth < 149*96/25.4-.1 || metrics.Overflow {
		t.Fatalf("growth writing space changed: %+v", metrics)
	}
}
