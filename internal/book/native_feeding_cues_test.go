package book

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestFeedingCueSelection(t *testing.T) {
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	onset, expired, boundary := asOf.AddDate(0, 0, -3), 2, 3
	for _, tc := range []struct {
		name, field, value, class string
		onset                     *time.Time
		expiry                    *int
		want                      bool
	}{
		{name: "absent"},
		{name: "selected", field: models.FeedingCueConcernField, value: "Present", want: true},
		{name: "engine value casing", field: models.FeedingCueConcernField, value: "present", want: true},
		{name: "different value", field: models.FeedingCueConcernField, value: "Yes"},
		{name: "negative", field: models.FeedingCueConcernField, value: "Absent"},
		{name: "wrong field", field: "force_feeding_or_cue_issue", value: "Present"},
		{name: "expired", field: models.FeedingCueConcernField, value: "Present", class: "acute", onset: &onset, expiry: &expired},
		{name: "last recorded day", field: models.FeedingCueConcernField, value: "Present", class: "acute", onset: &onset, expiry: &boundary, want: true},
		{name: "no invented window", field: models.FeedingCueConcernField, value: "Present", class: "acute", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := swallowingSet()
			s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0)}
			if tc.field != "" {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: tc.field, FlagValue: tc.value, Class: tc.class, OnsetDate: tc.onset, ExpiresAfterDays: tc.expiry}}
			}
			cp, notes, err := s.ToChildProfile(asOf)
			if err != nil {
				t.Fatal(err)
			}
			n := NativeBindings(s, set)
			source, _ := feedingCueParts(n.Books[0].Modules["B1-28"])
			if (len(source) > 0) != tc.want || cp.HasFeedingCueConcern() != tc.want {
				t.Fatalf("source=%d, active=%v, want=%v", len(source), cp.HasFeedingCueConcern(), tc.want)
			}
			if tc.want && !reflect.DeepEqual(source, feedingCueSourceBlocks()) {
				t.Fatal("source incomplete")
			}
			after, afterNotes, err := s.ToChildProfile(asOf)
			if err != nil || !reflect.DeepEqual(cp, after) || !reflect.DeepEqual(notes, afterNotes) {
				t.Fatal("binding changed recorded state")
			}
			hash := nativeObjectHash(n.Books)
			n.nativeFeedingCueGuidance(s, set)
			if nativeObjectHash(n.Books) != hash {
				t.Fatal("binding duplicated source")
			}
		})
	}
}

func TestFeedingCueReaderAndSwallowingCoexist(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(map[bool]string{false: "cue off", true: "cue on"}[selected], func(t *testing.T) {
			set := swallowingSet()
			s := profile.Stored{DateOfBirth: set.AsOf.AddDate(-3, 0, 0), LinkedSwallowingConcern: true}
			if selected {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.FeedingCueConcernField, FlagValue: "Present"}}
			}
			set = parentFixtureHeldSet(s, set)
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatalf("invalid held fixture: %v", err)
			}
			n := NativeBindings(s, set)
			pair := n.PairedReferenceExpectation()
			if pair.State != "held" || pair.Reason != set.Book1.RecipeHold.Message || len(pair.References) != 0 {
				t.Fatalf("unexpected held pair: %+v", pair)
			}
			opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
			if err := validatePairedReferences(n.Books[0].RecipeReferences, opts); err != nil {
				t.Fatalf("paired references differ from binding snapshot: %v", err)
			}
			cue, _ := feedingCueParts(n.Books[0].Modules["B1-28"])
			if selected && !reflect.DeepEqual(cue, feedingCueSourceBlocks()) || !selected && len(cue) != 0 {
				t.Fatal("feeding-cue source did not match selection")
			}
			swallowing, _ := swallowingParts(n.Books[0].Modules["B1-08"])
			if !reflect.DeepEqual(swallowing, swallowingSourceBlocks()) {
				t.Fatal("swallowing source changed")
			}
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, opts); err != nil {
				t.Fatal(err)
			}
			for _, p := range feedingCueSource.Blocks[2:] {
				want := 0
				if selected {
					want = 1
				}
				// Parse text independently of markup and escaped apostrophes.
				text := strings.Join(strings.Fields(readerVisibleText(t, out.String())), "")
				if count := strings.Count(text, strings.Join(strings.Fields(p.Text), "")); count != want {
					t.Errorf("D%d printed %d times, want %d", p.D, count, want)
				}
			}
			swallowingSections := compactHTMLNodes(t, out.String(), func(node *html.Node) bool {
				return node.Type == html.ElementNode && compactAttr(node, "class") == "reader-swallowing-source"
			})
			if len(swallowingSections) != 1 {
				t.Fatalf("swallowing source sections = %d, want 1", len(swallowingSections))
			}
			for _, p := range swallowingSource.Blocks[2:] {
				if count := strings.Count(compactNodeText(swallowingSections[0]), p.Text); count != 1 {
					t.Errorf("swallowing D%d printed %d times, want 1", p.D, count)
				}
			}
			for _, control := range []struct {
				name, module, prefix, message string
				validate                      func(bookdocx.ReaderDocument) error
			}{
				{"swallowing", "B1-08", swallowingWordSHA + "/", "swallowing guidance text or provenance differs from supplied source", validateSwallowingSource},
				{"feeding cue", "B1-28", feedingCueSourcePrefix, "feeding-cue guidance differs from its exact English Book 1 source binding", validateFeedingCueSource},
			} {
				if control.name == "feeding cue" && !selected {
					continue
				}
				t.Run(control.name+" source drift", func(t *testing.T) {
					changed, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					mutated := false
					for _, node := range changed.Nodes {
						if node.Module == nil || node.Module.Code != control.module {
							continue
						}
						for _, block := range node.Module.Content.Blocks {
							if strings.HasPrefix(block.Source, control.prefix) && block.Paragraph != nil && len(block.Paragraph.Runs) > 0 {
								block.Paragraph.Runs[0].Text += " altered"
								mutated = true
								break
							}
						}
					}
					if !mutated {
						t.Fatal("source block missing from drift control")
					}
					if err := control.validate(changed); err == nil || err.Error() != control.message {
						t.Fatalf("source guard error = %v, want %q", err, control.message)
					}
					var rejected bytes.Buffer
					if err := RenderReaderHTML(&rejected, changed, opts); err == nil || err.Error() != control.message || rejected.Len() != 0 {
						t.Fatalf("public guard error = %v, bytes = %d", err, rejected.Len())
					}
				})
			}
		})
	}
}

