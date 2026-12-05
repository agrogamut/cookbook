package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func recordedPlanCell(t *testing.T, page, label, value string) {
	t.Helper()
	doc := parseParentHTML(t, page)
	found := false
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var cells []string
			for cell := n.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == html.ElementNode && (cell.Data == "th" || cell.Data == "td") {
					cells = append(cells, compactNodeText(cell))
				}
			}
			if len(cells) == 2 && strings.TrimSpace(cells[0]) == label && cells[1] == value {
				found = true
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if !found {
		t.Fatalf("missing exact recorded cell %q = %q", label, value)
	}
}

func TestRecordedGrowthPlanCurrentPDF(t *testing.T) {
	if os.Getenv("BOOK_RECORDED_GROWTH_PLAN_PDF") != "1" {
		t.Skip("set BOOK_RECORDED_GROWTH_PLAN_PDF=1 in an admitted PDF window")
	}
	root := os.Getenv("BOOK_RECORDED_GROWTH_PLAN_OUTPUT")
	if root == "" {
		root = t.TempDir()
	}
	dir, err := os.MkdirTemp(root, "recorded-growth-plan-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SYNTHETIC_CURRENT_CONTRACT output=%s; text and sheet bounds do not establish visual acceptance", dir)
	defer ShutdownBrowser()
	full := profile.GrowthPlan{Target: "Recorded 12.50 kg", TargetDate: "2026-12-31", Plan: "Recorded follow-up wording", RecordedBy: "Dr Roy", Source: "Source ID"}
	long := full
	long.Target = strings.Repeat("x", 550) + " target-end"
	const repeatedPlanText = "Recorded wording. "
	const planRepetitions = 90
	const planEnding = "Final recorded line: ওজন, वजन."
	long.Plan = strings.Repeat(repeatedPlanText, planRepetitions) + " " + planEnding
	for _, held := range []bool{false, true} {
		for _, tc := range []struct {
			name string
			plan *profile.GrowthPlan
		}{{"absent", nil}, {"plan-only", &profile.GrowthPlan{Plan: "Recorded follow-up wording", RecordedBy: "Dr Roy", Source: "Source ID"}}, {"full", &full}, {"long", &long}} {
			t.Run(fmt.Sprintf("held=%t/%s", held, tc.name), func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				s.GrowthPlan = tc.plan
				set.Book1.Sections = insertRecordedGrowthPlan(set.Book1.Sections, tc.plan)
				if held {
					s.LinkedSwallowingConcern = true
					set = fixedGuidanceHeldFixture(t, s, set)
				}
				n := NativeBindings(s, set)
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				reader, err := RenderReader(ctx, n.Books[0], fixedGuidanceReaderOptions(t, s, set, n))
				if err != nil {
					t.Fatal(err)
				}
				var page bytes.Buffer
				if err := RenderHTML(&page, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				legacy, err := PrintPDF(ctx, page.Bytes(), set.Book1.Metadata)
				if err != nil {
					t.Fatal(err)
				}
				for name, pdf := range map[string][]byte{"reader": reader.PDF, "legacy": legacy} {
					prefix := fmt.Sprintf("%s-held-%t-%s", name, held, tc.name)
					body := reader.HTML
					if name == "legacy" {
						body = page.Bytes()
					}
					if err := os.WriteFile(filepath.Join(dir, prefix+".html"), body, 0600); err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(dir, prefix+".pdf")
					text, pages := parityPDFText(t, path, pdf)
					t.Logf("SYNTHETIC_CURRENT_CONTRACT %s pages=%d sha256=%x", prefix, pages, sha256.Sum256(pdf))
					parityPDFBounds(t, path)
					if tc.plan == nil {
						if strings.Contains(text, "Recordedmeasurementplan") {
							t.Fatal("absent plan printed")
						}
						continue
					}
					for _, row := range recordedGrowthPlanSection(tc.plan).Rows {
						recordedText := text
						if tc.name == "long" && row.Label == "Recorded measurement plan" {
							// Remove only the known footer and heading between continuation pages.
							footer := "MadamGY·generated" + set.Book1.Metadata.GenerationDate.Format("2006-01-02")
							continuation := regexp.MustCompile(regexp.QuoteMeta(footer) + `[0-9]+GrowthtargetsRECORDEDMEASUREMENTPLAN`)
							recordedText = continuation.ReplaceAllString(recordedText, "")
							repeated := strings.Join(strings.Fields(repeatedPlanText), "")
							ending := strings.Join(strings.Fields(planEnding), "")
							if strings.Count(recordedText, repeated) != planRepetitions || strings.Count(recordedText, ending) != 1 {
								t.Fatalf("%s PDF changed the recorded plan repetition or ending count", name)
							}
						}
						if !strings.Contains(recordedText, strings.Join(strings.Fields(row.Note), "")) {
							t.Fatalf("%s PDF lost recorded text %q", name, row.Note)
						}
					}
				}
			})
		}
	}
}

func TestRecordedGrowthPlanCurrentContractCollisions(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, collision := range []string{"Source ID", "Recipe ID", "Original recipe ID", "SOP ID"} {
			for _, field := range []string{"target", "plan", "recorded_by", "source"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, field, collision), func(t *testing.T) {
					s, set := fixedGuidanceFixture(t)
					p := &profile.GrowthPlan{Target: "Original target", TargetDate: "2026-12-31", Plan: "Original wording", RecordedBy: "Dr Roy", Source: "Original note"}
					switch field {
					case "target":
						p.Target = collision
					case "plan":
						p.Plan = collision
					case "recorded_by":
						p.RecordedBy = collision
					case "source":
						p.Source = collision
					}
					s.GrowthPlan = p
					set.Book1.Sections = insertRecordedGrowthPlan(set.Book1.Sections, p)
					if held {
						s.LinkedSwallowingConcern = true
						set = fixedGuidanceHeldFixture(t, s, set)
					}
					n := NativeBindings(s, set)
					options := fixedGuidanceReaderOptions(t, s, set, n)
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					prepared, err := PrepareParentReader(doc, options)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, node := range prepared.Nodes {
						if node.Module != nil && node.Module.Code == "B1-12" {
							found = true
							if !reflect.DeepEqual(node.Module.Content.Blocks, n.Books[0].Modules["B1-12"].Blocks) {
								t.Fatal("native preparation rewrote recorded plan")
							}
						}
					}
					if !found {
						t.Fatal("current B1-12 was omitted")
					}
					var native, legacy bytes.Buffer
					if err := RenderReaderHTML(&native, doc, options); err != nil {
						t.Fatal(err)
					}
					if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
						t.Fatal(err)
					}
					for _, row := range recordedGrowthPlanSection(p).Rows {
						recordedPlanCell(t, native.String(), row.Label, row.Note)
						recordedPlanCell(t, legacy.String(), row.Label, row.Note)
					}
				})
			}
		}
		for _, p := range []*profile.GrowthPlan{nil, {}} {
			s, set := fixedGuidanceFixture(t)
			s.GrowthPlan = p
			if held {
				s.LinkedSwallowingConcern = true
				set = fixedGuidanceHeldFixture(t, s, set)
			}
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B1-12" {
					t.Fatal("empty B1-12 reached current reader")
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, fixedGuidanceReaderOptions(t, s, set, n)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
