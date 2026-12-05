package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func formattingText(n *html.Node) string {
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return text.String()
}

func formattingClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, value := range strings.Fields(a.Val) {
				if value == class {
					return true
				}
			}
		}
	}
	return false
}

func formattingReferralRow(n *html.Node) bool {
	if n.Data != "tr" {
		return false
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Data == "th" && compactAttr(child, "scope") == "row" && strings.TrimSpace(formattingText(child)) == "Who to approach" {
			return true
		}
	}
	return false
}

func TestReaderFormattingWarningRoles(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := paritySet(t, language)
			_, after := parityHTML(t, set)
			warnings := compactHTMLNodes(t, after, func(n *html.Node) bool {
				return n.Data == "div" && formattingClass(n, "warning")
			})
			for _, section := range set.Book1.Sections {
				if section.BlockID == "B1-017" || section.BlockID == "B1-019" || section.BlockID == "B1-023" || section.BlockID == "B1-024" {
					continue
				}
				trackers := append([]TrackerSpec(nil), section.Trackers...)
				for _, domain := range section.Domains {
					if domain.Tracker != nil {
						trackers = append(trackers, *domain.Tracker)
					}
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: when to seek advice") && strings.Contains(text, domain.RedFlag)
					}
					if !found {
						t.Errorf("%s red flag lost its own warning role", section.BlockID)
					}
					referrals := compactHTMLNodes(t, after, formattingReferralRow)
					found = false
					for _, referral := range referrals {
						text := formattingText(referral)
						found = found || strings.Contains(text, "Who to approach") && strings.Contains(text, domain.Referral)
					}
					if !found {
						t.Errorf("%s referral lost its own label", section.BlockID)
					}
				}
				for _, tracker := range trackers {
					if tracker.Alarm == "" {
						continue
					}
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: when this needs attention") && strings.Contains(text, tracker.Alarm)
					}
					if !found {
						t.Errorf("%s tracker alarm separated from warning heading", section.BlockID)
					}
				}
				if callout := section.Callout; callout != nil {
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: "+callout.Heading) && strings.Contains(text, callout.Body)
					}
					if !found {
						t.Errorf("%s callout severity lost", section.BlockID)
					}
				}
			}
		})
	}
	var body strings.Builder
	readerBlocks(&body, nativeSection(Section{BlockID: "source", Callout: &Callout{Severity: "info", Heading: "Exact heading", Body: "Exact <source> body"}}), "B1-01", nil)
	if !strings.Contains(body.String(), "Note: Exact heading") || strings.Contains(body.String(), `class="callout warning"`) || !strings.Contains(body.String(), "Exact &lt;source&gt; body") {
		t.Fatal("informational or escaped source text changed its role")
	}
}

