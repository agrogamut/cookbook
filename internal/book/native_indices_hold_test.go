package book

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func heldIndicesFixture(t *testing.T, condition *profile.ClinicalCondition, linked bool) (profile.Stored, Set, NativeSet) {
	t.Helper()
	s, set := fixedGuidanceFixture(t)
	s.LinkedSwallowingConcern = linked
	if condition != nil {
		s.Conditions = []profile.ClinicalCondition{*condition}
	}
	set = heldSet(s, set)
	hold := set.Book1.RecipeHold
	set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{
		RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.",
		Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}},
	}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture held assembly: %v", err)
	}
	return s, set, NativeBindings(s, set)
}

func TestNativeIndicesPreservesHeldFixedGuidance(t *testing.T) {
	onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
	for _, tc := range []struct {
		name      string
		condition *profile.ClinicalCondition
		linked    bool
	}{
		{"recorded", &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}, false},
		{"expired", &profile.ClinicalCondition{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}, false},
		{"linked", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, set, n := heldIndicesFixture(t, tc.condition, tc.linked)
			original := n.Books[0].Modules["B1-03"]
			owners := make(map[string]nativeFallbackBinding)
			for path, binding := range n.fallback.Bindings {
				if strings.HasPrefix(path, nativeModulePath(1, "B1-03")+"/Blocks/") {
					owners[path] = binding
				}
			}
			if len(fixedGuidanceParts(original.Blocks)) == 0 || len(owners) == 0 {
				t.Fatal("fixture lacks fixed guidance or its owners")
			}
			for i := range n.Books {
				n.Books[i].RecipeReferences = []bookdocx.RecipeReference{{RecipeID: "STALE-RECIPE"}}
			}
			n.Books[0].Modules["B1-17"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("STALE-PLAN")}}
			n.Books[1].Modules["B2-09"] = bookdocx.Module{Entries: []bookdocx.Entry{{ID: "STALE-RECIPE"}}}
			for i := 0; i < 2; i++ {
				if err := NativeIndices(context.Background(), nil, set, &n); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(original, n.Books[0].Modules["B1-03"]) {
					t.Fatal("held guidance changed")
				}
				for path, owner := range owners {
					if !reflect.DeepEqual(n.fallback.Bindings[path], owner) {
						t.Fatalf("guidance ownership changed at %s", path)
					}
				}
				if len(n.Books[0].RecipeReferences)+len(n.Books[1].RecipeReferences) != 0 || !n.Books[0].Modules["B1-17"].Suppressed || !n.Books[1].Modules["B2-09"].Suppressed {
					t.Fatal("held cleanup retained a plan, recipe or reference")
				}
			}
			pair := n.PairedReferenceExpectation()
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			var native, legacy bytes.Buffer
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
			if err := RenderReaderHTML(&native, doc, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{native.String(), legacy.String()} {
				if !strings.Contains(output, models.SwallowingReviewMessage) || !strings.Contains(fixedGuidanceText(t, output), strings.Join(strings.Fields(fixedGuidanceSource[15].Text), " ")) || strings.Contains(output, "STALE-RECIPE") || strings.Contains(output, "STALE-PLAN") {
					t.Fatal("held output lost guidance or retained stale content")
				}
			}
		})
	}
}

func TestNativeIndicesRejectsHeldGuidanceDrift(t *testing.T) {
	for _, change := range []string{"missing module", "missing block", "altered", "duplicate", "misplaced entry", "misplaced entry ID", "misplaced entry source", "misplaced suppressed module", "ownership", "hold ownership", "extra ownership"} {
		t.Run(change, func(t *testing.T) {
			_, set, n := heldIndicesFixture(t, nil, true)
			module := n.Books[0].Modules["B1-03"]
			switch change {
			case "missing module":
				delete(n.Books[0].Modules, "B1-03")
			case "missing block":
				module.Blocks = module.Blocks[:len(module.Blocks)-1]
				n.Books[0].Modules["B1-03"] = module
			case "altered":
				module.Blocks[1].Source += "/changed"
				n.Books[0].Modules["B1-03"] = module
			case "duplicate":
				module.Blocks = append(module.Blocks, module.Blocks[1])
				n.Books[0].Modules["B1-03"] = module
			case "misplaced entry":
				module.Entries = []bookdocx.Entry{{Blocks: []bookdocx.Block{module.Blocks[1]}}}
				n.Books[0].Modules["B1-03"] = module
			case "misplaced entry ID":
				n.Books[1].Modules["B2-09"] = bookdocx.Module{Entries: []bookdocx.Entry{{ID: fixedGuidancePrefix + "D15"}}}
			case "misplaced entry source":
				n.Books[1].Modules["B2-09"] = bookdocx.Module{Entries: []bookdocx.Entry{{SourceKey: fixedGuidancePrefix + "D15"}}}
			case "misplaced suppressed module":
				n.Books[0].Modules["B1-17"] = bookdocx.Module{Blocks: []bookdocx.Block{module.Blocks[1]}}
			case "ownership":
				for path := range n.fallback.Bindings {
					if strings.HasPrefix(path, nativeModulePath(1, "B1-03")+"/Blocks/1/") {
						delete(n.fallback.Bindings, path)
						break
					}
				}
			case "hold ownership":
				path := nativeModulePath(1, "B1-03") + "/Blocks/0/Paragraph/Runs/0/Text"
				binding := n.fallback.Bindings[path]
				binding.Owner.Source = "unexpected"
				n.fallback.Bindings[path] = binding
			case "extra ownership":
				n.fallback.Bindings[nativeModulePath(1, "B1-03")+"/Entries/0/Blocks/0/Paragraph/Runs/0/Text"] = nativeFallbackBinding{Owner: nativeFallbackOwner{Source: "stale-recipe"}}
			}
			before := nativeObjectHash(n.Books)
			if err := NativeIndices(context.Background(), nil, set, &n); err == nil || !strings.Contains(err.Error(), "fixed guidance") {
				t.Fatalf("wanted fixed guidance rejection, got %v", err)
			}
			if before != nativeObjectHash(n.Books) {
				t.Fatal("rejected source was modified")
			}
		})
	}
}

