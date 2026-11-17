package book

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

func TestReaderFormattingNativeGeometry(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for printed layout geometry")
	}
	defer ShutdownBrowser()
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				set := paritySet(t, language)
				if number == 2 {
					set = parityBook2(t, language)
				}
				for _, name := range []string{"PARITY_B2_Child_DisplayName", strings.Repeat("W", 20), strings.Repeat("W", 21), strings.Repeat("W", 45), strings.Repeat("W", 46), strings.Repeat("W", 100)} {
					set.Book1.Child.DisplayName, set.Book2.Child.DisplayName = name, name
					_, document := parityBookHTML(t, set, number)
					document = strings.Replace(document, "</head>", `<style>body { width:170mm; margin:0; }</style></head>`, 1)
					ctx, cancel := chromedp.NewContext(browser)
					ctx, timeout := context.WithTimeout(ctx, 45*time.Second)
					var failures []string
					err = chromedp.Run(ctx,
						emulation.SetEmulatedMedia().WithMedia("print"),
						emulation.SetDeviceMetricsOverride(643, 2000, 1, false),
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
							const failures = [];
							const cover = document.querySelector('.cover').getBoundingClientRect();
							const title = document.querySelector('.cover h1');
							const range = document.createRange(); range.selectNodeContents(title);
							if (document.body.classList.contains('book2')) {
								const separator = document.querySelector('.cover-kicker').getBoundingClientRect();
								const firstLine = range.getClientRects()[0];
								if (!firstLine || firstLine.top - separator.bottom < 2) failures.push('cover title touches separator: gap=' + (firstLine ? firstLine.top - separator.bottom : 'missing'));
							}
							for (const rect of range.getClientRects()) {
								if (rect.left < cover.left - 0.1 || rect.right > cover.right + 0.1 || rect.bottom > cover.bottom + 0.1) failures.push('cover text outside cover');
							}
							const card = document.querySelector('.cover-card').getBoundingClientRect();
							if (card.bottom > cover.bottom + 0.1) failures.push('cover card spills beyond cover: card=' + card.bottom + ' cover=' + cover.bottom + ' title=' + title.getBoundingClientRect().height);
							for (const box of document.querySelectorAll('.reader-flow td .write-line')) {
								const rect = box.getBoundingClientRect(), cell = box.closest('td').getBoundingClientRect();
								if (rect.right > cell.right + 0.1 || rect.left < cell.left - 0.1) failures.push('writing border outside cell');
							}
							if (!document.querySelector('.reader-flow td .write-line')) failures.push('no writing boxes exercised');
							return failures;
						})()`, &failures),
					)
					timeout()
					cancel()
					if err != nil {
						t.Fatal(err)
					}
					if len(failures) != 0 {
						t.Errorf("name length %d: %v", len(name), failures)
					}
					if number == 2 && (len(name) == 100 || name == "PARITY_B2_Child_DisplayName") {
						ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
						pdf, err := PrintPDF(ctx, []byte(document), Metadata{Language: language})
						cancel()
						if err != nil {
							t.Fatal(err)
						}
						dir := os.Getenv("BOOK_READER_EVIDENCE_DIR")
						if dir == "" {
							dir = t.TempDir()
						}
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						path := filepath.Join(dir, fmt.Sprintf("cover-%d-%s.pdf", len(name), language))
						text, _ := parityPDFText(t, path, pdf)
						if !strings.Contains(text, name) {
							t.Fatal("printed long name lost characters")
						}
						parityPDFBounds(t, path)
					}
				}
			})
		}
	}
}

func TestReaderFormattingSafetyNativeContinuation(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			var body, rule strings.Builder
			for i := 0; i < 120; i++ {
				fmt.Fprintf(&rule, "RULE-%03d exact synthetic source 0.005 g.\n", i)
			}
			readerContextStart(&body, "Synthetic safety module", "")
			readerBlocks(&body, nativeSafety(Book2{SafetySOP: []SafetyGuideline{{SOPID: "SOP-CONTINUE-001", Area: "Synthetic source area", Rule: rule.String(), EvidenceTitle: "EVIDENCE-END-001", EvidenceAuthority: "Exact authority", EvidenceYear: "2026", SourceURL: "https://example.invalid/synthetic"}}}), "B2-07", nil)
			body.WriteString("</tbody></table>")
			_, pages := readerNativePDF(t, language, body.String())
			if len(pages) < 2 {
				t.Fatal("continuation not exercised")
			}
			for i, text := range pages {
				for _, field := range []string{"RULE-", "Synthetic source area", "EVIDENCE-END-001", "Exact authority", "2026", "https://example.invalid/synthetic"} {
					if strings.Contains(text, field) && !strings.Contains(text, "SOP-CONTINUE-001") {
						t.Errorf("page %d lost safety record identity for %q", i+1, field)
					}
				}
			}
			text := strings.Join(pages, "\n")
			for i := 0; i < 120; i++ {
				if strings.Count(text, fmt.Sprintf("RULE-%03d", i)) != 1 {
					t.Fatalf("rule occurrence %d lost or duplicated", i)
				}
			}
			for _, field := range []string{"Synthetic source area", "EVIDENCE-END-001", "Exact authority", "2026", "https://example.invalid/synthetic"} {
				if strings.Count(text, field) != 1 {
					t.Fatalf("source field lost or duplicated: %q", field)
				}
			}
		})
	}
}
