package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func fixedGuidanceFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	set.Book1.Metadata.GenerationDate, set.Book2.Metadata.GenerationDate = set.AsOf, set.AsOf
	set.Book1.Letter = letterPage(set.Book1.Child.DisplayName)
	set.Book2.MealSections[0].Recipes[0].Ingredients = []IngredientLine{{Name: "Synthetic ingredient", Quantity: "12.50 g"}}
	set.Book2.MealSections[0].Recipes[0].Serving = "79.6 g"
	set.Book1.Sections = []Section{
		{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Growth record", Growth: []GrowthRow{{MeasuredOn: "2026-11-20", WeightKg: "12.50 kg", ZScores: "Recorded value -1.7", Interpretation: "Recorded observation only.", MeasuredBy: "Recorded clinician"}}},
		{BlockID: "B1-005", TemplateID: "B1-STAGE-01", Title: "Daily feeding reference", Purpose: "Synthetic feeding reference for a test only."},
	}
	return s, set
}

func fixedGuidanceHeldFixture(t *testing.T, s profile.Stored, set Set) Set {
	t.Helper()
	set = heldSet(s, set)
	hold := set.Book1.RecipeHold
	if hold == nil {
		t.Fatal("held fixture has no recorded hold")
	}
	set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("held fixture telemetry: %v", err)
	}
	return set
}

func fixedGuidanceReaderOptions(t *testing.T, s profile.Stored, set Set, n NativeSet) ReaderOptions {
	t.Helper()
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture telemetry: %v", err)
	}
	pair := n.PairedReferenceExpectation()
	want := "available"
	if set.Book1.RecipeHold != nil {
		want = "held"
	}
	if pair.State != want || !reflect.DeepEqual(pair.References, n.Books[0].RecipeReferences) || (want == "available" && len(pair.References) == 0) || (want == "held" && (pair.Reason != models.SwallowingReviewMessage || len(pair.References) != 0)) {
		t.Fatalf("fixture paired outcome: %+v", pair)
	}
	return ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
}

func fixedGuidanceNoResult(result ReaderResult) bool {
	return reflect.DeepEqual(result, ReaderResult{})
}

