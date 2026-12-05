package book

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func feedingBindingOptions(t *testing.T, n NativeSet, s profile.Stored, view Set) ReaderOptions {
	t.Helper()
	if err := validateHeldAssembly(s, view.Book1, view.Book2); err != nil {
		t.Fatalf("fixture held or ordinary telemetry: %v", err)
	}
	pair := n.PairedReferenceExpectation()
	options := ReaderOptions{Book1: &view.Book1, Book2: &view.Book2, ExpectedBook: 1, ExpectedLanguage: view.Book1.Metadata.Language, PairedReferences: &pair}
	if pair.State == "unavailable" {
		t.Fatalf("fixture lacks a completed paired outcome: %+v", pair)
	}
	if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("fixture paired outcome differs from binding: %v", err)
	}
	return options
}

func feedingTestSet() Set {
	set := swallowingSet()
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_zero_candidates", Result: models.EngineResult{Steps: []models.StepResult{{Step: 13, Name: "Recipe count target", Kind: "target", CandidatesIn: 0, CandidatesOut: 0}}}}}
	return set
}

func feedingTestHold(s profile.Stored, set *Set) {
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	set.Book1.RecipeHold = hold
	*set = heldSet(s, *set)
	set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{
		RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.",
		Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}},
	}}}
}

func feedingTestView(t *testing.T, s profile.Stored, set Set) Set {
	t.Helper()
	view := heldSet(s, set)
	if view.Book1.RecipeHold != nil {
		feedingTestHold(s, &view)
	}
	if err := validateHeldAssembly(s, view.Book1, view.Book2); err != nil {
		t.Fatalf("fixture held or ordinary telemetry: %v", err)
	}
	return view
}

func feedingLegacyRequest(req bookdocx.Request) bookdocx.Request {
	modules := make(map[string]bookdocx.Module, len(req.Modules))
	for code, module := range req.Modules {
		if code == "B1-49" {
			module = bookdocx.Module{Suppressed: true, Gap: "Absent from this older source-free document."}
		} else if code != "B1-15" && code != "B1-29" && code != "B1-30" {
			module = bookdocx.Module{Gap: "Source unavailable."}
		}
		modules[code] = module
	}
	req.Modules = modules
	req.RecipeReferences = nil
	return req
}

func feedingValidReader(t *testing.T, n NativeSet, options ReaderOptions) {
	t.Helper()
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, options); err != nil || output.Len() == 0 {
		t.Fatalf("valid feeding fixture did not render: %v", err)
	}
}

func feedingReaderRejected(t *testing.T, result ReaderResult, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) || !reflect.DeepEqual(result, ReaderResult{}) {
		t.Fatalf("reader did not reject at %q with an empty result: %+v, %v", want, result, err)
	}
}

func TestFeedingFormsRoutesAndSelection(t *testing.T) {
	for _, cause := range []string{"general", "recorded", "expired", "linked"} {
		for _, selected := range []bool{false, true} {
			for _, cuesSelected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/food-%t/cues-%t", cause, selected, cuesSelected), func(t *testing.T) {
					s, set := heldContextFixture(t)
					set.Book1.FoodRefusalSelected = selected
					if cuesSelected {
						s.Conditions = append(s.Conditions, profile.ClinicalCondition{TriggerField: models.FeedingCueConcernField, FlagValue: "Present"})
					}
					switch cause {
					case "recorded", "expired":
						c := profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}
						if cause == "expired" {
							onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
							c.Class, c.OnsetDate, c.ExpiresAfterDays = "acute", &onset, &expiry
						}
						s.Conditions = append(s.Conditions, c)
					case "linked":
						s.LinkedSwallowingConcern = true
					}
					before := nativeObjectHash([]any{s, set, fixedMealtimeSource})
					held := cause != "general"
					view := feedingTestView(t, s, set)
					viewBefore := nativeObjectHash(view)
					n := NativeBindings(s, view)
					omissions := strings.Join(n.Omissions[0], "\n")
					if held && (!strings.Contains(omissions, "D491-D492/T25") || !strings.Contains(omissions, "structured prescribed-plan input is unavailable") || strings.Contains(omissions, "no specialist plan is recorded")) {
						t.Fatal("held omission lacks the supported plan-input gap")
					}
					if held && (strings.Contains(omissions, "D444-D445/T23") != selected) {
						t.Fatal("held exposure omission did not follow selection")
					}
					for _, code := range []string{"B1-29", "B1-30"} {
						module := n.Books[0].Modules[code]
						if code == "B1-29" && !selected {
							if !module.Suppressed {
								t.Fatal("unselected B1-29 was not suppressed")
							}
							continue
						}
						source, provider := fixedMealtimeParts(module)
						if !reflect.DeepEqual(source, fixedMealtimeBlocks(code, held)) || len(provider) == 0 {
							t.Fatalf("%s lost fixed source or provider context", code)
						}
					}
					cues, _ := feedingCueParts(n.Books[0].Modules["B1-28"])
					if (len(cues) > 0) != cuesSelected {
						t.Fatal("general forms changed the separate concern selector")
					}
					if held && (!n.Books[0].Modules["B1-17"].Suppressed || len(n.Books[0].RecipeReferences) != 0 || len(n.Books[1].RecipeReferences) != 0) {
						t.Fatal("forms released held recipe output")
					}
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					options := feedingBindingOptions(t, n, s, view)
					prepared, err := PrepareParentReader(doc, options)
					if err != nil {
						t.Fatal(err)
					}
					audit, err := PreparedFoodRefusalSelection(prepared, options)
					if err != nil || audit.Requested != selected || audit.Effective != selected || (len(audit.PrintedModules) > 0) != selected {
						t.Fatalf("selection audit mismatch: %+v, %v", audit, err)
					}
					formsAudit, err := PreparedFeedingFormsSource(prepared, options)
					if err != nil || len(formsAudit.PrintedModules) != len(formsAudit.ExpectedModules) || (len(formsAudit.Gaps) > 0) != held {
						t.Fatalf("forms source audit mismatch: %+v, %v", formsAudit, err)
					}
					docBefore := nativeObjectHash(doc)
					var native, legacy bytes.Buffer
					if err := RenderReaderHTML(&native, doc, options); err != nil {
						t.Fatal(err)
					}
					if err := RenderHTML(&legacy, Kind1, view.Book1.Metadata, &view.Book1); err != nil {
						t.Fatal(err)
					}
					for route, body := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
						t.Run(route, func(t *testing.T) { checkFeedingFormsHTML(t, body, held, selected) })
					}
					if docBefore != nativeObjectHash(doc) || viewBefore != nativeObjectHash(view) || before != nativeObjectHash([]any{s, set, fixedMealtimeSource}) {
						t.Fatal("rendering changed raw source, profile, selection or assembled records")
					}
					bindingHash := func() string {
						occurrences := make(map[string]RecipeCard, len(n.fallback.Occurrences))
						for occurrence, card := range n.fallback.Occurrences {
							occurrences[nativeObjectHash(occurrence)] = card
						}
						return nativeObjectHash([]any{n.Books, n.Omissions, n.fallback.Bindings, n.fallback.Cards, occurrences})
					}
					bindingsBefore := bindingHash()
					n.nativeFixedMealtimeSource(selected)
					if bindingsBefore != bindingHash() {
						t.Fatal("source binding is not idempotent")
					}
				})
			}
		}
	}
}

