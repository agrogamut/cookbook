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

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestHeldSetUsesOneAuthoritativeHold(t *testing.T) {
	for _, test := range []struct {
		name    string
		profile profile.Stored
		held    bool
	}{
		{"no concern", profile.Stored{}, false},
		{"recorded no", profile.Stored{Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "No"}}}, false},
		{"recorded yes", profile.Stored{Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}}, true},
		{"linked concern", profile.Stored{LinkedSwallowingConcern: true}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := Set{Book2: Book2{MealSections: []MealSection{{Title: "recorded selection"}}}}
			got := heldSet(test.profile, input)
			if (got.Book1.RecipeHold != nil) != test.held || (got.Book2.RecipeHold != nil) != test.held {
				t.Fatalf("book hold states disagree: book1=%v book2=%v", got.Book1.RecipeHold, got.Book2.RecipeHold)
			}
			if test.held && (len(got.Book2.MealSections) != 0 || got.Book1.RecipeHold.Message != models.SwallowingReviewMessage || got.Book2.RecipeHold.Message != models.SwallowingReviewMessage) {
				t.Fatal("held set retained a recipe selection or lost the hold notice")
			}
			if !test.held && len(got.Book2.MealSections) != 1 {
				t.Fatal("unheld set lost its recipe selection")
			}
			if !test.held && !reflect.DeepEqual(input, got) {
				t.Fatal("unheld normalization changed the assembled set")
			}
			if !reflect.DeepEqual(got, heldSet(test.profile, got)) {
				t.Fatal("hold normalization is not idempotent")
			}
		})
	}
}

func TestHeldAssemblyRejectsExecutedWork(t *testing.T) {
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	profileWithHold := profile.Stored{LinkedSwallowingConcern: true}
	skipped := SelectionRun{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}
	forged := skipped
	forged.Result.Steps = append([]models.StepResult(nil), skipped.Result.Steps...)
	forged.Result.Steps[0].Name = "unexpected"
	extraStep := skipped
	extraStep.Result.Steps = append(append([]models.StepResult(nil), skipped.Result.Steps...), models.StepResult{Execution: "ran"})
	for _, test := range []struct {
		name    string
		profile profile.Stored
		book1   Book1
		book2   Book2
		valid   bool
	}{
		{"ordinary", profile.Stored{}, Book1{}, Book2{}, true},
		{"unheld with held result", profile.Stored{}, Book1{}, Book2{SelectionRuns: []SelectionRun{{Result: models.EngineResult{RecipeHold: hold}}}, MealSections: []MealSection{{Recipes: []RecipeCard{{RecipeID: "selected"}}}}}, false},
		{"unheld with skipped selection", profile.Stored{}, Book1{}, Book2{SelectionRuns: []SelectionRun{{State: "selection_not_run_due_to_hold"}}, MealSections: []MealSection{{Recipes: []RecipeCard{{RecipeID: "selected"}}}}}, false},
		{"unheld with skipped step", profile.Stored{}, Book1{}, Book2{SelectionRuns: []SelectionRun{{Result: models.EngineResult{Steps: []models.StepResult{{Execution: "not_run_due_to_hold"}}}}}}, false},
		{"unheld with skipped fallback", profile.Stored{}, Book1{}, Book2{FallbackAttempts: []FallbackAttempt{{State: "not_run_due_to_hold"}}}, false},
		{"held skipped", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{skipped}}, true},
		{"missing hold", profileWithHold, Book1{}, Book2{}, false},
		{"missing telemetry", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold}, false},
		{"selection ran", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{{State: "ran_with_zero_candidates"}}}, false},
		{"false skipped marker", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold}}}}, false},
		{"forged step", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{forged}}, false},
		{"extra step", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{extraStep}}, false},
		{"fallback ran", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{skipped}, FallbackAttempts: []FallbackAttempt{{State: "no_match"}}}, false},
		{"stale recipe chapter", profileWithHold, Book1{RecipeHold: hold}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{skipped}, MealSections: []MealSection{{Title: "stale"}}}, false},
		{"stale recipe reference", profileWithHold, Book1{RecipeHold: hold, Sections: []Section{{BlockID: "B1-RECIPEINDEX-01"}}}, Book2{RecipeHold: hold, SelectionRuns: []SelectionRun{skipped}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateHeldAssembly(test.profile, test.book1, test.book2)
			if (err == nil) != test.valid {
				t.Fatalf("valid=%t err=%v", test.valid, err)
			}
		})
	}
}