func TestFixedGuidancePairedRecipeIndex(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	set.Book2.MealSections[0].Number = 1
	second := set.Book2.MealSections[0].Recipes[0]
	second.RecipeID, second.Number, second.Title = "SYNTHETIC-002", 2, "Synthetic lunch dish"
	set.Book2.MealSections = append(set.Book2.MealSections, MealSection{Number: 2, Title: "Lunch", Recipes: []RecipeCard{second}})
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{
		{RecipeID: set.Book2.MealSections[0].Recipes[0].RecipeID, RecipeName: set.Book2.MealSections[0].Recipes[0].Title, Source: "provider"},
		{RecipeID: second.RecipeID, RecipeName: second.Title, Source: "provider"},
	}}}}
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	set.Book1.Sections = append(set.Book1.Sections, recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections)))

	check := func(t *testing.T, set Set, n NativeSet, wantError string) {
		t.Helper()
		pair := n.PairedReferenceExpectation()
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		err = validateFixedGuidance(doc, options)
		if wantError != "" {
			if err == nil || err.Error() != wantError {
				t.Fatalf("wrong validation result: %v", err)
			}
			result, readerErr := RenderReader(context.Background(), n.Books[0], options)
			if readerErr == nil || readerErr.Error() != wantError || !fixedGuidanceNoResult(result) {
				t.Fatalf("public reader did not reject without a result: %v", readerErr)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || err.Error() != wantError || out.Len() != 0 {
				t.Fatalf("HTML reader did not reject before output: %v", err)
			}
			return
		}
		if err != nil {
			t.Fatalf("valid fixed guidance rejected: %v", err)
		}
		prepared, err := PrepareParentReader(doc, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidatePreparedFixedGuidance(prepared, options); err != nil {
			t.Fatalf("valid prepared guidance rejected: %v", err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, options); err != nil || out.Len() == 0 {
			t.Fatalf("valid public HTML rejected: %v", err)
		}
	}

	t.Run("ordinary", func(t *testing.T) {
		before, err := json.Marshal(set)
		if err != nil {
			t.Fatal(err)
		}
		n := NativeBindings(s, set)
		after, err := json.Marshal(set)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("binding changed the assembled set")
		}
		owners := map[string]bool{}
		for i, block := range n.Books[0].Modules["B1-03"].Blocks {
			if block.Paragraph == nil || len(block.Paragraph.Runs) == 0 {
				continue
			}
			var want string
			if block.Paragraph.Runs[0].Text == "B1-RECIPEINDEX-01: Recipes" {
				want = "provider-section/B1-RECIPEINDEX-01"
			} else if strings.HasPrefix(block.Source, fixedGuidancePrefix+"D15") {
				want = "supplied-word/B1-03"
			}
			if want != "" {
				path := fmt.Sprintf("%s/Blocks/%d/Paragraph/Runs/0/Text", nativeModulePath(1, "B1-03"), i)
				if n.fallback.Bindings[path].Owner.Source != want {
					t.Fatalf("incorrect source owner at %s", path)
				}
				owners[want] = true
			}
		}
		if len(owners) != 2 {
			t.Fatal("index or fixed guidance owner missing")
		}
		check(t, set, n, "")
	})
	t.Run("altered index", func(t *testing.T) {
		n := NativeBindings(s, set)
		m := n.Books[0].Modules["B1-03"]
		found := false
		for i := range m.Blocks {
			if m.Blocks[i].Paragraph != nil && parentBook2Runs(m.Blocks[i].Paragraph.Runs) == "Recipe Link Index" {
				m.Blocks[i].Paragraph.Runs[0].Text = "Altered index"
				found = true
				break
			}
		}
		if !found {
			t.Fatal("recipe index subtitle not found")
		}
		n.Books[0].Modules["B1-03"] = m
		check(t, set, n, "fixed guidance source coverage changed at B1-03")
	})
	t.Run("altered guidance source", func(t *testing.T) {
		n := NativeBindings(s, set)
		m := n.Books[0].Modules["B1-03"]
		found := false
		for i := range m.Blocks {
			if strings.HasPrefix(m.Blocks[i].Source, fixedGuidancePrefix+"D15") {
				m.Blocks[i].Source += "/altered"
				found = true
				break
			}
		}
		if !found {
			t.Fatal("fixed guidance source not found")
		}
		n.Books[0].Modules["B1-03"] = m
		check(t, set, n, "fixed guidance differs from its English Word source at B1-03")
	})
	t.Run("altered guidance text", func(t *testing.T) {
		n := NativeBindings(s, set)
		m := n.Books[0].Modules["B1-03"]
		found := false
		for i := range m.Blocks {
			if strings.HasPrefix(m.Blocks[i].Source, fixedGuidancePrefix+"D15") {
				m.Blocks[i].Paragraph.Runs[0].Text = "Altered guidance"
				found = true
				break
			}
		}
		if !found {
			t.Fatal("fixed guidance text not found")
		}
		n.Books[0].Modules["B1-03"] = m
		check(t, set, n, "fixed guidance differs from its English Word source at B1-03")
	})
	t.Run("altered chapter row", func(t *testing.T) {
		n := NativeBindings(s, set)
		m := n.Books[0].Modules["B1-03"]
		found := false
		for i := range m.Blocks {
			if m.Blocks[i].Table != nil && len(m.Blocks[i].Table.Rows) == 1 && len(m.Blocks[i].Table.Rows[0]) == 3 {
				m.Blocks[i].Table.Rows[0][2] = "SYNTHETIC-OTHER"
				found = true
				break
			}
		}
		if !found {
			t.Fatal("recipe index chapter row not found")
		}
		n.Books[0].Modules["B1-03"] = m
		check(t, set, n, "fixed guidance source coverage changed at B1-03")
	})
	t.Run("altered assembly index", func(t *testing.T) {
		altered := set
		altered.Book1.Sections = append([]Section(nil), set.Book1.Sections...)
		altered.Book1.Sections[len(altered.Book1.Sections)-1].Purpose = "Altered source"
		check(t, altered, NativeBindings(s, altered), "fixed guidance source coverage changed at B1-03")
	})
	t.Run("altered template identity", func(t *testing.T) {
		altered := set
		altered.Book1.Sections = append([]Section(nil), set.Book1.Sections...)
		altered.Book1.Sections[len(altered.Book1.Sections)-1].TemplateID = "wrong-template"
		check(t, altered, NativeBindings(s, altered), "fixed guidance source coverage changed at B1-03")
	})
	t.Run("duplicate index", func(t *testing.T) {
		altered := set
		altered.Book1.Sections = append(append([]Section(nil), set.Book1.Sections...), set.Book1.Sections[len(set.Book1.Sections)-1])
		check(t, altered, NativeBindings(s, altered), "fixed guidance source coverage changed at B1-03")
	})
	t.Run("stale selected recipes", func(t *testing.T) {
		n := NativeBindings(s, set)
		altered := set
		altered.Book2.MealSections = append([]MealSection(nil), set.Book2.MealSections...)
		altered.Book2.MealSections[1].Recipes = append([]RecipeCard(nil), set.Book2.MealSections[1].Recipes...)
		altered.Book2.MealSections[1].Recipes[0].RecipeID = "SYNTHETIC-OTHER"
		check(t, altered, n, "fixed guidance source coverage changed at B1-03")
	})
	t.Run("empty selection", func(t *testing.T) {
		empty := set
		empty.Book1.Sections = append([]Section(nil), set.Book1.Sections[:len(set.Book1.Sections)-1]...)
		empty.Book2.MealSections = nil
		empty.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
		empty.RecipeReferences = nil
		n := NativeBindings(s, empty)
		if n.PairedReferenceExpectation().State != "none_selected" {
			t.Fatal("empty selection was not completed")
		}
		check(t, empty, n, "")
		empty.Book1.Sections = append(empty.Book1.Sections, recipeLinkIndexSection(nil))
		check(t, empty, NativeBindings(s, empty), "fixed guidance source coverage changed at B1-03")
	})
	t.Run("held", func(t *testing.T) {
		heldProfile := s
		heldProfile.LinkedSwallowingConcern = true
		held := fixedGuidanceHeldFixture(t, heldProfile, set)
		n := NativeBindings(heldProfile, held)
		check(t, held, n, "")
		for _, block := range n.Books[0].Modules["B1-03"].Blocks {
			if block.Paragraph != nil && strings.Contains(parentBook2Runs(block.Paragraph.Runs), "B1-RECIPEINDEX-01") {
				t.Fatal("held output retained the recipe index")
			}
		}
	})
}

func fixedGuidanceText(t *testing.T, output string) string {
	t.Helper()
	return strings.Join(strings.Fields(readerVisibleText(t, output)), " ")
}

func TestFixedGuidanceNativeAndLegacy(t *testing.T) {
	onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
	for _, tc := range []struct {
		name         string
		condition    *profile.ClinicalCondition
		linked, held bool
	}{
		{name: "general"},
		{name: "explicit no", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "No"}},
		{name: "recorded raw", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}, held: true},
		{name: "expired retained", condition: &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}, held: true},
		{name: "linked", linked: true, held: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, set := fixedGuidanceFixture(t)
			s.LinkedSwallowingConcern = tc.linked
			if tc.condition != nil {
				s.Conditions = []profile.ClinicalCondition{*tc.condition}
			}
			before := nativeObjectHash([]any{s, set})
			projected := set
			if tc.held {
				projected = fixedGuidanceHeldFixture(t, s, set)
			}
			n := NativeBindings(s, projected)
			if tc.held != n.Books[0].Modules["B1-17"].Suppressed {
				t.Fatal("portion suppression differs from recorded hold")
			}
			if tc.held && (len(n.Books[0].Modules["B1-17"].Blocks) != 0 || len(n.Books[0].RecipeReferences) != 0) {
				t.Fatal("held output regained portions or recipe references")
			}
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			docBefore := nativeObjectHash(doc)
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, fixedGuidanceReaderOptions(t, s, projected, n)); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, projected.Book1.Metadata, projected.Book1); err != nil {
				t.Fatal(err)
			}
			for name, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				text := fixedGuidanceText(t, output)
				for _, d := range []int{2, 4, 5, 6, 7, 9, 15, 16, 24, 26, 221, 224, 230, 232, 245, 254, 260} {
					want := fixedGuidanceSource[d].Text
					if d == 24 {
						want = strings.SplitN(want, ". ", 2)[1]
					}
					if !strings.Contains(text, strings.Join(strings.Fields(want), " ")) {
						t.Errorf("%s missing source D%d", name, d)
					}
				}
				for _, value := range []string{"Weight relative to age", "12.50 kg", "Recorded value -1.7", "Recorded observation only.", "Derived WHO results, where available, appear separately with their reference sources.", "No growth-trend interpretation or classification is calculated."} {
					if !strings.Contains(text, value) {
						t.Errorf("%s lost %q", name, value)
					}
				}
				for _, bad := range []string{fixedGuidanceGrowthGap, fixedGuidancePortionGap, "Reference-system selection remains unavailable.", "No new percentile, z-score, growth trend or classification is calculated for this child.", "Scope of the withheld growth-threshold panels:", "based on your child's consultation", "always available through", "RCP-001", "unique reference codes", "based on the approved nutritional assessment", "As per personalised plan", "Follow any portions", "Approximate percentile", "Severe thinness", "Below −3 SD", "240 ml", "120 ml", "60 ml", "B1-11", "word/document.xml", fixedGuidanceWordSHA} {
					if strings.Contains(text, bad) {
						t.Errorf("%s printed forbidden %q", name, bad)
					}
				}
				if tc.held {
					if !strings.Contains(text, models.SwallowingReviewMessage) {
						t.Errorf("%s lost hold notice", name)
					}
					for _, bad := range []string{fixedGuidanceSource[317].Text, "250 ml", "Recommended portion", "Find in Book 2", "Synthetic reference dish", "BOOK 2: Recipes and Beverages"} {
						if strings.Contains(text, bad) {
							t.Errorf("%s held output printed %q", name, bad)
						}
					}
				} else {
					for _, want := range []string{fixedGuidanceSource[317].Text, fixedGuidanceSource[320].Text, fixedGuidanceSource[327].Text, fixedGuidanceSource[328].Text, fixedGuidanceSource[332].Text, "250 ml", "5 ml", "15 ml", "Varies by capacity", "where suitable", "This is a general portion reference. Recipe quantities remain unchanged."} {
						if !strings.Contains(text, want) {
							t.Errorf("%s missing portion reference %q", name, want)
						}
					}
				}
			}
			if !tc.held {
				if count := strings.Count(native.String(), `id="recipe-link-1"`); count != 0 {
					t.Fatalf("removed recipe reference count=%d", count)
				}
				if !strings.Contains(native.String(), "How to use both books") || strings.Contains(native.String(), "<h4>Recipe links</h4>") {
					t.Fatal("instructions and reference headings missing")
				}
			}
			if before != nativeObjectHash([]any{s, set}) || docBefore != nativeObjectHash(doc) {
				t.Fatal("rendering mutated source records")
			}
			boundBefore := nativeObjectHash(n.Books)
			n.nativeFixedGuidance(projected)
			if boundBefore != nativeObjectHash(n.Books) {
				t.Fatal("binding duplicated guidance or changed Book 2")
			}
		})
	}
}