func checkFeedingFormsHTML(t *testing.T, body string, held, selected bool) {
	t.Helper()
	text := readerVisibleText(t, body)
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, item := range fixedMealtimeSource.Blocks {
		omitted := (!selected && fixedMealtimeModule(item.D) == "B1-29") || (held && (item.D == 444 || item.D == 445 || item.D == 491 || item.D == 492))
		if item.Kind == "p" && item.Text != "" && item.D != 421 && item.D != 471 {
			locator := fixedMealtimePrefix + fmt.Sprintf("D%d", item.D)
			nodes := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Type == html.ElementNode && compactAttr(n, "data-source") == locator })
			if omitted {
				if len(nodes) != 0 {
					t.Errorf("D%d omitted source was rendered", item.D)
				}
			} else if len(nodes) != 1 || compact(compactNodeText(nodes[0])) != compact(item.Text) {
				t.Errorf("D%d source paragraph differs", item.D)
			}
		}
		if item.Kind != "tbl" {
			continue
		}
		locator := fixedMealtimePrefix + fmt.Sprintf("D%d", item.D)
		nodes := compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Type == html.ElementNode && compactAttr(n, "data-source") == locator })
		if omitted {
			if len(nodes) != 0 {
				t.Errorf("held prospective T%d restored", item.T)
			}
			continue
		}
		if len(nodes) != 1 {
			t.Fatalf("T%d occurrences=%d", item.T, len(nodes))
		}
		var rows [][]string
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "tr" {
				var row []string
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && (c.Data == "th" || c.Data == "td") {
						row = append(row, compactNodeText(c))
					}
				}
				rows = append(rows, row)
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(nodes[0])
		if !reflect.DeepEqual(rows, item.Rows) {
			t.Errorf("T%d rendered cells differ, including blank rows: %v", item.T, rows)
		}
	}
	if held && (!strings.Contains(text, models.SwallowingReviewMessage) || !strings.Contains(text, heldStageReferenceScope)) {
		t.Fatal("held source lost review or non-clearance scope")
	}
	if held {
		for _, forbidden := range []string{"Food to introduce", "Familiar food pairing", "Planned time", "Personalised Food Exposure Plan", "Daily Mealtime Tracker", "Dish (from Book 2)"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("held output retains prospective plan: %s", forbidden)
			}
		}
	}
}

func TestFeedingFormsRejectSourceDrift(t *testing.T) {
	for _, change := range []string{"text", "blank", "row removed", "source", "duplicate", "missing block", "destination", "language", "held plan", "selection"} {
		t.Run(change, func(t *testing.T) {
			s := profile.Stored{}
			set := feedingTestSet()
			set.Book1.FoodRefusalSelected = true
			if change == "held plan" {
				s.LinkedSwallowingConcern = true
				feedingTestHold(s, &set)
			}
			n := NativeBindings(s, set)
			feedingValidReader(t, n, feedingBindingOptions(t, n, s, set))
			req := n.Books[0]
			m := req.Modules["B1-29"]
			for i := range m.Blocks {
				b := &m.Blocks[i]
				if change == "text" && b.Source == fixedMealtimePrefix+"D431" {
					b.Paragraph.Runs[0].Text = "Changed source warning."
				}
				if b.Source == fixedMealtimePrefix+"D443" {
					switch change {
					case "blank":
						b.Table.Rows[1][1] = "Unsupported recorded preference"
					case "row removed":
						b.Table.Rows = b.Table.Rows[:len(b.Table.Rows)-1]
					case "source":
						b.Source = "unknown"
					}
				}
			}
			switch change {
			case "duplicate":
				m.Blocks = append(m.Blocks, fixedMealtimeBlocks("B1-29", false)...)
			case "missing block":
				m.Blocks = m.Blocks[:len(m.Blocks)-1]
			case "held plan":
				m.Blocks = fixedMealtimeBlocks("B1-29", false)
			case "language":
				req.Language = "bn"
				req.Modules["B1-28"] = bookdocx.Module{Gap: "Source unavailable."}
				req.Modules["B1-13"] = bookdocx.Module{Gap: "Source unavailable."}
			}
			req.Modules["B1-29"] = m
			if change == "destination" {
				source, provider := fixedMealtimeParts(m)
				destination := req.Modules["B1-31"]
				destination.Blocks = append(destination.Blocks, source...)
				req.Modules["B1-31"] = destination
				m.Blocks = provider
				req.Modules["B1-29"] = m
			}
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if change == "selection" {
				set.Book1.FoodRefusalSelected = false
			}
			options := feedingBindingOptions(t, n, s, set)
			want := "fixed mealtime"
			if change == "language" {
				want = "reader output does not match its expected book and language"
			}
			if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("HTML accepted source drift: %v", err)
			}
			result, err := RenderReader(context.Background(), req, options)
			feedingReaderRejected(t, result, err, want)
		})
	}
}