func TestFeedingCueSourceRejectsTampering(t *testing.T) {
	for _, change := range []string{"text", "source", "module", "language", "missing paragraph"} {
		t.Run(change, func(t *testing.T) {
			set := swallowingSet()
			s := profile.Stored{DateOfBirth: set.AsOf.AddDate(-3, 0, 0), Conditions: []profile.ClinicalCondition{{TriggerField: models.FeedingCueConcernField, FlagValue: "Present"}}}
			n := NativeBindings(s, set)
			d, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range d.Nodes {
				if node.Module == nil || node.Module.Code != "B1-28" {
					continue
				}
				m := node.Module
				last := len(m.Content.Blocks) - 1
				switch change {
				case "text":
					m.Content.Blocks[last].Paragraph.Runs[0].Text += " altered"
				case "source":
					m.Content.Blocks[last].Source = "unknown"
				case "module":
					m.Code = "B1-31"
				case "language":
					d.Language = "bn"
				case "missing paragraph":
					m.Content.Blocks = m.Content.Blocks[:last]
				}
			}
			if err := validateFeedingCueSource(d); err == nil {
				t.Fatal("source drift accepted")
			}
		})
	}
}

func TestFeedingCueLocaleGap(t *testing.T) {
	set := swallowingSet()
	set.Book1.Metadata.Language = "bn"
	s := profile.Stored{DateOfBirth: set.AsOf.AddDate(-3, 0, 0), Conditions: []profile.ClinicalCondition{{TriggerField: models.FeedingCueConcernField, FlagValue: "Present"}}}
	n := NativeBindings(s, set)
	if source, _ := feedingCueParts(n.Books[0].Modules["B1-28"]); len(source) != 0 {
		t.Fatal("English source presented as translated")
	}
	if !strings.Contains(strings.Join(n.Omissions[0], "\n"), "MC-014") {
		t.Fatal("missing locale not reported")
	}
}

func TestFeedingCuePreservesResponsiveSource(t *testing.T) {
	set := swallowingSet()
	set.Book1.Child.AgeMonths = 24
	s := profile.Stored{DateOfBirth: set.AsOf.AddDate(-2, 0, 0)}
	off := NativeBindings(s, set)
	s.Conditions = []profile.ClinicalCondition{{TriggerField: models.FeedingCueConcernField, FlagValue: "Present"}}
	on := NativeBindings(s, set)
	_, remaining := feedingCueParts(on.Books[0].Modules["B1-28"])
	if !reflect.DeepEqual(remaining, off.Books[0].Modules["B1-28"].Blocks) {
		t.Fatal("selected addendum changed general responsive-feeding text or pictures")
	}
	for _, code := range []string{"B1-29", "B1-30"} {
		if !reflect.DeepEqual(on.Books[0].Modules[code], off.Books[0].Modules[code]) {
			t.Fatalf("guidance duplicated into %s", code)
		}
	}
	if !reflect.DeepEqual(on.Books[1], off.Books[1]) {
		t.Fatal("invented a Book 2 counterpart")
	}
}