func TestFixedGuidanceRejectsSourceDrift(t *testing.T) {
	for _, change := range []string{"text", "table", "source", "role and source", "missing paragraph", "missing module", "wrong module", "duplicate module", "language", "master", "title", "unknown tag"} {
		t.Run(change, func(t *testing.T) {
			s, set := fixedGuidanceFixture(t)
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := fixedGuidanceReaderOptions(t, s, set, n)
			if err := validateFixedGuidance(doc, options); err != nil {
				t.Fatalf("positive control: %v", err)
			}
			var positive bytes.Buffer
			if err := RenderReaderHTML(&positive, doc, options); err != nil || positive.Len() == 0 {
				t.Fatalf("public positive control: %v", err)
			}
			for i := range doc.Nodes {
				m := doc.Nodes[i].Module
				if m == nil || m.Code != "B1-11" {
					continue
				}
				for j := range m.Content.Blocks {
					b := &m.Content.Blocks[j]
					if !strings.HasPrefix(b.Source, fixedGuidancePrefix) {
						continue
					}
					switch change {
					case "text":
						b.Paragraph.Runs[0].Text += " changed"
					case "source":
						b.Source = "unknown-source"
					case "role and source":
						b.Role, b.Source = "", ""
					case "missing paragraph":
						m.Content.Blocks = append(m.Content.Blocks[:j], m.Content.Blocks[j+1:]...)
					case "unknown tag":
						m.Content.Blocks = append(m.Content.Blocks, bookdocx.Block{Source: "unknown-source", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "unknown"}}}})
					}
					break
				}
				switch change {
				case "table":
					for _, b := range m.Content.Blocks {
						if strings.HasPrefix(b.Source, fixedGuidancePrefix) && b.Table != nil {
							b.Table.Rows[1][1] = "invented value"
							break
						}
					}
				case "missing module":
					doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
				case "wrong module":
					m.Code = "B1-12"
				case "duplicate module":
					doc.Nodes = append(doc.Nodes, doc.Nodes[i])
				case "language":
					doc.Language = "bn"
				case "master":
					doc.TemplateSHA256 = "changed"
				case "title":
					m.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Changed title"}}}}}
				}
				break
			}
			var out bytes.Buffer
			err = RenderReaderHTML(&out, doc, options)
			want := "fixed guidance"
			if change == "language" {
				want = "reader output does not match its expected book and language"
			}
			if change == "master" {
				want = "reader Book 1 source master does not match"
			}
			if err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("source drift missed its guard: %v", err)
			}
		})
	}
}

func TestFixedGuidanceHeldInjectionAndSuppression(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	s.LinkedSwallowingConcern = true
	set = fixedGuidanceHeldFixture(t, s, set)
	for _, injection := range []string{"portion", "recipe blank", "reference", "hold notice"} {
		t.Run(injection, func(t *testing.T) {
			n := NativeBindings(s, set)
			options := fixedGuidanceReaderOptions(t, s, set, n)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateFixedGuidance(doc, options); err != nil {
				t.Fatal(err)
			}
			var positive bytes.Buffer
			if err := RenderReaderHTML(&positive, doc, options); err != nil || positive.Len() == 0 {
				t.Fatalf("held positive control: %v", err)
			}
			if injection == "portion" {
				titles, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
				if err != nil {
					t.Fatal(err)
				}
				doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-17", Title: titles["B1-17"], Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText("unverified portion")}}}})
			}
			if injection == "reference" {
				doc.RecipeReferences = []bookdocx.RecipeReference{{Title: "Unreleased recipe"}}
			}
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-03" {
					continue
				}
				if injection == "recipe blank" {
					node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeTable([]string{"Recipe", "Portion"}, []string{"", ""}))
				}
				if injection == "hold notice" {
					node.Module.Content.Blocks = node.Module.Content.Blocks[1:]
				}
			}
			want := "fixed reading guidance must preserve the recipe hold"
			if injection == "portion" {
				want = "fixed portion guidance cannot appear during recipe hold"
			}
			if injection == "hold notice" {
				want = "fixed guidance hold differs from generation context"
			}
			if err := validateFixedGuidance(doc, options); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("held injection missed its source guard: %v", err)
			}
			if injection == "reference" {
				want = "paired recipe references do not match the generation snapshot"
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("held injection missed its public guard: %v", err)
			}
		})
	}
	n := NativeSet{Books: [2]bookdocx.Request{{Language: "en", Modules: map[string]bookdocx.Module{"B1-17": {Suppressed: true, Gap: "retained suppression"}}}}}
	before := nativeObjectHash(n.Books)
	n.nativeFixedGuidance(Set{})
	if before != nativeObjectHash(n.Books) {
		t.Fatal("explicit suppression reopened")
	}
}