func TestFeedingFormsSourceCopiesAndOwnership(t *testing.T) {
	before := nativeObjectHash(fixedMealtimeSource)
	blocks := fixedMealtimeBlocks("B1-29", false)
	blocks[0].Paragraph.Runs[0].Text = "Changed heading"
	for _, block := range blocks {
		if block.Table != nil {
			block.Table.Rows[0][0] = "Changed field"
		}
	}
	if before != nativeObjectHash(fixedMealtimeSource) {
		t.Fatal("projection shares mutable source data")
	}
	s := profile.Stored{}
	set := feedingTestSet()
	set.Book1.FoodRefusalSelected = true
	n := NativeBindings(s, set)
	for _, code := range []string{"B1-29", "B1-30"} {
		for i, b := range n.Books[0].Modules[code].Blocks {
			if !strings.HasPrefix(b.Source, fixedMealtimePrefix) {
				continue
			}
			path := fmt.Sprintf("/Books/0/Modules/%s/Blocks/%d", code, i)
			if b.Table != nil {
				path += "/Table/Rows/0/0"
			} else {
				path += "/Paragraph/Runs/0/Text"
			}
			owner := n.fallback.Bindings[path].Owner
			if owner.MemberSHA256 != fixedMealtimeWordSHA || owner.ArchiveSHA256 != fixedMealtimeArchiveSHA || !strings.Contains(owner.Field, b.Source) {
				t.Fatalf("missing exact source provenance at %s: %+v", path, owner)
			}
		}
	}
}

func TestFeedingFormsLocalesAndLegacyAnchors(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		for _, selected := range []bool{false, true} {
			for _, held := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/selected-%t/held-%t", language, selected, held), func(t *testing.T) {
					s := profile.Stored{}
					set := feedingTestSet()
					set.Book1.Metadata.Language = language
					set.Book2.Metadata.Language = language
					set.Book1.FoodRefusalSelected = selected
					if held {
						s.LinkedSwallowingConcern = true
						feedingTestHold(s, &set)
					}
					n := NativeBindings(s, set)
					for _, code := range []string{"B1-29", "B1-30"} {
						if source, _ := fixedMealtimeParts(n.Books[0].Modules[code]); len(source) != 0 {
							t.Fatal("English source used as a translation")
						}
					}
					if !strings.Contains(strings.Join(n.Omissions[0], "\n"), "no translated source") {
						t.Fatal("missing translated source not reported")
					}
					var native, legacy bytes.Buffer
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					options := feedingBindingOptions(t, n, s, set)
					if err := validateFixedMealtimeSource(doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime source unavailable") {
						t.Fatalf("feeding source language guard did not reject: %v", err)
					}
					if err := RenderReaderHTML(&native, doc, options); err == nil || native.Len() != 0 || !strings.Contains(err.Error(), "oral care forms source is unavailable") {
						t.Fatalf("unsupported native locale accepted: %v", err)
					}
					result, err := RenderReader(context.Background(), n.Books[0], options)
					feedingReaderRejected(t, result, err, "oral care forms source is unavailable")
					if projected, err := parentLegacyFixedMealtime(set.Book1, set.Book1.Metadata, true); err == nil || projected != nil || err.Error() != fmt.Sprintf("fixed mealtime source unavailable: supplied English source has no translation for %s", language) {
						t.Fatalf("direct legacy feeding language guard did not reject: %v", err)
					}
					if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || legacy.Len() != 0 || err.Error() != fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language) {
						t.Fatalf("public legacy locale guard did not reject: %v", err)
					}
					projected, err := parentLegacyFixedMealtime(set.Book1, set.Book1.Metadata, false)
					if err != nil || !reflect.DeepEqual(projected, set.Book1) {
						t.Fatal("older locale acquired English forms")
					}
				})
			}
		}
	}
	for _, anchor := range []bool{false, true} {
		b := feedingTestSet().Book1
		b.FoodRefusalSelected = true
		b.Sections = []Section{{BlockID: "B1-005", BookOrder: 5}, {BlockID: "B1-008", BookOrder: 8}}
		if anchor {
			b.Sections = append(b.Sections[:1], Section{BlockID: "B1-007", BookOrder: 7}, b.Sections[1])
		}
		before := nativeObjectHash(b)
		projected, err := parentLegacyFixedMealtime(&b, b.Metadata, true)
		if err != nil {
			t.Fatal(err)
		}
		sections := projected.(Book1).Sections
		position := 1
		if anchor {
			position++
		}
		if sections[position].BlockID != "B1-29" || sections[position+1].BlockID != "B1-30" || sections[position+2].BlockID != "B1-008" || before != nativeObjectHash(b) {
			t.Fatal("legacy source order, anchor or raw sections changed")
		}
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, b.Metadata, projected); err == nil || out.Len() != 0 {
			t.Fatal("legacy accepted an externally supplied source section")
		}
	}
}