type nativeIndexEmptyRows struct {
	pgx.Rows
	closed bool
}

func (rows *nativeIndexEmptyRows) Next() bool { return false }
func (rows *nativeIndexEmptyRows) Close()     { rows.closed = true }
func (rows *nativeIndexEmptyRows) Err() error { return nil }

type nativeIndexEmptyQuery struct {
	called bool
	rows   nativeIndexEmptyRows
}

func (q *nativeIndexEmptyQuery) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	q.called = true
	return &q.rows, nil
}

func TestNativeIndicesOrdinaryBindingControl(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	completed := syntheticCompletedEmptyRun()
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: set.Book2.MealSections[0].Recipes[0].RecipeID}}, Steps: completed.Result.Steps}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatal(err)
	}
	n := NativeBindings(s, set)
	if n.recipeHold != nil || n.PairedReferenceExpectation().State != "available" || len(n.Books[0].RecipeReferences) == 0 || len(fixedGuidanceParts(n.Books[0].Modules["B1-03"].Blocks)) == 0 {
		t.Fatal("ordinary binding lost its references or guidance")
	}
	before, pair := nativeObjectHash(n.Books), n.PairedReferenceExpectation()
	query := &nativeIndexEmptyQuery{}
	if err := NativeIndices(context.Background(), query, set, &n); err != nil {
		t.Fatal(err)
	}
	if !query.called || !query.rows.closed || before != nativeObjectHash(n.Books) || !reflect.DeepEqual(pair, n.PairedReferenceExpectation()) {
		t.Fatal("ordinary indices did not execute without changing the existing binding")
	}
}

func TestNativeIndicesHeldReaderRejectsAlteredGuidance(t *testing.T) {
	_, set, n := heldIndicesFixture(t, nil, true)
	if err := NativeIndices(context.Background(), nil, set, &n); err != nil {
		t.Fatal(err)
	}
	module := n.Books[0].Modules["B1-03"]
	module.Blocks = module.Blocks[:len(module.Blocks)-1]
	n.Books[0].Modules["B1-03"] = module
	pair := n.PairedReferenceExpectation()
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err == nil || !strings.Contains(err.Error(), "fixed guidance") || out.Len() != 0 {
		t.Fatalf("HTML reader did not reject altered guidance before output: %v", err)
	}
	result, err := RenderReader(context.Background(), n.Books[0], options)
	if err == nil || !strings.Contains(err.Error(), "fixed guidance") || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.RawDocument != nil || result.PreparedDocument != nil || result.LayoutVersion != "" {
		t.Fatalf("reader did not reject altered guidance before output: %v", err)
	}
}

func TestNativeIndicesHeldReaderPDF(t *testing.T) {
	if os.Getenv("BOOK_HELD_INDICES_PDF") != "1" {
		t.Skip("set BOOK_HELD_INDICES_PDF=1 in the admitted renderer window")
	}
	_, set, n := heldIndicesFixture(t, nil, true)
	if err := NativeIndices(context.Background(), nil, set, &n); err != nil {
		t.Fatal(err)
	}
	pair := n.PairedReferenceExpectation()
	result, err := RenderReader(context.Background(), n.Books[0], ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair})
	if err != nil || len(result.PDF) == 0 || len(result.HTML) == 0 {
		t.Fatalf("held reader output unavailable: %v", err)
	}
	if !strings.Contains(string(result.HTML), models.SwallowingReviewMessage) || !strings.Contains(fixedGuidanceText(t, string(result.HTML)), strings.Join(strings.Fields(fixedGuidanceSource[15].Text), " ")) {
		t.Fatal("held reader lost guidance or hold notice")
	}
}