func TestFixedGuidanceRejectsSurroundingInjection(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
			for _, position := range []string{"before", "after", "duplicate"} {
				if held && code == "B1-17" && position == "duplicate" {
					continue
				}
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, position), func(t *testing.T) {
					s, set := fixedGuidanceFixture(t)
					set.Book1.Letter.Body = []string{"Recorded letter text."}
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
					if err := validateFixedGuidance(doc, options); err != nil {
						t.Fatalf("recorded source positive control: %v", err)
					}
					var positive bytes.Buffer
					if err := RenderReaderHTML(&positive, doc, options); err != nil || positive.Len() == 0 {
						t.Fatalf("public positive control: %v", err)
					}
					if position == "duplicate" {
						for _, node := range doc.Nodes {
							if node.Module != nil && node.Module.Code == code {
								doc.Nodes = append(doc.Nodes, node)
								break
							}
						}
					} else {
						m := n.Books[0].Modules[code]
						injected := nativeText("unverified extra")
						if position == "before" {
							m.Blocks = append([]bookdocx.Block{injected}, m.Blocks...)
						} else {
							m.Blocks = append(m.Blocks, injected)
						}
						n.Books[0].Modules[code] = m
						result, err := RenderReader(context.Background(), n.Books[0], options)
						want := "fixed guidance"
						if held && code == "B1-03" {
							want = "fixed reading guidance must preserve the recipe hold without recipe placeholders"
						}
						if held && code == "B1-17" {
							want = "suppressed module requires an omission reason and no content"
						}
						if err == nil || !strings.Contains(err.Error(), want) || !fixedGuidanceNoResult(result) {
							t.Fatalf("unverified block missed its reader guard: %v", err)
						}
						if held && code == "B1-17" {
							titles, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
							if err != nil {
								t.Fatal(err)
							}
							doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Title: titles[code], Content: m}})
						} else {
							doc, err = bookdocx.ReadContent(context.Background(), n.Books[0])
							if err != nil {
								t.Fatal(err)
							}
						}
					}
					var out bytes.Buffer
					err = RenderReaderHTML(&out, doc, options)
					want := "fixed guidance"
					if held && code == "B1-03" && position != "duplicate" {
						want = "fixed reading guidance must preserve the recipe hold without recipe placeholders"
					}
					if held && code == "B1-17" {
						want = "fixed portion guidance cannot appear during recipe hold"
					}
					if err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
						t.Fatalf("unverified block missed its HTML guard: %v", err)
					}
				})
			}
		}
	}
}

func TestFixedGuidanceRecordedProviderAndGap(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, gap := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%t/gap=%t", held, gap), func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				set.Book1.Letter.Body = []string{"Recorded custom letter."}
				if gap {
					set.Book1.Sections = nil
				}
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
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err != nil {
					t.Fatal(err)
				}
				visible := fixedGuidanceText(t, out.String())
				if !strings.Contains(visible, "Recorded custom letter.") {
					t.Fatal("recorded letter was lost")
				}
				if !gap && !strings.Contains(visible, "Recorded observation only.") {
					t.Fatal("recorded growth observation was lost")
				}
				prepared, err := PrepareParentReader(doc, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := ValidatePreparedFixedGuidance(prepared, options); err != nil {
					t.Fatalf("prepared source positive control: %v", err)
				}
				for _, node := range prepared.Nodes {
					if node.Module != nil && (node.Module.Code == "B1-02" || node.Module.Code == "B1-03" || node.Module.Code == "B1-11" || (!held && node.Module.Code == "B1-17")) {
						if !reflect.DeepEqual(fixedGuidanceParts(node.Module.Content.Blocks), fixedGuidanceExpectedFor(node.Module.Code, held)) {
							t.Fatal("prepared source differs from the verified source")
						}
					}
				}
				for _, mutation := range []string{"title", "provider", "duplicate", "missing", "wrong module"} {
					body, err := json.Marshal(prepared)
					if err != nil {
						t.Fatal(err)
					}
					var changed bookdocx.ReaderDocument
					if err := json.Unmarshal(body, &changed); err != nil {
						t.Fatal(err)
					}
					copyTestOmissionAuthority(t, prepared, changed)
					for i, node := range changed.Nodes {
						if node.Module == nil || node.Module.Code != "B1-11" {
							continue
						}
						switch mutation {
						case "title":
							node.Module.Title = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Changed title"}}}}}
						case "provider":
							node.Module.Content.Blocks = append([]bookdocx.Block{nativeText("Unverified provider text")}, node.Module.Content.Blocks...)
						case "duplicate":
							changed.Nodes = append(changed.Nodes, node)
						case "missing":
							changed.Nodes = append(changed.Nodes[:i], changed.Nodes[i+1:]...)
						case "wrong module":
							node.Module.Code = "B1-12"
						}
						break
					}
					if err := ValidatePreparedFixedGuidance(changed, options); err == nil {
						t.Fatalf("prepared %s change accepted", mutation)
					}
				}
				module := n.Books[0].Modules["B1-11"]
				role := module.Blocks[0].Role
				module.Blocks[0] = nativeText(parentBook2Runs(module.Blocks[0].Paragraph.Runs) + " altered")
				n.Books[0].Modules["B1-11"] = module
				if !gap {
					if role != "writing-heading" {
						t.Fatalf("recorded growth fixture lost its writing heading: %q", role)
					}
					const want = "module B1-11: writing table requires its native heading and writing rows"
					rejected, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err == nil || err.Error() != want || !reflect.DeepEqual(rejected, bookdocx.ReaderDocument{}) {
						t.Fatalf("roleless growth heading missed its earlier content guard: %v", err)
					}
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || err.Error() != "reader content: "+want || !fixedGuidanceNoResult(result) {
						t.Fatalf("roleless growth heading reached reader output: %v", err)
					}
				}
				module.Blocks[0].Role = role
				n.Books[0].Modules["B1-11"] = module
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || !strings.Contains(err.Error(), "fixed guidance source coverage changed") || !fixedGuidanceNoResult(result) {
					t.Fatalf("altered provider or gap missed its reader guard: %v", err)
				}
				doc, err = bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				out.Reset()
				if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed guidance source coverage changed") || out.Len() != 0 {
					t.Fatalf("altered provider or gap missed its HTML guard: %v", err)
				}
			})
		}
	}
}