func TestFeedingFormsUnavailableSelectionAudit(t *testing.T) {
	b := feedingTestSet().Book1
	b.FoodRefusalSelected = true
	b.Metadata.Language = "bn"
	b2 := Book2{Metadata: Metadata{Language: "bn"}}
	d := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "bn"}}
	options := ReaderOptions{Book1: &b, Book2: &b2, ExpectedBook: 1, ExpectedLanguage: "bn"}
	a, err := PreparedFoodRefusalSelection(d, options)
	formsAudit, formsErr := PreparedFeedingFormsSource(d, options)
	if formsErr == nil || len(formsAudit.Gaps) != 2 || len(formsAudit.PrintedModules) != 0 {
		t.Fatalf("unavailable forms source audit: %+v, %v", formsAudit, formsErr)
	}
	if err == nil || !a.Requested || a.Effective || len(a.Gaps) != 1 || len(a.PrintedModules) != 0 {
		t.Fatalf("unavailable selection audit: %+v, %v", a, err)
	}
}

func TestFeedingFormsLegacyLanguageMismatch(t *testing.T) {
	b := feedingTestSet().Book1
	meta := b.Metadata
	meta.Language = "bn"
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, meta, b); err == nil || out.Len() != 0 {
		t.Fatal("legacy rendered a mismatched source language")
	}
}

func TestFeedingFormsProviderTrackerSelection(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("selected-%t/held-%t", selected, held), func(t *testing.T) {
				s, set := heldContextFixture(t)
				set.Book1.FoodRefusalSelected = selected
				set.Book1.Sections = append(set.Book1.Sections,
					Section{BlockID: "B1-019", TemplateID: "B1-TRACKER-01", Title: "Food Acceptance Tracker", Subtitle: "Likes/dislikes/exposure", Purpose: "Track diversity and picky-eating progress"},
					Section{BlockID: "B1-020", TemplateID: "B1-TRACKER-01", Title: "Independent monitoring record", Purpose: "Synthetic monitoring reference for a test only."},
				)
				if held {
					s.LinkedSwallowingConcern = true
				}
				before := nativeObjectHash([]any{s, set})
				view := feedingTestView(t, s, set)
				n := NativeBindings(s, view)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, feedingBindingOptions(t, n, s, view)); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, view.Book1.Metadata, view.Book1); err != nil {
					t.Fatal(err)
				}
				for route, body := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
					text := readerVisibleText(t, body)
					if strings.Contains(text, "Food Acceptance Tracker") != selected || strings.Contains(text, "Track diversity and picky-eating progress") != selected {
						t.Errorf("%s tracker selection mismatch", route)
					}
					if !strings.Contains(text, "Independent monitoring record") || !strings.Contains(text, "Source stage reference") {
						t.Errorf("%s lost independent provider context", route)
					}
				}
				if nativeObjectHash([]any{s, set}) != before {
					t.Fatal("selection changed assembled provider records")
				}
			})
		}
	}
}

func TestFeedingFormsWholeSourceAbsence(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, held := range []bool{false, true} {
			for _, removed := range []string{"B1-30", "B1-29", "both"} {
				if !selected && removed != "B1-30" {
					continue
				}
				t.Run(fmt.Sprintf("selected-%t/held-%t/%s", selected, held, removed), func(t *testing.T) {
					s := profile.Stored{}
					set := feedingTestSet()
					set.Book1.FoodRefusalSelected = selected
					if held {
						s.LinkedSwallowingConcern = true
						feedingTestHold(s, &set)
					}
					n := NativeBindings(s, set)
					feedingValidReader(t, n, feedingBindingOptions(t, n, s, set))
					req := n.Books[0]
					for _, code := range []string{"B1-29", "B1-30"} {
						if code != removed && removed != "both" {
							continue
						}
						m := req.Modules[code]
						_, provider := fixedMealtimeParts(m)
						m.Blocks = provider
						if len(m.Blocks) == 0 {
							m.Gap = "Source unavailable."
						}
						req.Modules[code] = m
					}
					doc, err := bookdocx.ReadContent(context.Background(), req)
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					options := feedingBindingOptions(t, n, s, set)
					if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime source missing from") || out.Len() != 0 {
						t.Fatalf("HTML accepted absent source: %v", err)
					}
					result, err := RenderReader(context.Background(), req, options)
					feedingReaderRejected(t, result, err, "fixed mealtime source missing from")
					if removed == "both" {
						options.Book1SourceContract = Book1SourceLegacyUnbound
						old, err := bookdocx.ReadContent(context.Background(), feedingLegacyRequest(req))
						if err != nil {
							t.Fatal(err)
						}
						for _, node := range old.Nodes {
							if node.Module != nil && node.Module.Code == "B1-49" {
								t.Fatal("source-free older fixture includes the unrelated planner")
							}
						}
						if err := RenderReaderHTML(&out, old, options); err != nil {
							t.Fatalf("explicit older document rejected: %v", err)
						}
					}
				})
			}
		}
	}
}

