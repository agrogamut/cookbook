package book

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

func TestGrowthLogProductionLayout(t *testing.T) {
	if os.Getenv("BOOK_GROWTH_LOG_LAYOUT") != "1" {
		t.Skip("set BOOK_GROWTH_LOG_LAYOUT=1 for production reader PDF checks")
	}
	defer ShutdownBrowser()
	request, options := growthLogRequest(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := RenderReader(ctx, request, options)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("BOOK_GROWTH_LOG_EVIDENCE")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "growth-log.pdf")
	for name, data := range map[string][]byte{"growth-log.pdf": result.PDF, "growth-log.html": result.HTML} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	bbox, err := exec.CommandContext(ctx, "pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var pdf struct {
		Pages []struct {
			Width  float64 `xml:"width,attr"`
			Height float64 `xml:"height,attr"`
			Words  []struct {
				Text string  `xml:",chardata"`
				X    float64 `xml:"xMin,attr"`
				Y    float64 `xml:"yMin,attr"`
				XMax float64 `xml:"xMax,attr"`
				YMax float64 `xml:"yMax,attr"`
			} `xml:"word"`
		} `xml:"body>doc>page"`
	}
	if err := xml.Unmarshal(bbox, &pdf); err != nil {
		t.Fatal(err)
	}
	compact := func(text string) string { return strings.Join(strings.Fields(text), "") }
	pageNumber := 0
	for i, p := range pdf.Pages {
		var words []string
		for _, word := range p.Words {
			words = append(words, word.Text)
		}
		text := compact(strings.Join(words, " "))
		if !strings.Contains(text, "LONGITUDINALGROWTHRECORD") {
			continue
		}
		if pageNumber != 0 {
			t.Fatal("growth log appears on multiple pages")
		}
		pageNumber = i + 1
		if math.Abs(p.Width-595.28) > 1 || math.Abs(p.Height-841.89) > 1 {
			t.Fatalf("growth page is not A4 portrait: %.2fx%.2f", p.Width, p.Height)
		}
		for _, source := range growthLogSource[1:] {
			if source.Kind == "tbl" {
				for _, row := range source.Rows {
					for _, cell := range row {
						if !strings.Contains(text, compact(cell)) {
							t.Fatalf("source table D%d cell %q absent from growth page", source.D, cell)
						}
					}
				}
			} else if !strings.Contains(text, compact(source.Text)) {
				t.Fatalf("source paragraph D%d absent from growth page", source.D)
			}
		}
		for _, word := range p.Words {
			bottom := p.Height - 55
			if word.Y > p.Height-40 {
				footer := map[string]bool{"MadamGY": true, "·": true, "generated": true, options.Book1.Metadata.GenerationDate.Format("2006-01-02"): true, strconv.Itoa(pageNumber): true}
				if !footer[word.Text] {
					t.Fatalf("body text leaked into footer: %+v", word)
				}
				bottom = p.Height - 10
			}
			if word.X < 55 || word.XMax > p.Width-55 || word.Y < 60 || word.YMax > bottom {
				t.Fatalf("growth page text outside print margins: %+v", word)
			}
		}
	}
	if pageNumber == 0 {
		t.Fatal("growth log page missing")
	}
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	tab, closeTab := chromedp.NewContext(browser)
	defer closeTab()
	tab, stop := context.WithTimeout(tab, 30*time.Second)
	defer stop()
	var metrics struct {
		Height, Width, MinCellHeight float64
		BlankCells, Rows, Pictures   int
		Overflow                     bool
		Background                   string
	}
	err = chromedp.Run(tab,
		chromedp.EmulateViewport(643, 1123),
		emulation.SetEmulatedMedia().WithMedia("print"),
		chromedp.Navigate("about:blank"),
		chromedp.ActionFunc(func(ctx context.Context) error {
			frame, err := page.GetFrameTree().Do(ctx)
			if err != nil {
				return err
			}
			return page.SetDocumentContent(frame.Frame.ID, string(result.HTML)).Do(ctx)
		}),
		chromedp.Evaluate(`document.fonts.ready`, nil, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }),
		chromedp.Evaluate(`(() => {
 const log = document.querySelector('.growth-log-page');
 const cells = [...log.querySelectorAll('tbody td')];
 const box = log.getBoundingClientRect();
 return {Height:box.height, Width:box.width,
 MinCellHeight:Math.min(...cells.map(c=>c.getBoundingClientRect().height)),
 BlankCells:cells.filter(c=>c.textContent==='').length,
 Rows:log.querySelectorAll('tbody tr').length,
 Pictures:log.querySelectorAll('img,svg,canvas').length,
 Background:getComputedStyle(log).backgroundColor,
 Overflow:[...log.querySelectorAll('*')].some(e=>{const r=e.getBoundingClientRect();return r.left<box.left-.5||r.right>box.right+.5||r.bottom>box.bottom+.5;})};
})()`, &metrics),
	)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Height > 255*96/25.4 || metrics.MinCellHeight < 6.4*96/25.4 || metrics.BlankCells != 89 || metrics.Rows != 21 || metrics.Pictures != 0 || metrics.Overflow || metrics.Background != "rgb(255, 255, 255)" {
		t.Fatalf("unusable growth log writing area: %+v", metrics)
	}
	// A changed writing field must make the same blank-cell oracle fail.
	var changedBlankCells int
	if err := chromedp.Run(tab, chromedp.Evaluate(`(() => {const c=[...document.querySelectorAll('.growth-log-page tbody td')].find(c=>c.textContent==='');c.textContent='0';return [...document.querySelectorAll('.growth-log-page tbody td')].filter(c=>c.textContent==='').length;})()`, &changedBlankCells)); err != nil || changedBlankCells != 88 {
		t.Fatalf("blank-cell negative control: %d %v", changedBlankCells, err)
	}
	evidence, err := json.MarshalIndent(struct {
		Page, TotalPages int
		Metrics          any
		Scope            string
	}{pageNumber, len(pdf.Pages), metrics, "Production RenderReader with real English master, fixed source module, no personal growth values; full assembled-book acceptance remains separate."}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "layout.json"), evidence, 0600); err != nil {
		t.Fatal(err)
	}
	p := strconv.Itoa(pageNumber)
	if output, err := exec.CommandContext(ctx, "pdftoppm", "-f", p, "-l", p, "-scale-to", "1600", "-png", "-singlefile", path, filepath.Join(dir, "growth-log-page")).CombinedOutput(); err != nil {
		t.Fatalf("capture actual PDF page: %v: %s", err, output)
	}
	fmt.Printf("growth log production layout verified: page %d of %d, %d blank cells\n", pageNumber, len(pdf.Pages), metrics.BlankCells)
}
