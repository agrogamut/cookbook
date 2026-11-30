package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestReaderWritingRulePreservesSource(t *testing.T) {
	for _, tc := range []struct {
		name, style, text string
		inside, rule      bool
	}{
		{"numbered", "", "1.  __________", true, true},
		{"unnumbered", "", "__________", true, true},
		{"outside-form", "", "1.  __________", false, false},
		{"recorded-text", "", "1.  recorded ____", true, false},
		{"mixed-number", "", "1. ___2___", true, false},
		{"styled", "ListBullet", "1.  __________", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &bookdocx.ReaderParagraph{Style: tc.style, SourceSlot: "source/question/1", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: tc.text, Bold: true}}}}
			doc := bookdocx.ReaderDocument{}
			if tc.inside {
				doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Style: "Heading2", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Questions"}}}}})
			}
			doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: p})
			before, _ := json.Marshal(doc)
			body := string(readerBody(doc, readerTestLocale(t, "en")))
			if strings.Contains(body, `class="reader-writing-rule"`) != tc.rule {
				t.Fatalf("unexpected writing rule: %s", body)
			}
			if !strings.Contains(body, `data-slot="source/question/1"`) || !strings.Contains(body, "<strong>") {
				t.Fatal("source slot or label styling lost")
			}
			if !tc.rule && !strings.Contains(body, tc.text) {
				t.Fatal("ordinary source text changed")
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("writing source mutated")
			}
		})
	}
}

func TestReaderWritingRulesNativeSourceGeometry(t *testing.T) {
	defer ShutdownBrowser()
	for _, book := range []int{1, 2} {
		for _, language := range []string{"en", "bn", "hi"} {
			t.Run(fmt.Sprintf("book%d-%s", book, language), func(t *testing.T) {
				doc := readerFixture(t, book, language)
				start, end := -1, -1
				for i, node := range doc.Nodes {
					if readerWritingLine(node.Paragraph) {
						if start < 0 {
							start = i - 1
						}
						end = i + 1
					} else if start >= 0 {
						break
					}
				}
				if start < 0 || end-start != 6 || doc.Nodes[start].Paragraph.Style != "Heading2" {
					t.Fatal("five original question lines missing")
				}
				doc.Nodes = doc.Nodes[start:end]
				before, _ := json.Marshal(doc)
				body := string(readerBody(doc, readerTestLocale(t, language)))
				if strings.Count(body, `class="reader-writing-rule"`) != 5 {
					t.Fatal("five source writing spaces not rendered")
				}
				for _, node := range doc.Nodes[1:] {
					if slot := node.Paragraph.SourceSlot; slot == "" || !strings.Contains(body, `data-slot="`+slot+`"`) {
						t.Fatal("original writing-line slot missing")
					}
				}
				_, pages := readerNativePDF(t, language, `<div style="height:205mm">PRECEDING</div>`+body)
				if len(pages) != 2 || strings.Contains(pages[0], "1.") {
					t.Fatalf("question form split across pages: %q", pages)
				}
				for n := 1; n <= 5; n++ {
					if strings.Count(pages[1], fmt.Sprintf("%d.", n)) != 1 {
						t.Fatalf("source question label %d lost or duplicated", n)
					}
				}
				if strings.Contains(pages[1], "_") {
					t.Fatal("source writing rule still printed as wrapping glyphs")
				}
				assertReaderWritingRuleGeometry(t, doc)
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("question source changed during layout")
				}
			})
		}
	}
}

func assertReaderWritingRuleGeometry(t *testing.T, doc bookdocx.ReaderDocument) {
	t.Helper()
	var document bytes.Buffer
	options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: doc.Language, Title: readerCatalog.Items["growth_metadata_title"].Canonical}}}
	if doc.Book == 2 {
		options = ReaderOptions{Book2: &Book2{Metadata: Metadata{Language: doc.Language, Title: readerCatalog.Items["recipe_metadata_title"].Canonical}}}
	}
	options.Book1SourceContract = Book1SourceLegacyUnbound
	options.ExpectedBook, options.ExpectedLanguage = doc.Book, doc.Language
	if err := RenderReaderHTML(&document, doc, options); err != nil {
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
		Rows, Labels                    int
		MinWidth, MinHeight, MinSpacing float64
		Overflow                        bool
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
const rows = [...document.querySelectorAll('.reader-writing-line')], rules = rows.map(r=>r.querySelector('.reader-writing-rule').getBoundingClientRect());
return {Rows: rows.length, Labels: document.querySelectorAll('.reader-writing-label').length,
 MinWidth: Math.min(...rules.map(r=>r.width)), MinHeight: Math.min(...rules.map(r=>r.height)),
 MinSpacing: Math.min(...rules.slice(1).map((r,i)=>r.bottom-rules[i].bottom)),
 Overflow: rows.some((row,i)=>{const p=row.getBoundingClientRect(), r=rules[i]; return row.scrollWidth>row.clientWidth+1||r.left<p.left-.1||r.right>p.right+.1;})};
})()`, &metrics),
	)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Rows != 5 || metrics.Labels != 5 || metrics.MinWidth < 155*96/25.4 || metrics.MinHeight < 18*96/25.4-.1 || metrics.MinSpacing < 24*96/25.4-.1 || metrics.Overflow {
		t.Fatalf("question writing space invalid: %+v", metrics)
	}
	t.Logf("writing geometry in CSS pixels: %+v", metrics)
}