func TestFeedingFormsMissingModuleAndUnknownContract(t *testing.T) {
	s := profile.Stored{}
	set := feedingTestSet()
	set.Book1.FoodRefusalSelected = true
	n := NativeBindings(s, set)
	req := n.Books[0]
	req.Modules["B1-30"] = bookdocx.Module{Suppressed: true, Gap: "Source unavailable."}
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	options := feedingBindingOptions(t, n, s, set)
	if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime source missing from B1-30") || out.Len() != 0 {
		t.Fatalf("HTML accepted missing module: %v", err)
	}
	result, err := RenderReader(context.Background(), req, options)
	feedingReaderRejected(t, result, err, "fixed mealtime source missing from B1-30")
	options.Book1SourceContract = Book1SourceContract(255)
	if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
		t.Fatal("unknown source contract accepted")
	}
}

func TestFeedingFormsRejectSpoofedDocumentIdentity(t *testing.T) {
	s := profile.Stored{}
	set := feedingTestSet()
	n := NativeBindings(s, set)
	original := n.Books[0]
	for _, part := range []string{"book", "language"} {
		t.Run(part, func(t *testing.T) {
			req := original
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			kept := doc.Nodes[:0:0]
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-30" {
					kept = append(kept, node)
				}
			}
			doc.Nodes = kept
			if part == "book" {
				doc.Book = 2
				req.Book = 2
			} else {
				doc.Language = "bn"
				req.Language = "bn"
			}
			options := feedingBindingOptions(t, n, s, set)
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "reader output does not match its expected book and language") || out.Len() != 0 {
				t.Fatal("spoofed identity accepted")
			}
			result, err := RenderReader(context.Background(), req, options)
			feedingReaderRejected(t, result, err, "reader output does not match its expected book and language")
		})
	}
}

func TestFeedingFormsLegacyUnboundProjection(t *testing.T) {
	b := feedingTestSet().Book1
	b.Sections = []Section{{BlockID: "B1-019", Title: "Food Acceptance Tracker"}}
	before := nativeObjectHash(b)
	projected, err := parentLegacyFixedMealtime(b, b.Metadata, false)
	if err != nil || !reflect.DeepEqual(projected, b) || nativeObjectHash(b) != before {
		t.Fatal("older unbound source changed")
	}
	b.Sections = append(b.Sections, Section{BlockID: "B1-30", TemplateID: fixedMealtimeTemplate})
	if _, err := parentLegacyFixedMealtime(b, b.Metadata, false); err == nil {
		t.Fatal("older mode accepted a claimed source section")
	}
}

func TestFeedingFormsLegacyClaimRequiresContext(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, forged := range []bool{false, true} {
			t.Run(fmt.Sprintf("held-%t/forged-%t", held, forged), func(t *testing.T) {
				s, set := heldContextFixture(t)
				if held {
					s.LinkedSwallowingConcern = true
				}
				view := feedingTestView(t, s, set)
				req := feedingLegacyRequest(NativeBindings(s, view).Books[0])
				if forged {
					m := req.Modules["B1-30"]
					m.Blocks = append(m.Blocks, nativeText("Unexpected provider content"))
					req.Modules["B1-30"] = m
				}
				doc, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				options := ReaderOptions{Book1: &view.Book1, Book2: &view.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				withoutContext := options
				withoutContext.Book1 = nil
				for _, projection := range []struct {
					doc      bookdocx.ReaderDocument
					prepared bool
				}{{doc, false}, {prepared, true}} {
					if err := validateFixedMealtimeProjection(projection.doc, withoutContext, projection.prepared); err == nil {
						t.Fatal("claimed source accepted without Book 1 context")
					}
					if err := validateFixedMealtimeProjection(projection.doc, options, projection.prepared); (err == nil) == forged {
						t.Fatalf("provider context validation mismatch: %v", err)
					}
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, withoutContext); err == nil || !strings.Contains(err.Error(), "fixed mealtime claimed source requires matching Book 1 generation context") || out.Len() != 0 {
					t.Fatalf("HTML accepted claimed source without context: %v", err)
				}
				result, err := RenderReader(context.Background(), req, withoutContext)
				feedingReaderRejected(t, result, err, "fixed mealtime claimed source requires matching Book 1 generation context")
				if forged {
					out.Reset()
					if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime provider context differs") || out.Len() != 0 {
						t.Fatalf("HTML accepted forged provider: %v", err)
					}
					result, err := RenderReader(context.Background(), req, options)
					feedingReaderRejected(t, result, err, "fixed mealtime provider context differs")
				}
				m := req.Modules["B1-30"]
				_, m.Blocks = fixedMealtimeParts(m)
				req.Modules["B1-30"] = m
				old, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateFixedMealtimeProjection(old, withoutContext, false); err != nil {
					t.Fatalf("source-free older document rejected: %v", err)
				}
				oldPrepared, err := PrepareParentReader(old, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateFixedMealtimeProjection(oldPrepared, withoutContext, true); err != nil {
					t.Fatalf("prepared source-free older document rejected: %v", err)
				}
			})
		}
	}
}