func TestRecipeHoldRemovesStaleCardsAndBlankPlans(t *testing.T) {
	s := storedProfileAged(36)
	s.DisplayName = "Synthetic Hold Child"
	s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			profileForLanguage := s
			profileForLanguage.LanguageID = language
			set := Set{AsOf: time.Now(), Book1: Book1{Metadata: Metadata{Language: language}, Sections: []Section{
				{BlockID: "B1-WHYFIT-01", TemplateID: "B1-WHYFIT-01", Prose: []string{"STALE-WHY-FIT"}},
				{BlockID: "B1-RECIPEINDEX-01", TemplateID: "B1-RECIPEINDEX-01", Prose: []string{"STALE-INDEX"}},
				{BlockID: "B1-006", TemplateID: "B1-STAGE-01", Stage: &StagePage{Facet: "schedule", Current: &AgeStage{HygieneRule: "PRESERVED-SAFETY"}}},
			}}, Book2: Book2{Metadata: Metadata{Language: language}, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{RecipeID: "STALE-RECIPE", Title: "STALE-DISH"}}}}, SafetySOP: []SafetyGuideline{{SOPID: "SYN-SOP", Rule: "PRESERVED-SOP"}}}}
			set = heldContextTestProjection(t, profileForLanguage, set)
			if len(set.Book2.MealSections) != 0 || set.Book1.RecipeHold == nil {
				t.Fatal("held set retained recipe output")
			}
			n := NativeBindings(profileForLanguage, set)
			pair := n.PairedReferenceExpectation()
			if pair.State != "held" || pair.Reason != hold.Message || len(pair.References) != 0 {
				t.Fatalf("invalid held pair: %+v", pair)
			}
			if err := NativeIndices(context.Background(), nil, set, &n); err != nil {
				t.Fatal(err)
			}
			for _, req := range n.Books {
				if len(req.RecipeReferences) != 0 {
					t.Fatalf("book%d retained recipe references", req.Book)
				}
				raw, err := json.Marshal(req.Modules)
				if err != nil {
					t.Fatal(err)
				}
				for _, bad := range []string{"STALE-RECIPE", "STALE-DISH", "STALE-WHY-FIT", "STALE-INDEX"} {
					if bytes.Contains(raw, []byte(bad)) {
						t.Fatalf("book%d raw binding retained %q", req.Book, bad)
					}
				}
			}
			for _, req := range n.Books {
				content, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				var html bytes.Buffer
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: req.Book, ExpectedLanguage: language, PairedReferences: &pair}
				if err := validatePairedReferences(req.RecipeReferences, options); err != nil {
					t.Fatal(err)
				}
				err = RenderReaderHTML(&html, content, options)
				if req.Book == 1 && language != "en" {
					want := fmt.Sprintf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", language)
					if err == nil || err.Error() != want || html.Len() != 0 {
						t.Fatalf("book1 language guard did not reject before output: %v", err)
					}
					result, readerErr := RenderReader(context.Background(), req, options)
					if readerErr == nil || readerErr.Error() != want || !reflect.DeepEqual(result, ReaderResult{}) {
						t.Fatalf("book1 reader language guard did not reject before output: %v", readerErr)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				for _, bad := range []string{"STALE-RECIPE", "STALE-DISH", "STALE-WHY-FIT", "STALE-INDEX", "Dish (from Book 2)", "This week&#39;s plan"} {
					if strings.Contains(html.String(), bad) {
						t.Fatalf("book%d retained %q", req.Book, bad)
					}
				}
				if req.Book == 2 && language == "en" {
					for _, bad := range []string{"Explain why these recipes", "Organize recipes around", "Match recipes to approved", "Select beverages from", "Meal-time recipe collections", "Ingredient-based collections", "Nutrition-targeted collections", "Illness and special-condition collections", "Personalized beverage collection", "Recipe and beverage card standard", "Connect recipes to daily use"} {
						if strings.Contains(html.String(), bad) {
							t.Fatalf("held context retained %q", bad)
						}
					}
				}
				if !strings.Contains(html.String(), hold.Message) {
					t.Fatal("hold message missing")
				}
				if req.Book == 2 && !strings.Contains(html.String(), "PRESERVED-SOP") {
					t.Fatal("safety lost")
				}
			}
			for _, sec := range set.Book1.Sections {
				b, _ := json.Marshal(nativeSection(sec))
				if strings.Contains(string(b), "Dish (from Book 2)") {
					t.Fatal("empty recipe form retained")
				}
			}
		})
	}
}

func TestRecipeHoldStopsFallbackBeforeDependencies(t *testing.T) {
	cp := models.ChildProfile{AgeMonths: 240, RecordedSwallowingConcern: true}
	cards, note := topUpInvented(context.Background(), nil, aidraft.Disabled, cp, mealCategory{Target: 1}, "", models.EngineResult{}, []RecipeCard{{RecipeID: "STALE"}})
	if len(cards) != 0 || note != models.SwallowingReviewMessage {
		t.Fatalf("cards=%v note=%q", cards, note)
	}
	if _, err := inventCard(context.Background(), nil, aidraft.Disabled, cp, mealCategory{}, "", models.EngineResult{}, nil); err == nil {
		t.Fatal("fallback did not refuse")
	}
}

func TestRecipeHoldClearsBothNamedReferenceDirections(t *testing.T) {
	for _, cause := range []string{"raw_record", "book1", "book2", "native"} {
		t.Run(cause, func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			ordinary := NativeBindings(s, set)
			if len(ordinary.Books[0].RecipeReferences) != 1 || len(ordinary.Books[1].RecipeReferences) != 1 {
				t.Fatal("ordinary reference control did not bind")
			}
			switch cause {
			case "raw_record":
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			case "book1":
				set.Book1.RecipeHold = hold
			case "book2":
				set.Book2.RecipeHold = hold
			case "native":
				ordinary.recipeHold = hold
				bindRecipeReferences(&ordinary, set)
				if len(ordinary.Books[0].RecipeReferences)+len(ordinary.Books[1].RecipeReferences) != 0 {
					t.Fatal("native hold rebound stale references")
				}
				return
			}
			held := heldSet(s, set)
			if len(held.RecipeReferences) != 0 {
				t.Fatal("held set retained reference sidecar")
			}
			n := NativeBindings(s, held)
			for _, req := range n.Books {
				if len(req.RecipeReferences) != 0 {
					t.Fatal("held book retained named pointer")
				}
			}
		})
	}
}