func TestReaderSelectedWarningRoles(t *testing.T) {
	cases := []struct {
		name                         string
		bowel, food, training, night bool
	}{
		{name: "off"},
		{name: "bowel", bowel: true},
		{name: "food", food: true},
		{name: "training", training: true},
		{name: "night", night: true},
		{name: "all", bowel: true, food: true, training: true, night: true},
	}
	for _, held := range []bool{false, true} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("held=%t/%s", held, tc.name), func(t *testing.T) {
				stored, set := fixedDailyFixture(t, 36, held)
				set.Book1.ToiletTrainingSelected = tc.training
				set.Book1.ConstipationSelected = tc.bowel
				set.Book1.BedWettingSelected = tc.night
				set.Book1.FoodRefusalSelected = tc.food
				tracker := func(alarm string) TrackerSpec {
					return TrackerSpec{Title: "Source tracker", Columns: []string{"Observation"}, Prefilled: [][]string{{""}}, Alarm: alarm, Rows: 1}
				}
				set.Book1.Sections = []Section{
					{BlockID: "B1-017", TemplateID: "B1-TRACKER-01", Title: "Bowel", Trackers: []TrackerSpec{tracker("BOWEL ALARM")}},
					{BlockID: "B1-019", TemplateID: "B1-TRACKER-01", Title: "Food", Trackers: []TrackerSpec{tracker("FOOD ALARM")}},
					{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Domains: []DailyDomain{{ID: "DL-TOIL-01", Domain: "Training", RedFlag: "TRAINING FLAG", Referral: "TRAINING REFERRAL", Tracker: func() *TrackerSpec { v := tracker("TRAINING ALARM"); return &v }()}}},
					{BlockID: "B1-024", TemplateID: "B1-DAILY-01", Title: "Night", Domains: []DailyDomain{{ID: "DL-TOIL-03", Domain: "Night", RedFlag: "NIGHT FLAG", Referral: "NIGHT REFERRAL", Tracker: func() *TrackerSpec { v := tracker("NIGHT ALARM"); return &v }()}}},
				}
				if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
					t.Fatalf("fixture hold telemetry: %v", err)
				}
				before, _ := json.Marshal(set)
				native := NativeBindings(stored, set)
				options := fixedDailyOptions(set, native)
				wantPair := "none_selected"
				if held {
					wantPair = "held"
				}
				if options.PairedReferences.State != wantPair || options.PairedReferences.Reason == "" || len(options.PairedReferences.References) != 0 {
					t.Fatalf("paired outcome: %+v", options.PairedReferences)
				}
				doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var reader, legacy bytes.Buffer
				if err := RenderReaderHTML(&reader, doc, options); err != nil {
					t.Fatalf("reader: %v", err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatalf("legacy: %v", err)
				}
				if held && (!native.Books[0].Modules["B1-17"].Suppressed || len(native.Books[0].RecipeReferences) != 0 || !strings.Contains(reader.String(), models.SwallowingReviewMessage)) {
					t.Fatal("recorded hold or recipe suppression was lost")
				}
				check := func(t *testing.T, name, output string) {
					warnings := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Data == "div" && formattingClass(n, "warning") })
					referrals := compactHTMLNodes(t, output, formattingReferralRow)
					for value, selected := range map[string]bool{"BOWEL ALARM": tc.bowel, "FOOD ALARM": tc.food, "TRAINING ALARM": tc.training, "NIGHT ALARM": tc.night, "TRAINING FLAG": tc.training, "NIGHT FLAG": tc.night} {
						found := false
						for _, node := range warnings {
							text := formattingText(node)
							heading := "Warning: when this needs attention"
							if strings.HasSuffix(value, " FLAG") {
								heading = "Warning: when to seek advice"
							}
							found = found || strings.Contains(text, heading) && strings.Contains(text, value)
						}
						if found != selected || (!selected && strings.Contains(output, value)) {
							t.Errorf("%s warning %q present=%t, selected=%t", name, value, found, selected)
						}
					}
					for value, selected := range map[string]bool{"TRAINING REFERRAL": tc.training, "NIGHT REFERRAL": tc.night} {
						found := false
						for _, node := range referrals {
							text := formattingText(node)
							found = found || strings.Contains(text, "Who to approach") && strings.Contains(text, value)
						}
						if found != selected || (!selected && strings.Contains(output, value)) {
							t.Errorf("%s referral %q present=%t, selected=%t", name, value, found, selected)
						}
					}
				}
				check(t, "reader", reader.String())
				check(t, "legacy", legacy.String())
				t.Run("reader_pdf", func(t *testing.T) {
					if os.Getenv("BOOK_READER_NATIVE") != "1" {
						t.Skip("set BOOK_READER_NATIVE=1 for the public PDF reader")
					}
					result, err := RenderReader(context.Background(), native.Books[0], options)
					if err != nil {
						t.Fatal(err)
					}
					if len(result.PDF) == 0 || len(result.HTML) == 0 {
						t.Fatal("public reader returned incomplete output")
					}
					check(t, "reader PDF", string(result.HTML))
				})
				after, _ := json.Marshal(set)
				if !bytes.Equal(before, after) {
					t.Fatal("render changed source model")
				}
			})
		}
	}
}

func TestReaderWarningRecordedTrackerFailsClosed(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, selected := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%t/selected=%t", held, selected), func(t *testing.T) {
				stored, set := fixedDailyFixture(t, 36, held)
				set.Book1.ToiletTrainingSelected = selected
				set.Book1.Sections = []Section{{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Trackers: []TrackerSpec{{Title: "Source", Columns: []string{"Observation"}, Prefilled: [][]string{{"recorded observation"}}, Alarm: "SOURCE ALARM"}}}}
				native := NativeBindings(stored, set)
				options := fixedDailyOptions(set, native)
				doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var reader, legacy bytes.Buffer
				err = RenderReaderHTML(&reader, doc, options)
				if err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || reader.Len() != 0 {
					t.Fatalf("reader: %v", err)
				}
				result, err := RenderReader(context.Background(), native.Books[0], options)
				if err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.LayoutVersion != "" || result.RawDocument != nil || result.PreparedDocument != nil {
					t.Fatalf("reader result: %v", err)
				}
				err = RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1)
				if err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || legacy.Len() != 0 {
					t.Fatalf("legacy: %v", err)
				}
			})
		}
	}
}