func TestFixedGuidanceTitleStructure(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedGuidanceFixture(t)
		if held {
			s.LinkedSwallowingConcern = true
			set = fixedGuidanceHeldFixture(t, s, set)
		}
		n := NativeBindings(s, set)
		options := fixedGuidanceReaderOptions(t, s, set, n)
		legacyOptions := options
		legacyOptions.Book1SourceContract = Book1SourceLegacyUnbound
		raw, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, raw, options); err != nil || out.Len() == 0 {
			t.Fatalf("held=%t raw positive control: %v", held, err)
		}
		out.Reset()
		if err := validateFixedGuidance(raw, legacyOptions); err != nil {
			t.Fatalf("held=%t bound fixed-guidance legacy control: %v", held, err)
		}
		prepared, err := PrepareParentReader(raw, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidatePreparedFixedGuidance(prepared, options); err != nil {
			t.Fatalf("held=%t prepared positive control: %v", held, err)
		}
		if err := ValidatePreparedFixedGuidance(prepared, legacyOptions); err != nil {
			t.Fatalf("held=%t bound legacy prepared positive control: %v", held, err)
		}
		for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
			if held && code == "B1-17" {
				continue
			}
			for _, mutation := range []string{"empty paragraph", "empty run", "split run", "paragraph style", "bold", "italic", "source slot"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, mutation), func(t *testing.T) {
					for _, stage := range []struct {
						name string
						doc  bookdocx.ReaderDocument
					}{{"raw", raw}, {"prepared", prepared}} {
						body, err := json.Marshal(stage.doc)
						if err != nil {
							t.Fatal(err)
						}
						var changed bookdocx.ReaderDocument
						if err := json.Unmarshal(body, &changed); err != nil {
							t.Fatal(err)
						}
						copyTestOmissionAuthority(t, stage.doc, changed)
						found := false
						for _, node := range changed.Nodes {
							if node.Module == nil || node.Module.Code != code {
								continue
							}
							found = true
							title := &node.Module.Title
							if len(*title) != 1 || len((*title)[0].Runs) != 1 {
								t.Fatalf("unexpected %s master title structure", stage.name)
							}
							switch mutation {
							case "empty paragraph":
								*title = append(*title, bookdocx.ReaderParagraph{})
							case "empty run":
								(*title)[0].Runs = append((*title)[0].Runs, bookdocx.Run{})
							case "split run":
								text := (*title)[0].Runs[0].Text
								(*title)[0].Runs = []bookdocx.Run{{Text: text[:1]}, {Text: text[1:]}}
							case "paragraph style":
								(*title)[0].Style = "Changed"
							case "bold":
								(*title)[0].Runs[0].Bold = true
							case "italic":
								(*title)[0].Runs[0].Italic = true
							case "source slot":
								(*title)[0].SourceSlot = "changed"
							}
							break
						}
						if !found {
							t.Fatalf("%s target missing", code)
						}
						for _, checkOptions := range []ReaderOptions{options, legacyOptions} {
							if stage.name == "raw" {
								if err := validateFixedGuidance(changed, checkOptions); err == nil || !strings.Contains(err.Error(), "fixed guidance master title changed") {
									t.Fatalf("raw title mutation missed fixed-guidance guard: %v", err)
								}
								if checkOptions.Book1SourceContract == Book1SourceCurrent {
									out.Reset()
									err = RenderReaderHTML(&out, changed, checkOptions)
									if err == nil || !strings.Contains(err.Error(), "fixed guidance master title changed") || out.Len() != 0 {
										t.Fatalf("raw title mutation reached output: %v", err)
									}
								}
							} else if err := ValidatePreparedFixedGuidance(changed, checkOptions); err == nil || !strings.Contains(err.Error(), "prepared fixed guidance master title changed") {
								t.Fatalf("prepared title mutation was not rejected: %v", err)
							}
						}
					}
				})
			}
		}
	}
}