func TestFeedingFormsLegacyMisplacedAndRemovedClaims(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			s, set := heldContextFixture(t)
			if held {
				s.LinkedSwallowingConcern = true
			}
			view := feedingTestView(t, s, set)
			req := feedingLegacyRequest(NativeBindings(s, view).Books[0])
			options := ReaderOptions{Book1: &view.Book1, Book2: &view.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
			for _, code := range []string{"B1-30", "B1-15"} {
				for _, claim := range []bookdocx.Block{{Source: fixedMealtimePrefix + "D475", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "unexpected"}}}}, {Role: "fixed-mealtime", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "unexpected"}}}}, {Source: "supplied-word/fixed-mealtime/wrong", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "unexpected"}}}}} {
					altered := req
					altered.Modules = make(map[string]bookdocx.Module, len(req.Modules))
					for key, module := range req.Modules {
						altered.Modules[key] = module
					}
					module := altered.Modules[code]
					module.Gap = ""
					module.Entries = append(append([]bookdocx.Entry(nil), module.Entries...), bookdocx.Entry{ID: "unexpected", Blocks: []bookdocx.Block{claim}})
					altered.Modules[code] = module
					doc, err := bookdocx.ReadContent(context.Background(), req)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == code {
							node.Module.Content.Entries = append(node.Module.Content.Entries, bookdocx.Entry{ID: "unexpected", Blocks: []bookdocx.Block{claim}})
							found = true
						}
					}
					if !found {
						t.Fatalf("module %s missing from fixture", code)
					}
					if err := validateFixedMealtimeSource(doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime source claim is misplaced in an entry") {
						t.Fatalf("entry source claim did not reach the intended guard: %v", err)
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime source claim is misplaced in an entry") || out.Len() != 0 {
						t.Fatalf("HTML did not reject the entry at the intended guard: %v", err)
					}
					result, err := RenderReader(context.Background(), altered, options)
					want := "fixed mealtime source claim is misplaced in an entry"
					if claim.Role != "" {
						want = "unknown block presentation role"
					}
					feedingReaderRejected(t, result, err, want)
				}
			}
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			claims := fixedMealtimeClaims(doc)
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateFixedMealtimePrepared(prepared, options, claims); err != nil {
				t.Fatalf("valid prepared source rejected: %v", err)
			}
			for _, node := range prepared.Nodes {
				if node.Module != nil && node.Module.Code == "B1-30" {
					_, node.Module.Content.Blocks = fixedMealtimeParts(node.Module.Content)
				}
			}
			if err := validateFixedMealtimePrepared(prepared, options, claims); err == nil {
				t.Fatal("removed prepared source claim accepted")
			}
			if err := validateFixedMealtimePrepared(prepared, options, fixedMealtimeClaims(prepared)); err != nil {
				t.Fatalf("source-free old projection rejected: %v", err)
			}
		})
	}
}

func TestFeedingFormsRejectForgedHoldNotice(t *testing.T) {
	s := profile.Stored{}
	set := feedingTestSet()
	set.Book1.FoodRefusalSelected = true
	n := NativeBindings(s, set)
	req := n.Books[0]
	req.Modules["B1-03"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}}
	for _, code := range []string{"B1-29", "B1-30"} {
		m := req.Modules[code]
		_, provider := fixedMealtimeParts(m)
		m.Blocks = append(provider, fixedMealtimeBlocks(code, true)...)
		req.Modules[code] = m
	}
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	options := feedingBindingOptions(t, n, s, set)
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime hold notice differs from generation context") || out.Len() != 0 {
		t.Fatalf("forged hold notice accepted: %v", err)
	}
	result, err := RenderReader(context.Background(), req, options)
	feedingReaderRejected(t, result, err, "fixed mealtime hold notice differs from generation context")
}

func TestFeedingFormsRejectProviderDrift(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, change := range []string{"altered", "extra", "duplicate", "unselected module"} {
			for _, code := range []string{"B1-29", "B1-30"} {
				if change == "unselected module" && code != "B1-29" {
					continue
				}
				t.Run(fmt.Sprintf("held-%t/%s/%s", held, code, change), func(t *testing.T) {
					s, set := heldContextFixture(t)
					set.Book1.FoodRefusalSelected = change != "unselected module"
					if held {
						s.LinkedSwallowingConcern = true
					}
					view := feedingTestView(t, s, set)
					n := NativeBindings(s, view)
					feedingValidReader(t, n, feedingBindingOptions(t, n, s, view))
					req := n.Books[0]
					if change == "unselected module" {
						req.Modules["B1-29"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Unexpected provider content")}}
					} else {
						m := req.Modules[code]
						source, provider := fixedMealtimeParts(m)
						switch change {
						case "altered":
							provider[0].Paragraph.Runs[0].Text = "Changed provider context"
						case "extra":
							provider = append(provider, nativeText("Unsupported feeding instruction"))
						case "duplicate":
							if len(provider) < 2 || provider[0].Role != "intro-heading" || provider[1].Role != "intro-body" {
								t.Fatal("provider fixture lacks its complete introductory pair")
							}
							provider = append(provider, provider[:2]...)
						}
						m.Blocks = append(provider, source...)
						req.Modules[code] = m
					}
					doc, err := bookdocx.ReadContent(context.Background(), req)
					if err != nil {
						t.Fatal(err)
					}
					options := feedingBindingOptions(t, n, s, view)
					var out bytes.Buffer
					want := "fixed mealtime provider context differs from Book 1"
					if change == "unselected module" {
						want = "fixed mealtime unselected B1-29 was present"
					}
					if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
						t.Fatalf("provider drift accepted: %v", err)
					}
					result, err := RenderReader(context.Background(), req, options)
					feedingReaderRejected(t, result, err, want)
				})
			}
		}
	}
}

