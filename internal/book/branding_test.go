package book

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"golang.org/x/net/html"
)

func TestBrandingReaderArtwork(t *testing.T) {
	for _, asset := range []struct {
		name, digest string
		data         []byte
	}{
		{"watermark", "ad251d54a6d11096d69f0a41a072ee2cf39eec33f540ec3d400918a28163430a", watermarkJPEG},
		{"wordmark", "51b98b33a0095b652605be21911edf4fb1042b9528e3d317c6de1d9ecfe4e4f1", logoJPEG},
	} {
		if got := fmt.Sprintf("%x", sha256.Sum256(asset.data)); got != asset.digest {
			t.Fatalf("original %s asset changed: %s", asset.name, got)
		}
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			for _, length := range []int{20, 21, 45, 46, 100} {
				t.Run(fmt.Sprintf("%s/book%d/name%d", language, number, length), func(t *testing.T) {
					document := formattingReaderHTML(t, number, language, strings.Repeat("W", length))
					images := compactHTMLNodes(t, document, func(n *html.Node) bool { return n.Data == "img" })
					watermarks, scatter, corners, heroes := 0, 0, 0, 0
					for _, img := range images {
						switch {
						case compactClass(img, "watermark"):
							watermarks++
							if compactAttr(img, "src") != string(watermarkDataURI) {
								t.Fatal("watermark does not use the original embedded asset")
							}
						case compactClass(img, "food-scatter"):
							scatter++
							want := ""
							for class, asset := range map[string]string{"fs-a": "dimsum", "fs-b": "noodle-roll", "fs-c": "tteokbokki", "fs-d": "coconut"} {
								if compactClass(img, class) {
									want = string(coverArt[asset])
								}
							}
							if want == "" || compactAttr(img, "src") != want {
								t.Fatal("page artwork differs from the supplied illustration")
							}
						case compactClass(img, "corner-art"):
							corners++
						case compactClass(img, "cover-hero"):
							heroes++
							if compactAttr(img, "src") != string(coverArt["kids-cooking"]) {
								t.Fatal("cover illustration changed")
							}
						}
					}
					if corners != 4 {
						t.Fatalf("cover artwork count = %d, want 4", corners)
					}
					if number == 1 && (watermarks != 1 || scatter != 0 || heroes != 0) {
						t.Fatalf("Book 1 artwork: watermark=%d scatter=%d hero=%d", watermarks, scatter, heroes)
					}
					if number == 2 && (watermarks != 1 || scatter != 4 || heroes != 1) {
						t.Fatalf("Book 2 artwork: watermark=%d scatter=%d hero=%d", watermarks, scatter, heroes)
					}
				})
			}
		}
	}
}

func TestBrandingPrintStylesAndCoverFit(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for actual print styles and cover geometry")
	}
	defer ShutdownBrowser()
	browser, err := sharedBrowser()
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			for _, length := range []int{20, 21, 45, 46, 100} {
				t.Run(fmt.Sprintf("%s/book%d/name%d", language, number, length), func(t *testing.T) {
					document := formattingReaderHTML(t, number, language, strings.Repeat("W", length))
					document = strings.Replace(document, "</head>", `<style>body { width:170mm; margin:0; }</style></head>`, 1)
					ctx, closeTab := chromedp.NewContext(browser)
					defer closeTab()
					ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
					defer cancel()
					await := func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }
					var failures []string
					err := chromedp.Run(ctx,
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
						chromedp.ActionFunc(func(context.Context) error { t.Log("print document installed"); return nil }),
						chromedp.Evaluate(`document.fonts.ready`, nil, await),
						chromedp.ActionFunc(func(context.Context) error { t.Log("print fonts ready"); return nil }),
						chromedp.Poll(`[...document.querySelectorAll('.watermark,.food-scatter,.cover .corner-art,.cover .cover-hero')].every(img => img.complete && img.naturalWidth > 0)`, nil),
						chromedp.ActionFunc(func(context.Context) error { t.Log("print artwork loaded"); return nil }),
						chromedp.Evaluate(`(() => {
							const failures = [], style = getComputedStyle(document.body);
							const palette = {'--brand':'#ff5858','--brand-deep':'#c23c34','--surface':'#fffcf6','--accent':'#9a5b12','--tint':'#fdeee9','--ink':'#1a1a1a'};
							for (const [key, value] of Object.entries(palette)) {
								if (style.getPropertyValue(key).trim() !== value) failures.push(key + ' changed');
							}
							const heading = document.querySelector('.reader-flow h2');
							if (!heading || getComputedStyle(heading).color !== 'rgb(194, 60, 52)') failures.push('heading lost original coral');
							const book2 = document.body.classList.contains('book2');
							const repeating = [...document.querySelectorAll('.watermark,.food-scatter')];
							if (repeating.length !== (book2 ? 5 : 1)) failures.push('wrong repeating artwork');
							for (const img of document.querySelectorAll('.watermark,.food-scatter,.cover .corner-art,.cover .cover-hero')) {
								const s = getComputedStyle(img), r = img.getBoundingClientRect();
								if (s.display === 'none' || s.visibility !== 'visible' || Number(s.opacity) <= 0 || r.width <= 0 || r.height <= 0 || !img.complete || !img.naturalWidth) failures.push('hidden or missing artwork: ' + img.className);
							}
							for (const img of repeating) {
								const s = getComputedStyle(img), food = img.classList.contains('food-scatter'), mm = food ? 34 : 120;
								if (s.position !== 'fixed' || s.zIndex !== '-1' || Math.abs(parseFloat(s.width) - mm * 96 / 25.4) > 0.1 || Number(s.opacity) !== (food ? 0.17 : 0.12)) failures.push('repeating artwork geometry changed');
							}
							const cover = document.querySelector('.cover').getBoundingClientRect(), card = document.querySelector('.cover-card');
							if (getComputedStyle(card).backgroundColor !== 'rgb(255, 252, 246)') failures.push('cover lost cream ground');
							if (card.getBoundingClientRect().bottom > cover.bottom + 0.1) failures.push('cover card spills beyond cover');
							return failures;
						})()`, &failures),
					)
					if err != nil {
						t.Fatal(err)
					}
					if len(failures) != 0 {
						t.Fatal(strings.Join(failures, "; "))
					}
				})
			}
		}
	}
}