func TestFixedGuidanceRejectsEntryClaims(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := fixedGuidanceFixture(t)
		if held {
			s.LinkedSwallowingConcern = true
			set = fixedGuidanceHeldFixture(t, s, set)
		}
		n := NativeBindings(s, set)
		suppressed := n.Books[0].Modules["B1-12"]
		if !suppressed.Suppressed || suppressed.RetainForValidation || suppressed.Gap == "" || len(suppressed.Blocks)+len(suppressed.Entries) != 0 {
			t.Fatal("empty growth-plan fixture lost its suppression contract")
		}
		// Retain the honest gap so both raw and prepared entry destinations come from ReadContent.
		originalRequest, err := json.Marshal(n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		request := n.Books[0]
		request.Modules = make(map[string]bookdocx.Module, len(n.Books[0].Modules))
		for code, module := range n.Books[0].Modules {
			request.Modules[code] = module
		}
		destination := suppressed
		destination.Suppressed = false
		request.Modules["B1-12"] = destination
		current := fixedGuidanceReaderOptions(t, s, set, n)
		legacy := current
		legacy.Book1SourceContract = Book1SourceLegacyUnbound
		var olderOutput bytes.Buffer
		older := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
		if err := RenderReaderHTML(&olderOutput, older, legacy); err != nil || olderOutput.Len() == 0 {
			t.Fatalf("source-free older reader control: %v", err)
		}
		raw, err := bookdocx.ReadContent(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		gapFound := false
		for _, node := range raw.Nodes {
			if node.Module != nil && node.Module.Code == "B1-12" {
				content := node.Module.Content
				gapFound = !content.Suppressed && !content.RetainForValidation && content.Gap == destination.Gap && len(content.Blocks)+len(content.Entries) == 0
			}
		}
		if !gapFound {
			t.Fatal("entry destination lost its honest gap")
		}
		var baseline bytes.Buffer
		if err := RenderReaderHTML(&baseline, raw, current); err != nil || baseline.Len() == 0 {
			t.Fatalf("unmodified gap destination rejected: %v", err)
		}
		prepared, err := PrepareParentReader(raw, current)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidatePreparedFixedGuidanceFromRaw(raw, prepared, legacy); err != nil {
			t.Fatalf("bound legacy raw-to-prepared positive control: %v", err)
		}
		rawWithoutDOCX := raw
		rawWithoutDOCX.DOCX = nil
		for _, options := range []ReaderOptions{current, legacy} {
			if err := ValidatePreparedFixedGuidanceFromRaw(rawWithoutDOCX, prepared, options); err != nil {
				t.Fatalf("byte-free raw audit control: %v", err)
			}
		}
		alteredRaw := rawWithoutDOCX
		alteredRaw.RecipeReferences = append(append([]bookdocx.RecipeReference(nil), raw.RecipeReferences...), bookdocx.RecipeReference{RecipeID: "unexpected"})
		if err := ValidatePreparedFixedGuidanceFromRaw(alteredRaw, prepared, current); err == nil {
			t.Fatal("raw-only paired-reference drift passed the audit")
		}
		foreignRaw, foreignPrepared := raw, prepared
		foreignRaw.Book, foreignPrepared.Book = 2, 2
		if err := validateFixedGuidance(foreignRaw, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("raw source claim accepted in another book: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(foreignPrepared, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("prepared source claim accepted in another book: %v", err)
		}
		oldOtherBook := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}}
		if err := validateFixedGuidance(oldOtherBook, legacy); err != nil {
			t.Fatalf("source-free other book control: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(oldOtherBook, legacy); err != nil {
			t.Fatalf("source-free prepared other book control: %v", err)
		}
		oldOtherBook.Nodes = []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-01", Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}}}}}}}
		if err := validateFixedGuidance(oldOtherBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("wrong-book entry source accepted: %v", err)
		}
		if err := ValidatePreparedFixedGuidance(oldOtherBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
			t.Fatalf("wrong-book prepared entry source accepted: %v", err)
		}
		var wrongBookOutput bytes.Buffer
		if err := RenderReaderHTML(&wrongBookOutput, oldOtherBook, legacy); err == nil || wrongBookOutput.Len() != 0 {
			t.Fatal("wrong-book entry source reached HTML")
		}
		for _, stage := range []struct {
			name string
			doc  bookdocx.ReaderDocument
		}{{"raw", raw}, {"prepared", prepared}} {
			for _, moved := range []bool{false, true} {
				for _, target := range []string{"B1-11", "B1-12"} {
					t.Run(fmt.Sprintf("held=%t/%s/moved=%t/%s", held, stage.name, moved, target), func(t *testing.T) {
						body, err := json.Marshal(stage.doc)
						if err != nil {
							t.Fatal(err)
						}
						var changed bookdocx.ReaderDocument
						if err := json.Unmarshal(body, &changed); err != nil {
							t.Fatal(err)
						}
						copyTestOmissionAuthority(t, stage.doc, changed)
						for _, node := range changed.Nodes {
							if node.Module == nil {
								continue
							}
							if moved {
								var keep []bookdocx.Block
								for _, block := range node.Module.Content.Blocks {
									if len(fixedGuidanceParts([]bookdocx.Block{block})) == 0 {
										keep = append(keep, block)
									}
								}
								node.Module.Content.Blocks = keep
							}
						}
						if moved {
							if stage.name == "raw" {
								err = validateFixedGuidance(changed, legacy)
							} else {
								err = ValidatePreparedFixedGuidance(changed, legacy)
							}
							if err != nil {
								t.Fatalf("source-free older positive control: %v", err)
							}
							if stage.name == "prepared" {
								if err := ValidatePreparedFixedGuidanceFromRaw(raw, changed, legacy); err == nil || !strings.Contains(err.Error(), "lost its verified source binding") {
									t.Fatalf("stripped prepared legacy source accepted: %v", err)
								}
								wrongBook := changed
								wrongBook.Book = 2
								if err := ValidatePreparedFixedGuidanceFromRaw(raw, wrongBook, legacy); err == nil || !strings.Contains(err.Error(), "cannot appear in another book") {
									t.Fatalf("stripped prepared source changed books: %v", err)
								}
							} else if err := ValidatePreparedFixedGuidanceFromRaw(changed, changed, legacy); err != nil {
								t.Fatalf("source-free raw-to-prepared older control: %v", err)
							}
						}
						found := false
						for _, node := range changed.Nodes {
							if node.Module != nil && node.Module.Code == target {
								found = true
								node.Module.Content.Gap = ""
								node.Module.Content.Entries = append(node.Module.Content.Entries, bookdocx.Entry{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}})
							}
						}
						if !found {
							t.Fatal("entry target missing")
						}
						for _, options := range []ReaderOptions{current, legacy} {
							if stage.name == "raw" {
								err = validateFixedGuidance(changed, options)
								publicDoc := changed
								if options.Book1SourceContract == Book1SourceLegacyUnbound {
									publicDoc = bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: target, Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}}}}}}}}
								}
								var out bytes.Buffer
								renderErr := RenderReaderHTML(&out, publicDoc, options)
								if renderErr == nil || !strings.Contains(renderErr.Error(), "source cannot appear inside an entry") || out.Len() != 0 {
									t.Fatalf("entry source missed its public guard: %v", renderErr)
								}
							} else {
								err = ValidatePreparedFixedGuidance(changed, options)
							}
							if err == nil || !strings.Contains(err.Error(), "source cannot appear inside an entry") {
								t.Fatalf("entry source did not reach the intended guard: %v", err)
							}
						}
					})
				}
			}
		}
		module := suppressed
		module.Gap = ""
		module.Entries = append(module.Entries, bookdocx.Entry{ID: "entry", Blocks: []bookdocx.Block{fixedGuidanceExpected("B1-11")[0]}})
		request.Modules["B1-12"] = module
		const suppressedError = "module B1-12: suppressed module requires an omission reason and no content"
		rejected, err := bookdocx.ReadContent(context.Background(), request)
		if err == nil || err.Error() != suppressedError || !reflect.DeepEqual(rejected, bookdocx.ReaderDocument{}) {
			t.Fatalf("suppressed entry content missed its earlier content guard: %v", err)
		}
		result, err := RenderReader(context.Background(), request, current)
		if err == nil || err.Error() != "reader content: "+suppressedError || !fixedGuidanceNoResult(result) {
			t.Fatalf("suppressed entry content reached reader output: %v", err)
		}
		module.Suppressed = false
		request.Modules["B1-12"] = module
		result, err = RenderReader(context.Background(), request, current)
		if err == nil || !strings.Contains(err.Error(), "source cannot appear inside an entry") || !fixedGuidanceNoResult(result) {
			t.Fatalf("entry source reached reader output: %v", err)
		}
		afterRequest, err := json.Marshal(n.Books[0])
		if err != nil || !bytes.Equal(originalRequest, afterRequest) || !reflect.DeepEqual(n.Books[0].Modules["B1-12"], suppressed) {
			t.Fatalf("negative fixture changed the original suppressed request: %v", err)
		}
	}
}