func TestFeedingFormsPreparedProviderAudit(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			s, set := heldContextFixture(t)
			set.Book1.FoodRefusalSelected = true
			for i := range set.Book1.Sections {
				if set.Book1.Sections[i].BlockID == "B1-007" {
					set.Book1.Sections[i].Prose = append(set.Book1.Sections[i].Prose, "B1-15")
					if !held {
						set.Book1.Sections[i].Prose = append(set.Book1.Sections[i].Prose, "MC-FEEDTEST")
					}
				}
			}
			if !held {
				set.Book2.MealSections = append(set.Book2.MealSections, MealSection{MealCategoryID: "MC-FEEDTEST", Title: "Recorded category"})
			}
			if held {
				s.LinkedSwallowingConcern = true
			}
			view := feedingTestView(t, s, set)
			n := NativeBindings(s, view)
			raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := feedingBindingOptions(t, n, s, view)
			prepared, err := PrepareParentReader(raw, options)
			if err != nil {
				t.Fatal(err)
			}
			var rawProvider, preparedProvider []bookdocx.Block
			for _, node := range raw.Nodes {
				if node.Module != nil && node.Module.Code == "B1-30" {
					_, rawProvider = fixedMealtimeParts(node.Module.Content)
				}
			}
			for _, node := range prepared.Nodes {
				if node.Module != nil && node.Module.Code == "B1-30" {
					_, preparedProvider = fixedMealtimeParts(node.Module.Content)
				}
			}
			if len(rawProvider) == 0 || reflect.DeepEqual(rawProvider, preparedProvider) {
				t.Fatal("fixture did not change provider labels during preparation")
			}
			if a, err := PreparedFoodRefusalSelection(prepared, options); err != nil || !a.Effective {
				t.Fatalf("prepared food audit: %+v %v", a, err)
			}
			if a, err := PreparedFeedingFormsSource(prepared, options); err != nil || len(a.PrintedModules) != 2 {
				t.Fatalf("prepared forms audit: %+v %v", a, err)
			}
			if _, err := PreparedFoodRefusalSelection(raw, options); err == nil {
				t.Fatal("food audit accepted raw provider labels")
			}
			if _, err := PreparedFeedingFormsSource(raw, options); err == nil {
				t.Fatal("forms audit accepted raw provider labels")
			}
			if !held {
				unpaired := options
				unpaired.Book2 = nil
				if _, err := PreparedFoodRefusalSelection(prepared, unpaired); err == nil {
					t.Fatal("food audit accepted missing paired label context")
				}
				if _, err := PreparedFeedingFormsSource(prepared, unpaired); err == nil {
					t.Fatal("forms audit accepted missing paired label context")
				}
			}
			for name, invalid := range map[string]ReaderOptions{
				"missing book": {Book2: &view.Book2, ExpectedBook: 1, ExpectedLanguage: "en"},
				"legacy":       {Book1: &view.Book1, Book2: &view.Book2, Book1SourceContract: Book1SourceLegacyUnbound},
				"wrong book":   {Book1: &view.Book1, Book2: &view.Book2, ExpectedBook: 2, ExpectedLanguage: "en"},
				"wrong language": {Book1: &view.Book1, Book2: &view.Book2,
					ExpectedBook: 1, ExpectedLanguage: "bn"},
			} {
				if _, err := PreparedFoodRefusalSelection(prepared, invalid); err == nil {
					t.Fatalf("food audit accepted %s context", name)
				}
				if _, err := PreparedFeedingFormsSource(prepared, invalid); err == nil {
					t.Fatalf("forms audit accepted %s context", name)
				}
			}
			missingPair := options
			missingPair.PairedReferences = nil
			if _, err := PreparedFoodRefusalSelection(prepared, missingPair); err == nil {
				t.Fatal("food audit accepted missing paired expectation")
			}
			if _, err := PreparedFeedingFormsSource(prepared, missingPair); err == nil {
				t.Fatal("forms audit accepted missing paired expectation")
			}
			wrongPair := options
			wrongPair.PairedReferences = &PairedReferenceExpectation{State: "unavailable", Reason: "Fixture pair unavailable."}
			if _, err := PreparedFoodRefusalSelection(prepared, wrongPair); err == nil {
				t.Fatal("food audit accepted unavailable paired expectation")
			}
			if _, err := PreparedFeedingFormsSource(prepared, wrongPair); err == nil {
				t.Fatal("forms audit accepted unavailable paired expectation")
			}
			for _, node := range prepared.Nodes {
				if node.Module == nil || node.Module.Code != "B1-29" {
					continue
				}
				node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("Unsupported feeding instruction"))
			}
			if _, err := PreparedFoodRefusalSelection(prepared, options); err == nil {
				t.Fatal("prepared audit accepted extra provider text")
			}
			if _, err := PreparedFeedingFormsSource(prepared, options); err == nil {
				t.Fatal("prepared forms audit accepted extra provider text")
			}
		})
	}
}

func TestFeedingFormsPreparedAuditRequiresPairedContext(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			s, set := heldContextFixture(t)
			set.Book1.FoodRefusalSelected = true
			if held {
				s.LinkedSwallowingConcern = true
			}
			view := feedingTestView(t, s, set)
			n := NativeBindings(s, view)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := feedingBindingOptions(t, n, s, view)
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PreparedFoodRefusalSelection(prepared, options); err != nil {
				t.Fatalf("paired food audit rejected: %v", err)
			}
			if _, err := PreparedFeedingFormsSource(prepared, options); err != nil {
				t.Fatalf("paired forms audit rejected: %v", err)
			}
			options.Book2 = nil
			if _, err := PreparedFoodRefusalSelection(prepared, options); err == nil || !strings.Contains(err.Error(), "requires matching paired Book 2 generation context") {
				t.Fatalf("food audit did not reject missing paired context: %v", err)
			}
			if _, err := PreparedFeedingFormsSource(prepared, options); err == nil || !strings.Contains(err.Error(), "requires matching paired Book 2 generation context") {
				t.Fatalf("forms audit did not reject missing paired context: %v", err)
			}
			wrongLanguage := view.Book2
			wrongLanguage.Metadata.Language = "bn"
			options.Book2 = &wrongLanguage
			if _, err := PreparedFoodRefusalSelection(prepared, options); err == nil || !strings.Contains(err.Error(), "requires matching paired Book 2 generation context") {
				t.Fatalf("food audit did not reject mismatched paired language: %v", err)
			}
			if _, err := PreparedFeedingFormsSource(prepared, options); err == nil || !strings.Contains(err.Error(), "requires matching paired Book 2 generation context") {
				t.Fatalf("forms audit did not reject mismatched paired language: %v", err)
			}
		})
	}
}

