package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/growth"
)

func chartTitlePlacementError(title string, pages []string, imagePage int) error {
	want := strings.Join(strings.Fields(title), "")
	count := 0
	for _, page := range pages {
		count += strings.Count(strings.Join(strings.Fields(page), ""), want)
	}
	if count != 1 || imagePage < 1 || imagePage > len(pages) || strings.Count(strings.Join(strings.Fields(pages[imagePage-1]), ""), want) != 1 {
		return fmt.Errorf("chart title %q occurs %d times and must accompany image on page %d", title, count, imagePage)
	}
	return nil
}

func TestWHOChartTitlePlacementControls(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pages     []string
		imagePage int
		valid     bool
	}{
		{"together", []string{"other", "Weight-for-age (male, 2006)"}, 2, true},
		{"detached", []string{"Weight-for-age (male, 2006)", "other"}, 2, false},
		{"missing", []string{"other", "other"}, 2, false},
		{"duplicate", []string{"Weight-for-age (male, 2006)", "Weight-for-age (male, 2006)"}, 2, false},
		{"duplicate-same-page", []string{"Weight-for-age (male, 2006) Weight-for-age (male, 2006)"}, 1, false},
		{"missing-page", []string{"Weight-for-age (male, 2006)"}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := chartTitlePlacementError("Weight-for-age (male, 2006)", tc.pages, tc.imagePage); (err == nil) != tc.valid {
				t.Fatalf("unexpected placement result: %v", err)
			}
		})
	}
}

func assertWHOChartTitlePages(t *testing.T, ctx context.Context, path string, blocks []bookdocx.Block) {
	t.Helper()
	want := map[[32]byte]string{}
	for i, block := range blocks {
		if block.Image != nil && strings.HasPrefix(block.Source, "who-chart/") {
			if i == 0 || blocks[i-1].Paragraph == nil {
				t.Fatal("chart lacks source title")
			}
			want[chartPixels(t, block.Image.Data)] = parentBook2Runs(blocks[i-1].Paragraph.Runs)
		}
	}
	if len(want) == 0 {
		t.Fatal("title placement requires actual chart images")
	}
	raw, err := exec.CommandContext(ctx, "pdftotext", "-raw", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	list, err := exec.CommandContext(ctx, "pdfimages", "-list", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(t.TempDir(), "title-chart")
	if output, err := exec.CommandContext(ctx, "pdfimages", "-png", path, prefix).CombinedOutput(); err != nil {
		t.Fatalf("title image extraction: %v %s", err, output)
	}
	seen := map[[32]byte]int{}
	for _, line := range strings.Split(string(list), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[2] != "image" || fields[3] != "1000" || fields[4] != "650" {
			continue
		}
		page, err := strconv.Atoi(fields[0])
		if err != nil {
			t.Fatal(err)
		}
		index, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(fmt.Sprintf("%s-%03d.png", prefix, index))
		if err != nil {
			t.Fatal(err)
		}
		hash := chartPixels(t, data)
		title, ok := want[hash]
		if !ok {
			t.Fatal("unrecognized chart pixels in title placement check")
		}
		seen[hash]++
		if err := chartTitlePlacementError(title, strings.Split(string(raw), "\f"), page); err != nil {
			t.Error(err)
		}
		t.Logf("CHART_TITLE_PAGE title=%q page=%d image_sha256=%x", title, page, hash)
	}
	for hash, title := range want {
		if seen[hash] != 1 {
			t.Errorf("chart %q occurs %d times, want 1", title, seen[hash])
		}
	}
}

func chartPixels(t *testing.T, data []byte) [32]byte {
	t.Helper()
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return chartPixelHash(im)
}

func chartPixelHash(im image.Image) [32]byte {
	var pixels []byte
	for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
		for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
			r, g, b, a := im.At(x, y).RGBA()
			pixels = append(pixels, byte(r>>8), byte(g>>8), byte(b>>8), byte(a>>8))
		}
	}
	return sha256.Sum256(pixels)
}