func TestFixedGuidanceWholeSourceRemoval(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, removed := range []string{"B1-02", "B1-03", "B1-11", "B1-17", "all"} {
			if held && removed == "B1-17" {
				continue
			}
			t.Run(fmt.Sprintf("held=%t/remove=%s", held, removed), func(t *testing.T) {
				s, set := fixedGuidanceFixture(t)
				if held {
					s.LinkedSwallowingConcern = true
					set = fixedGuidanceHeldFixture(t, s, set)
				}
				n := NativeBindings(s, set)
				request := n.Books[0]
				options := fixedGuidanceReaderOptions(t, s, set, n)
				good, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateFixedGuidance(good, options); err != nil {
					t.Fatalf("positive control: %v", err)
				}
				var positive bytes.Buffer
				if err := RenderReaderHTML(&positive, good, options); err != nil || positive.Len() == 0 {
					t.Fatalf("public positive control: %v", err)
				}
				for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
					if removed != "all" && removed != code {
						continue
					}
					m := request.Modules[code]
					if m.Suppressed {
						continue
					}
					var kept []bookdocx.Block
					for _, block := range m.Blocks {
						if !strings.HasPrefix(block.Source, "fixed-guidance/") {
							kept = append(kept, block)
						}
					}
					if len(kept) == 0 {
						kept = []bookdocx.Block{nativeText("Source content removed for test.")}
					}
					m.Blocks = kept
					request.Modules[code] = m
				}
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatalf("test request must be structurally valid: %v", err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed guidance") || out.Len() != 0 {
					t.Fatalf("missing source missed its HTML guard: %v", err)
				}
				result, err := RenderReader(context.Background(), request, options)
				if err == nil || !strings.Contains(err.Error(), "fixed guidance") || !fixedGuidanceNoResult(result) {
					t.Fatalf("missing source missed its reader guard: %v", err)
				}
				if removed == "all" {
					options.Book1SourceContract = Book1SourceLegacyUnbound
					if err := validateFixedGuidance(doc, options); err != nil {
						t.Fatalf("removed fixed source under explicit legacy contract: %v", err)
					}
					out.Reset()
					older := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
					if err := RenderReaderHTML(&out, older, options); err != nil || out.Len() == 0 {
						t.Fatalf("explicit legacy compatibility failed: %v", err)
					}
				}
			})
		}
	}
}

func TestFixedGuidanceRejectsGenerationContextMismatch(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	n := NativeBindings(s, set)
	valid := fixedGuidanceReaderOptions(t, s, set, n)
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var positive bytes.Buffer
	if err := RenderReaderHTML(&positive, doc, valid); err != nil || positive.Len() == 0 {
		t.Fatalf("generation context positive control: %v", err)
	}
	heldBook := set.Book1
	heldBook.RecipeHold = &models.RecipeHold{Message: models.SwallowingReviewMessage}
	heldOptions := valid
	heldOptions.Book1 = &heldBook
	if err := validateFixedGuidance(doc, heldOptions); err == nil || !strings.Contains(err.Error(), "fixed guidance hold differs from generation context") {
		t.Fatalf("hold mismatch missed its source guard: %v", err)
	}
	for _, tc := range []struct {
		name    string
		options ReaderOptions
		want    string
	}{
		{"missing context", ReaderOptions{}, "reader output does not match its expected book and language"},
		{"language mismatch", ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "bn"}}, ExpectedBook: 1, ExpectedLanguage: "en"}, "reader Book 1 generation metadata does not match its expected language"},
		{"hold mismatch", heldOptions, "paired recipe reference outcome is inconsistent"},
		{"unknown contract", ReaderOptions{Book1: &set.Book1, ExpectedBook: 1, ExpectedLanguage: "en", Book1SourceContract: Book1SourceContract(255)}, "unknown Book 1 source contract"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, tc.options); err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatalf("generation context missed its HTML guard: %v", err)
			}
			result, err := RenderReader(context.Background(), n.Books[0], tc.options)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !fixedGuidanceNoResult(result) {
				t.Fatalf("generation context missed its reader guard: %v", err)
			}
		})
	}
	for _, field := range []string{"book", "language"} {
		t.Run("document "+field, func(t *testing.T) {
			spoofed := doc
			if field == "book" {
				spoofed.Book = 2
			} else {
				spoofed.Language = "bn"
			}
			options := valid
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, spoofed, options); err == nil || !strings.Contains(err.Error(), "reader output does not match its expected book and language") || out.Len() != 0 {
				t.Fatalf("spoofed document missed identity guard: %v", err)
			}
			request := n.Books[0]
			if field == "book" {
				request.Book = 2
			} else {
				request.Language = "bn"
			}
			result, err := RenderReader(context.Background(), request, options)
			if err == nil || !strings.Contains(err.Error(), "reader output does not match its expected book and language") || !fixedGuidanceNoResult(result) {
				t.Fatalf("spoofed request missed identity guard: %v", err)
			}
		})
	}
}