func TestFeedingFormsRejectSourceFreeDuplicateDestination(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-29", "B1-30"} {
			t.Run(fmt.Sprintf("held-%t/%s", held, code), func(t *testing.T) {
				s, set := heldContextFixture(t)
				set.Book1.FoodRefusalSelected = true
				if held {
					s.LinkedSwallowingConcern = true
				}
				view := feedingTestView(t, s, set)
				n := NativeBindings(s, view)
				req := n.Books[0]
				doc, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				options := feedingBindingOptions(t, n, s, view)
				for _, duplicate := range []bookdocx.Module{{Blocks: []bookdocx.Block{nativeText("Unexpected provider content")}}, {Gap: "Source unavailable."}} {
					altered := doc
					altered.Nodes = append(append([]bookdocx.ReaderNode(nil), doc.Nodes...), bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: duplicate}})
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, altered, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime destination is duplicated") || out.Len() != 0 {
						t.Fatalf("source-free duplicate node accepted: %v", err)
					}
					if _, err := PreparedFeedingFormsSource(altered, options); err == nil {
						t.Fatal("audit accepted duplicate destination")
					}
				}
				m := req.Modules[code]
				m.Blocks = append(m.Blocks, nativeText("Unexpected provider content"))
				req.Modules[code] = m
				result, err := RenderReader(context.Background(), req, options)
				feedingReaderRejected(t, result, err, "fixed mealtime provider context differs")
			})
		}
	}
}

func TestFeedingFormsRejectTitleAndPreparedDrift(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-29", "B1-30"} {
			t.Run(fmt.Sprintf("held-%t/%s", held, code), func(t *testing.T) {
				s, set := heldContextFixture(t)
				set.Book1.FoodRefusalSelected = true
				if held {
					s.LinkedSwallowingConcern = true
				}
				view := feedingTestView(t, s, set)
				n := NativeBindings(s, view)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				options := feedingBindingOptions(t, n, s, view)
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateFixedMealtimeProjection(prepared, options, true); err != nil {
					t.Fatalf("valid prepared source: %v", err)
				}
				for _, node := range prepared.Nodes {
					if node.Module != nil && node.Module.Code == code {
						node.Module.Title[0].Runs[0].Text = "Changed prepared heading"
					}
				}
				if err := validateFixedMealtimeProjection(prepared, options, true); err == nil {
					t.Fatal("changed prepared title accepted")
				}
				for _, node := range doc.Nodes {
					if node.Module != nil && node.Module.Code == code {
						node.Module.Title[0].Runs[0].Text = "Changed raw heading"
					}
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed mealtime title differs from pinned master") || out.Len() != 0 {
					t.Fatalf("changed title accepted: %v", err)
				}
				if _, err := PreparedFeedingFormsSource(doc, options); err == nil {
					t.Fatal("audit accepted changed title")
				}
				m := n.Books[0].Modules[code]
				m.Blocks = append(m.Blocks, nativeText("Unexpected provider content"))
				n.Books[0].Modules[code] = m
				result, err := RenderReader(context.Background(), n.Books[0], options)
				feedingReaderRejected(t, result, err, "fixed mealtime provider context differs")
			})
		}
	}
}

func TestFeedingFormsRejectUntrustedPreparedLabel(t *testing.T) {
	s, set := heldContextFixture(t)
	set.Book1.FoodRefusalSelected = true
	for i := range set.Book1.Sections {
		if set.Book1.Sections[i].BlockID == "B1-007" {
			set.Book1.Sections[i].Prose = append(set.Book1.Sections[i].Prose, "B1-15")
		}
	}
	view := feedingTestView(t, s, set)
	n := NativeBindings(s, view)
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	options := feedingBindingOptions(t, n, s, view)
	var valid bytes.Buffer
	if err := RenderReaderHTML(&valid, doc, options); err != nil {
		t.Fatalf("trusted master label rejected: %v", err)
	}
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-15" {
			node.Module.Title[0].Runs[0].Text = "Untrusted title"
		}
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
		t.Fatalf("untrusted prepared label accepted: %v", err)
	}
}

func TestFeedingFormsRejectMasterIdentityDrift(t *testing.T) {
	s := profile.Stored{}
	set := feedingTestSet()
	n := NativeBindings(s, set)
	for _, change := range []string{"version", "hash"} {
		t.Run(change, func(t *testing.T) {
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if change == "version" {
				doc.Version = "v2"
			} else {
				doc.TemplateSHA256 = "wrong"
			}
			options := feedingBindingOptions(t, n, s, set)
			var out bytes.Buffer
			want := "reader Book 1 source master does not match"
			if change == "version" {
				want = "reader Book 1 source version is unavailable"
			}
			if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("changed master identity accepted: %v", err)
			}
			if _, err := PreparedFeedingFormsSource(doc, options); err == nil {
				t.Fatal("audit accepted changed master identity")
			}
		})
	}
}