func TestWHOChartBothRenderersPDFGeometry(t *testing.T) {
	if os.Getenv("BOOK_WHO_CHART_PDF") != "1" {
		t.Skip("set BOOK_WHO_CHART_PDF=1 during the coordinated PDF window")
	}
	defer ShutdownBrowser()
	root := os.Getenv("BOOK_WHO_CHART_OUTPUT")
	if root == "" {
		root = t.TempDir()
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, renderer := range []string{"native", "legacy"} {
		for _, sex := range []string{"male", "female"} {
			t.Run(renderer+"/"+sex, func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				input := chartFixture(sex, 1000)
				older := chartFixture(sex, 2400)
				younger := chartFixture(sex, 400)
				weight, length, circumference := 9.0, 75.0, 45.0
				younger.Growth[0].WeightKg, younger.Growth[0].HeightCm, younger.Growth[0].HeadCircumferenceCm = &weight, &length, &circumference
				younger.Growth[0].MeasurementPosition = growth.Recumbent
				s.Sex = sex
				s.DateOfBirth = input.DateOfBirth
				s.Growth = append(younger.Growth, input.Growth...)
				s.Growth = append(s.Growth, older.Growth...)
				bindChartFixture(&set, s)
				set.Book1.Sections = append(set.Book1.Sections, recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections)))
				n := NativeBindings(s, set)
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				var result ReaderResult
				var err error
				if renderer == "native" {
					result, err = RenderReader(ctx, n.Books[0], fixedGuidanceReaderOptions(t, s, set, n))
				} else {
					var pair [2]LegacyPairResult
					pair, err = RenderLegacyPair(ctx, set, n.PairedReferenceExpectation())
					if err == nil {
						result.HTML, result.PDF = pair[0].HTML, pair[0].PDF
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(root, "synthetic-who-chart-"+renderer+"-"+sex+".pdf")
				_, pages := parityPDFText(t, path, result.PDF)
				parityPDFBounds(t, path)
				assertWHOChartTitlePages(t, ctx, path, n.Books[0].Modules["B1-10"].Blocks)
				if err := os.WriteFile(strings.TrimSuffix(path, ".pdf")+".html", result.HTML, 0600); err != nil {
					t.Fatal(err)
				}
				want := map[[32]byte]bool{}
				for _, b := range n.Books[0].Modules["B1-10"].Blocks {
					if b.Image != nil {
						want[chartPixels(t, b.Image.Data)] = true
					}
				}
				if len(want) != 9 {
					t.Fatalf("expected 9 unique reference charts including weight-for-length, got %d", len(want))
				}
				prefix := filepath.Join(root, "extract-"+renderer+"-"+sex)
				if out, err := exec.CommandContext(ctx, "pdfimages", "-png", path, prefix).CombinedOutput(); err != nil {
					t.Fatalf("PDF image extraction: %v %s", err, out)
				}
				paths, err := filepath.Glob(prefix + "-*.png")
				if err != nil {
					t.Fatal(err)
				}
				seen := map[[32]byte]bool{}
				for _, p := range paths {
					b, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					cfg, err := png.DecodeConfig(bytes.NewReader(b))
					if err != nil {
						t.Fatal(err)
					}
					if cfg.Width != 1000 || cfg.Height != 650 {
						continue
					}
					h := chartPixels(t, b)
					if !want[h] {
						t.Fatalf("PDF changed chart geometry/pixels: %s", p)
					}
					seen[h] = true
				}
				if len(seen) != len(want) {
					t.Fatalf("PDF retained%dof%dchart images", len(seen), len(want))
				}
				list, err := exec.CommandContext(ctx, "pdfimages", "-list", path).Output()
				if err != nil {
					t.Fatal(err)
				}
				placements := 0
				for _, line := range strings.Split(string(list), "\n") {
					f := strings.Fields(line)
					if len(f) >= 14 && f[2] == "image" && f[3] == "1000" && f[4] == "650" {
						if f[12] != f[13] {
							t.Fatalf("chart aspect distortion inPDF: %s", line)
						}
						placements++
					}
				}
				if placements != 9 {
					t.Fatalf("PDF chart placements=%d", placements)
				}
				t.Logf("SYNTHETIC_CHART_PDF renderer=%s sex=%s pages=%d unchanged_chart_images=%d pdf_sha256=%x path=%s", renderer, sex, pages, len(seen), sha256.Sum256(result.PDF), path)
			})
		}
	}
}