func TestFixedGuidanceSourceAndModelIsolation(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	set.Book1.Letter.Body = []string{"A separately recorded letter remains present."}
	before := nativeObjectHash([]any{fixedGuidanceSource, s, set})
	first, second := NativeBindings(s, set), NativeBindings(s, set)
	for _, b := range first.Books[0].Modules["B1-17"].Blocks {
		if b.Table != nil {
			b.Table.Rows[1][1] = "changed"
		}
	}
	if before != nativeObjectHash([]any{fixedGuidanceSource, s, set}) {
		t.Fatal("source or input aliases mutable blocks")
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		if !reflect.DeepEqual(fixedGuidanceParts(second.Books[0].Modules[code].Blocks), fixedGuidanceExpected(code)) {
			t.Fatal("separate binding mutated")
		}
	}
	for _, model := range []any{set.Book1, &set.Book1} {
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, model); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), set.Book1.Letter.Body[0]) {
			t.Fatal("recorded letter lost")
		}
	}
	if !reflect.DeepEqual(fixedGuidanceSource[319].Rows[3:6], [][]string{{"1 measuring cup", "240 ml"}, {"½ measuring cup", "120 ml"}, {"¼ measuring cup", "60 ml"}}) {
		t.Fatal("raw cup source changed")
	}
	for _, block := range fixedGuidanceExpected("B1-17") {
		if block.Table == nil || !strings.Contains(block.Source, "/D319/") {
			continue
		}
		want := [][]string{{"Measurement", "Approximate equivalent"}, {"1 teaspoon", "5 ml"}, {"1 tablespoon", "15 ml"}, {"1 small bowl (katori)", "Varies by size"}, {"1 glass", "Varies by capacity"}}
		if !reflect.DeepEqual(block.Table.Rows, want) {
			t.Fatal("household source table changed beyond withholding all three cup rows")
		}
	}
	if set.Book2.MealSections[0].Recipes[0].Ingredients[0].Quantity != "12.50 g" || set.Book2.MealSections[0].Recipes[0].Serving != "79.6 g" {
		t.Fatal("recipe amounts changed")
	}
	if before != nativeObjectHash([]any{fixedGuidanceSource, s, set}) {
		t.Fatal("legacy rendering mutated records")
	}
}

func TestFixedGuidanceLocaleAndLegacyTagControls(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		s, set := fixedGuidanceFixture(t)
		s.LanguageID = language
		set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
		set.Book2.MealSections = nil
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
		set.RecipeReferences = nil
		n := NativeBindings(s, set)
		for _, module := range n.Books[0].Modules {
			if len(fixedGuidanceParts(module.Blocks)) != 0 {
				t.Fatal("invented source translation")
			}
		}
		if !strings.Contains(strings.Join(n.Omissions[0], " "), "English source only") {
			t.Fatal("missing locale gap")
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		pair := n.PairedReferenceExpectation()
		if pair.State != "none_selected" || pair.Reason == "" || len(pair.References) != 0 {
			t.Fatalf("locale pair: %+v", pair)
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: language, PairedReferences: &pair}
		if err := validateFixedGuidance(doc, options); err == nil || !strings.Contains(err.Error(), "fixed Book 1 guidance is unavailable in the requested language") {
			t.Fatalf("locale source guard: %v", err)
		}
		var output bytes.Buffer
		if err := RenderReaderHTML(&output, doc, options); err == nil || !strings.Contains(err.Error(), "Book 1 oral care forms source is unavailable") || output.Len() != 0 {
			t.Fatalf("locale HTML preflight: %v", err)
		}
		result, err := RenderReader(context.Background(), n.Books[0], options)
		if err == nil || !strings.Contains(err.Error(), "Book 1 oral care forms source is unavailable") || !fixedGuidanceNoResult(result) {
			t.Fatalf("locale reader preflight: %v", err)
		}
		if _, err := parentLegacyFixedGuidance(set.Book1, language, true); err == nil || err.Error() != "fixed Book 1 guidance is unavailable in the requested language" {
			t.Fatalf("locale fixed-guidance legacy guard: %v", err)
		}
		output.Reset()
		if err := RenderHTML(&output, Kind1, set.Book1.Metadata, set.Book1); err == nil || err.Error() != "fixed observation source and its gap have no approved translation for "+language || output.Len() != 0 {
			t.Fatalf("locale legacy guard: %v", err)
		}
		legacy, err := parentLegacyFixedGuidance(set.Book1, language, false)
		if err != nil || !reflect.DeepEqual(legacy, set.Book1) {
			t.Fatal("explicit older legacy context changed its source-free model")
		}
	}
	s, set := fixedGuidanceFixture(t)
	_ = s
	for _, section := range []Section{{BlockID: "B1-FIXED-11"}, {BlockID: "unknown", TemplateID: fixedGuidanceTemplate}} {
		set.Book1.Sections = []Section{section}
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
			t.Fatal("untrusted legacy source tag accepted")
		}
	}
	for _, section := range []Section{{BlockID: "B1-FIXED-99", TemplateID: fixedGuidanceTemplate}, {BlockID: "B1-FIXED-17", TemplateID: fixedGuidanceTemplate, RecipeHold: &models.RecipeHold{Message: models.SwallowingReviewMessage}}} {
		if _, err := fixedGuidanceLegacyBlocks(section); err == nil {
			t.Fatal("unknown or held template bound")
		}
	}
}

func TestFixedGuidanceNativeProvenance(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	n := NativeBindings(s, set)
	for _, expected := range []string{"D238-241/T9", "D257-259/T11/T12", "T16 cup entries are withheld", "D329-331/T18"} {
		if !strings.Contains(strings.Join(n.Omissions[0], "\n"), expected) {
			t.Fatalf("source decision missing from operator omissions: %s", expected)
		}
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		for i, block := range n.Books[0].Modules[code].Blocks {
			if !strings.HasPrefix(block.Source, fixedGuidancePrefix) {
				continue
			}
			for _, cell := range nativeBlockCells([]bookdocx.Block{block}, nativeModulePath(1, code)) {
				path := strings.Replace(cell.Path, "/Blocks/0/", fmt.Sprintf("/Blocks/%d/", i), 1)
				owner := n.fallback.Bindings[path].Owner
				if strings.HasPrefix(block.Source, fixedGuidancePrefix+"display/") {
					if owner.Source != "presentation/book1-fixed-guidance" || owner.Revision != fixedGuidanceAssetSHA || owner.ArchiveSHA256 != "" || owner.MemberSHA256 != "" {
						t.Fatalf("display decision has incorrect source ownership at %s", path)
					}
				} else if owner.Source != "supplied-word/"+code || owner.ArchiveSHA256 != fixedGuidanceArchiveSHA || owner.MemberSHA256 != fixedGuidanceWordSHA {
					t.Fatalf("Word source ownership missing at %s", path)
				}
				if owner.EnglishSHA256 != nativeHash(*cell.Value) {
					t.Fatalf("source ownership missing at %s", path)
				}
			}
		}
	}
	data, err := json.Marshal(n.Books[0])
	if err != nil || !bytes.Contains(data, []byte(fixedGuidanceWordSHA)) {
		t.Fatal("source identity not serialized")
	}
}