func TestReaderSelectedWarningLanguageFailsClosed(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			stored, set := fixedDailyFixture(t, 36, false)
			stored.LanguageID = language
			set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
			set.Book1.ToiletTrainingSelected = true
			set.Book1.Sections = []Section{{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training"}}
			native := NativeBindings(stored, set)
			options := fixedDailyOptions(set, native)
			options.ExpectedLanguage = language
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateToiletMedicalSource(doc, options); err == nil || !strings.Contains(err.Error(), "selected toilet or medical source is unavailable in this language") {
				t.Fatalf("source guard: %v", err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "selected toilet or medical source is unavailable in this language") || out.Len() != 0 {
				t.Fatalf("reader output: %v", err)
			}
			result, err := RenderReader(context.Background(), native.Books[0], options)
			if err == nil || !strings.Contains(err.Error(), "selected toilet or medical source is unavailable in this language") || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.LayoutVersion != "" || result.RawDocument != nil || result.PreparedDocument != nil {
				t.Fatalf("reader result: %v", err)
			}
		})
	}
}

func TestReaderFormattingSafetyReferenceIdentity(t *testing.T) {
	for _, long := range []bool{false, true} {
		rule := "Exact source rule"
		if long {
			rule = strings.Repeat("Exact source rule. ", 100)
		}
		blocks := nativeSafety(Book2{SafetySOP: []SafetyGuideline{{SOPID: "SOP-001", Area: "Source area", Rule: rule, Status: "Source status", EvidenceTitle: "Exact evidence", EvidenceAuthority: "Source authority", EvidenceYear: "2026", SourceURL: "https://example.org/synthetic"}}})
		before, err := json.Marshal(blocks)
		if err != nil {
			t.Fatal(err)
		}
		var body strings.Builder
		readerBlocks(&body, blocks, "B2-07", nil)
		tables := compactHTMLNodes(t, body.String(), func(n *html.Node) bool { return n.Data == "table" })
		if len(tables) == 0 {
			t.Fatal("no safety record tables")
		}
		for _, table := range tables {
			headers := compactHTMLNodes(t, nodeHTML(table), func(n *html.Node) bool { return n.Data == "thead" })
			if len(headers) != 1 || !strings.Contains(formattingText(headers[0]), "SOP-001") {
				t.Fatal("safety record or long rule has no repeating source identity")
			}
		}
		for _, value := range []string{rule, "Source area", "Source status"} {
			if strings.Count(body.String(), value) != 1 {
				t.Fatalf("source value was lost or duplicated: %q", value)
			}
		}
		for _, value := range []string{"Exact evidence", "Source authority", "2026", "https://example.org/synthetic"} {
			if strings.Count(string(before), value) != 1 || strings.Contains(body.String(), value) {
				t.Fatalf("evidence must remain in the raw record only: %q", value)
			}
		}
		for _, label := range []string{"Evidence title", "Evidence authority", "Evidence year", "Source URL"} {
			if strings.Contains(body.String(), label) {
				t.Fatalf("parent safety record prints evidence field %q", label)
			}
		}
		after, err := json.Marshal(blocks)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("safety projection changed the raw source record")
		}
	}
}

func nodeHTML(n *html.Node) string {
	var b strings.Builder
	_ = html.Render(&b, n)
	return b.String()
}

func TestReaderFormattingPreservesContentOwnership(t *testing.T) {
	set := paritySet(t, "en")
	n := NativeBindings(profile.Stored{}, set)
	before, _ := json.Marshal(n.Books[0])
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	roles := 0
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		original := n.Books[0].Modules[node.Module.Code].Blocks
		copied := node.Module.Content.Blocks
		for i := range original {
			if copied[i].Role != original[i].Role {
				t.Fatal("Reader lost presentation role")
			}
			if copied[i].Role != "" {
				roles++
			}
		}
		plain := append([]bookdocx.Block(nil), original...)
		for i := range plain {
			plain[i].Role = ""
			if plain[i].Table != nil {
				table := *plain[i].Table
				table.KeyValue = false
				plain[i].Table = &table
			}
		}
		if nativeContentHash(original) != nativeObjectHash(plain) {
			t.Fatal("presentation changed source-content revision")
		}
		for i := range plain {
			if plain[i].Paragraph != nil {
				p := *plain[i].Paragraph
				p.Runs = append([]bookdocx.Run(nil), p.Runs...)
				p.Runs[0].Text += " changed source"
				plain[i].Paragraph = &p
				if nativeContentHash(original) == nativeContentHash(plain) {
					t.Fatal("real source change did not change revision")
				}
				break
			}
		}
	}
	if roles < 3 {
		t.Fatal("role round trip not exercised")
	}
	after, _ := json.Marshal(n.Books[0])
	if string(before) != string(after) {
		t.Fatal("content hashing or Reader changed the caller")
	}
}
