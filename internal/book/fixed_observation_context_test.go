package book

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func observationCanonicalContext(t *testing.T, mode string) (profile.Stored, Set) {
	t.Helper()
	s, set := responsiveFixture(t)
	set.Book1.Sections = []Section{{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Recorded measurements", Growth: []GrowthRow{{MeasuredOn: "2026-11-20", WeightKg: "12.3", Interpretation: "Recorded observation only."}}}}
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	switch mode {
	case "ordinary":
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "No"}}
	case "recorded":
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	case "expired":
		onset, expiry := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}
	case "linked":
		s.LinkedSwallowingConcern = true
	default:
		t.Fatalf("unknown observation fixture mode %q", mode)
	}
	set = heldSet(s, set)
	if s.HasRecordedSwallowingConcern() {
		hold := set.Book2.RecipeHold
		set.Book2.SelectionRuns = []SelectionRun{selectionRun("", models.EngineResult{
			RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.",
			Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}},
		})}
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("canonical component fixture rejected before binding: %v", err)
	}
	return s, set
}

func TestObservationCanonicalBindingContext(t *testing.T) {
	for _, mode := range []string{"ordinary", "recorded", "expired", "linked"} {
		t.Run(mode, func(t *testing.T) {
			s, set := observationCanonicalContext(t, mode)
			before, _ := json.Marshal([]any{s, set})
			native := NativeBindings(s, set)
			bindingsBefore, _ := json.Marshal(native.Books)
			pair := native.PairedReferenceExpectation()
			wantState := "none_selected"
			if mode != "ordinary" {
				wantState = "held"
			}
			if pair.State != wantState || len(pair.References) != 0 || len(set.RecipeReferences) != 0 || len(set.Book2.MealSections) != 0 || len(set.Book2.FallbackAttempts) != 0 {
				t.Fatalf("canonical fixture pairing differs: %+v", pair)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
			for _, request := range native.Books {
				if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
					t.Fatalf("book%d lost the same pairing expectation: %v", request.Book, err)
				}
			}
			for _, code := range []string{"B1-09", "B1-39"} {
				if !reflect.DeepEqual(native.Books[0].Modules[code], expectedObservationModule(code, set.Book1)) {
					t.Fatalf("same native set lost trusted observation module %s", code)
				}
				owners := 0
				for _, binding := range native.fallback.Bindings {
					if binding.Owner.Source == "supplied-word/"+code {
						owners++
						if binding.Owner.ArchiveSHA256 != observationArchiveSHA || binding.Owner.MemberSHA256 != observationWordSHA {
							t.Fatalf("source ownership changed for%s", code)
						}
					}
				}
				if owners == 0 {
					t.Fatalf("same binding set has no source owner for%s", code)
				}
			}
			raw, err := bookdocx.ReadContent(context.Background(), native.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateObservationSource(raw, options); err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareParentReader(raw, options)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := PreparedObservationSourceFromRaw(raw, prepared, options)
			if err != nil || audit.Phase != "raw-and-prepared" || audit.Held != (mode != "ordinary") || !reflect.DeepEqual(audit.Effective, []string{"B1-09", "B1-39"}) {
				t.Fatalf("same binding source continuity: %+v, %v", audit, err)
			}
			var reader, legacy bytes.Buffer
			if err := RenderReaderHTML(&reader, raw, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			checkObservationHTML(t, reader.String())
			checkObservationHTML(t, legacy.String())
			after, _ := json.Marshal([]any{s, set})
			bindingsAfter, _ := json.Marshal(native.Books)
			if !bytes.Equal(before, after) || !bytes.Equal(bindingsBefore, bindingsAfter) {
				t.Fatal("source or paired model changed during rendering")
			}
		})
	}
}

func TestObservationCanonicalContextRejectsMissingHeldTelemetry(t *testing.T) {
	s, set := observationCanonicalContext(t, "linked")
	set.Book2.SelectionRuns = nil
	wantError := "book: held assembly has inconsistent selection or fallback telemetry"
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err == nil || err.Error() != wantError {
		t.Fatalf("missing held telemetry assembly guard: got %v, want %q", err, wantError)
	}
}

func TestObservationCanonicalContextRejectsUnavailablePair(t *testing.T) {
	s, set := observationCanonicalContext(t, "ordinary")
	set.Book2.SelectionRuns = nil
	if set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil {
		t.Fatal("unavailable pair fixture must be unheld")
	}
	native := NativeBindings(s, set)
	pair := native.PairedReferenceExpectation()
	if pair.State != "unavailable" || pair.Reason != "The recipe selection outcome is unavailable." {
		t.Fatalf("missing ordinary selection outcome became a trusted pair: %+v", pair)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	wantError := "paired recipe reference outcome is unavailable: " + pair.Reason
	if err := validatePairedReferences(native.Books[0].RecipeReferences, options); err == nil || err.Error() != wantError {
		t.Fatalf("missing telemetry pair guard: got %v, want %q", err, wantError)
	}
	raw, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, raw, options); err == nil || err.Error() != wantError || out.Len() != 0 {
		t.Fatalf("missing telemetry public guard: got %v and %d bytes, want %q and zero bytes", err, out.Len(), wantError)
	}
}
