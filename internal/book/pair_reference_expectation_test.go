package book

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func syntheticCompletedEmptyRun() SelectionRun {
	return SelectionRun{State: "ran_with_zero_candidates", Result: models.EngineResult{Steps: []models.StepResult{{Step: 13, Name: "Recipe count target", Kind: "target", CandidatesIn: 0, CandidatesOut: 0}}}}
}

func TestPairedReferenceExpectationBindsGeneration(t *testing.T) {
	s, set := pairReferenceFixture(t)
	native := NativeBindings(s, set)
	expected := native.PairedReferenceExpectation()
	if expected.State != "available" || len(expected.References) != 1 {
		t.Fatalf("expected available reference, got %+v", expected)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &expected}
	if err := validatePairedReferences(native.Books[0].RecipeReferences, options); err != nil {
		t.Fatal(err)
	}
	copyOfExpected := native.PairedReferenceExpectation()
	copyOfExpected.References[0].Title = "changed"
	if native.PairedReferenceExpectation().References[0].Title == "changed" {
		t.Fatal("caller modified the native snapshot")
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	doc.RecipeReferences = nil
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
		t.Fatal("deleted references reached output")
	}
	request := native.Books[0]
	request.RecipeReferences = nil
	result, err := RenderReader(context.Background(), request, options)
	if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil {
		t.Fatal("deleted request references reached output")
	}
}

func TestPairedReferenceRejectsConflictingHoldTrace(t *testing.T) {
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	for _, run := range []SelectionRun{
		{Result: models.EngineResult{RecipeHold: hold}},
		{State: "selection_not_run_due_to_hold"},
		{Result: models.EngineResult{Steps: []models.StepResult{{Execution: "not_run_due_to_hold"}}}},
	} {
		s, set := pairReferenceFixture(t)
		set.Book2.SelectionRuns = []SelectionRun{run}
		before := set.Book2.SelectionRuns[0]
		if err := validateHeldAssembly(s, set.Book1, set.Book2); err == nil {
			t.Fatal("assembly accepted conflicting hold telemetry")
		}
		native := NativeBindings(s, set)
		got := native.PairedReferenceExpectation()
		if got.State != "unavailable" || got.Reason == "" || len(got.References) != 0 {
			t.Fatalf("binding accepted conflicting hold telemetry: %+v", got)
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &got}
		if err := validatePairedReferences(nil, options); err == nil {
			t.Fatal("conflicting hold telemetry reached output")
		}
		doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
			t.Fatal("conflicting hold telemetry reached HTML output")
		}
		result, err := RenderReader(context.Background(), native.Books[0], options)
		if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil {
			t.Fatal("conflicting hold telemetry reached reader output")
		}
		if !reflect.DeepEqual(set.Book2.SelectionRuns[0], before) {
			t.Fatal("hold telemetry was modified")
		}
	}
	s, set := pairReferenceFixture(t)
	set.Book2.FallbackAttempts = []FallbackAttempt{{State: "returned_record", RecipeID: "fallback"}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("ordinary fallback rejected: %v", err)
	}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "available" {
		t.Fatalf("ordinary fallback lost its available reference: %+v", got)
	}
}

func TestPairedReferenceOutcomeDistinguishesHoldAndUnknown(t *testing.T) {
	s, set := pairReferenceFixture(t)
	set.RecipeReferences = nil
	set.Book2.MealSections = nil
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" {
		t.Fatalf("missing execution telemetry reported %q", got.State)
	}
	set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold"}}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" {
		t.Fatalf("skipped telemetry reported %q", got.State)
	}
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_zero_candidates"}}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" {
		t.Fatalf("incomplete execution reported %q", got.State)
	}
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "none_selected" || got.Reason == "" {
		t.Fatalf("completed empty selection reported %+v", got)
	}
	completed := set.Book2.SelectionRuns[0]
	for _, execution := range []string{"not_run_due_to_hold", "unknown", "error"} {
		step := completed.Result.Steps[0]
		step.Execution = execution
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_zero_candidates", Result: models.EngineResult{Steps: []models.StepResult{step}}}}
		if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" {
			t.Fatalf("terminal execution %q reported %+v", execution, got)
		}
	}
	set.Book2.SelectionRuns = []SelectionRun{completed}
	for _, attempt := range []FallbackAttempt{{State: "returned_record", RecipeID: "synthetic"}, {State: "error"}, {State: "unknown"}} {
		set.Book2.FallbackAttempts = []FallbackAttempt{attempt}
		if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" || got.Reason == "" {
			t.Fatalf("fallback %q reported %+v", attempt.State, got)
		}
	}
	set.Book2.FallbackAttempts = []FallbackAttempt{{State: "no_match"}}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "none_selected" {
		t.Fatalf("empty fallback reported %+v", got)
	}
	set.Book2.FallbackAttempts = nil
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: "synthetic"}}, Steps: completed.Result.Steps}}}
	if got := NativeBindings(s, set).PairedReferenceExpectation(); got.State != "unavailable" || got.Reason == "" {
		t.Fatalf("selected candidates without cards reported %+v", got)
	}
	set.Book2.SelectionRuns = []SelectionRun{completed}
	s.LinkedSwallowingConcern = true
	held := heldSet(s, set)
	got := NativeBindings(s, held).PairedReferenceExpectation()
	if got.State != "held" || got.Reason != models.SwallowingReviewMessage || len(got.References) != 0 {
		t.Fatalf("held outcome reported %+v", got)
	}
	options := ReaderOptions{Book1: &held.Book1, Book2: &held.Book2, PairedReferences: &got}
	if err := validatePairedReferences(nil, options); err != nil {
		t.Fatal(err)
	}
	if err := validatePairedReferences([]bookdocx.RecipeReference{{Title: "unexpected"}}, options); err == nil {
		t.Fatal("held output accepted a reference")
	}
}

func TestPairedReferenceSourceGapFailsClosed(t *testing.T) {
	s, set := pairReferenceFixture(t)
	set.Book2.MealSections[0].Recipes[0].Source = ""
	set.RecipeReferences = nil
	got := NativeBindings(s, set).PairedReferenceExpectation()
	if got.State != "unavailable" || got.Reason == "" {
		t.Fatalf("missing source reported %+v", got)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &got}
	if err := validatePairedReferences(nil, options); err == nil {
		t.Fatal("unavailable reference source was accepted")
	}
	if err := validatePairedReferences(nil, ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
		t.Fatalf("explicit older material rejected: %v", err)
	}
}
