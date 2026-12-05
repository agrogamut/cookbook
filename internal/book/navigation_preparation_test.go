package book

import (
	"context"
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

func navigationPreparationFixture(t *testing.T, state string) (profile.Stored, Set) {
	t.Helper()
	stored, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	stored.DateOfBirth = set.AsOf.AddDate(-3, 0, 0)
	set.Book1.Metadata.GenerationDate, set.Book2.Metadata.GenerationDate = set.AsOf, set.AsOf
	set.Book1.Child.DateOfBirth, set.Book2.Child.DateOfBirth = stored.DateOfBirth.Format("2006-01-02"), stored.DateOfBirth.Format("2006-01-02")
	switch state {
	case "available":
		card := set.Book2.MealSections[0].Recipes[0]
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	case "none_selected":
		set.Book2.MealSections, set.RecipeReferences = nil, nil
		set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	case "held":
		stored.LinkedSwallowingConcern = true
		set = fixedGuidanceHeldFixture(t, stored, set)
	default:
		t.Fatalf("unknown preparation fixture state %q", state)
	}
	set.Book1.SignoffCredits, set.Book2.SignoffCredits = signoffCredits(), signoffCredits()
	return stored, set
}

func navigationPrepareCurrentPair(t *testing.T, stored profile.Stored, set Set) ([2]ReaderResult, PairedReferenceExpectation) {
	t.Helper()
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatal(err)
	}
	native := NativeBindings(stored, set)
	if err := NativePhotos(&native, set); err != nil {
		t.Fatal(err)
	}
	if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
		t.Fatal(err)
	}
	expected := native.PairedReferenceExpectation()
	signoff, err := native.Book2SignoffExpectation(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	var prepared [2]ReaderResult
	for i, request := range native.Books {
		prepared[i], err = PrepareReader(context.Background(), request, ReaderOptions{
			Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: i + 1, ExpectedLanguage: "en",
			ExpectedChildID: &stored.ChildID, PairedReferences: &expected, Book2Signoff: signoff,
		})
		if err != nil {
			t.Fatalf("public Book %d preparation: %v", i+1, err)
		}
		if len(prepared[i].HTML) == 0 || prepared[i].RawDocument == nil || prepared[i].PreparedDocument == nil || len(prepared[i].PDF) != 0 || prepared[i].Navigation != nil {
			t.Fatalf("Book %d preparation lost source or produced final output", i+1)
		}
		if err := validateReaderPreparation(prepared[i], set, expected); err != nil {
			t.Fatalf("unchanged public Book %d preparation: %v", i+1, err)
		}
	}
	return prepared, expected
}

func TestNavigationPreparationPublicPairRejectsSwappedGenerations(t *testing.T) {
	for _, state := range []string{"available", "held", "none_selected"} {
		t.Run(state, func(t *testing.T) {
			stored, set := navigationPreparationFixture(t, state)
			prepared, expected := navigationPrepareCurrentPair(t, stored, set)
			if expected.State != state {
				t.Fatalf("preparation state %q, want %q", expected.State, state)
			}
			for _, change := range []string{"pdf_present", "audit_present", "seal_missing"} {
				for i := range prepared {
					t.Run(fmt.Sprintf("%s/book%d", change, i+1), func(t *testing.T) {
						changed := prepared
						switch change {
						case "pdf_present":
							changed[i].PDF = []byte("finalized-state control, not a rendered PDF")
						case "audit_present":
							changed[i].Navigation = &NavigationAudit{}
						case "seal_missing":
							changed[i].preparation = nil
						}
						out, omissions, err := FinalizeReaderPair(context.Background(), set, changed, expected, aidraft.Disabled)
						if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
							t.Fatalf("changed public preparation reached later finalization: %v", err)
						}
					})
				}
			}
			for _, change := range []string{"child", "generation"} {
				t.Run(change, func(t *testing.T) {
					otherStored, otherSet := navigationPreparationFixture(t, state)
					if change == "child" {
						otherStored.ChildID += "-other"
						otherSet.ChildID = otherStored.ChildID
					} else {
						otherSet.AsOf = otherSet.AsOf.Add(time.Hour)
						otherSet.Book1.Metadata.GenerationDate, otherSet.Book2.Metadata.GenerationDate = otherSet.AsOf, otherSet.AsOf
					}
					other, otherExpected := navigationPrepareCurrentPair(t, otherStored, otherSet)
					if !reflect.DeepEqual(expected, otherExpected) {
						t.Fatal("fixture changed recipe pointers instead of preparation identity")
					}
					for i := range prepared {
						t.Run(fmt.Sprintf("book%d", i+1), func(t *testing.T) {
							mixed := prepared
							mixed[i] = other[i]
							out, omissions, err := FinalizeReaderPair(context.Background(), set, mixed, expected, aidraft.Disabled)
							if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
								t.Fatalf("swapped public preparation reached later finalization: %v", err)
							}
						})
					}
				})
			}
		})
	}
}

func TestNavigationPreparationPublicStandaloneContexts(t *testing.T) {
	for _, scope := range []string{"no_child_id", "one_book", "one_book_with_child_id"} {
		t.Run(scope, func(t *testing.T) {
			state := "none_selected"
			if scope == "no_child_id" {
				state = "available"
			}
			stored, set := navigationPreparationFixture(t, state)
			native := NativeBindings(stored, set)
			if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
				t.Fatal(err)
			}
			expected := native.PairedReferenceExpectation()
			signoff, err := native.Book2SignoffExpectation(set.Book2)
			if err != nil {
				t.Fatal(err)
			}
			var prepared [2]ReaderResult
			for i, request := range native.Books {
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: i + 1, ExpectedLanguage: "en", PairedReferences: &expected, Book2Signoff: signoff}
				if scope != "no_child_id" {
					if i == 0 {
						options.Book2 = nil
					} else {
						options.Book1 = nil
					}
				}
				if scope == "one_book_with_child_id" {
					options.ExpectedChildID = &stored.ChildID
				}
				if i == 0 && options.Book2 == nil {
					rejected, err := PrepareReader(context.Background(), request, options)
					if err == nil || !strings.Contains(err.Error(), "Book 1 safety references require assembled safety context") || !reflect.DeepEqual(rejected, ReaderResult{}) {
						t.Fatalf("current Book 1 lost its existing safety-context boundary: %v", err)
					}
					options.Book2 = &set.Book2
				}
				prepared[i], err = PrepareReader(context.Background(), request, options)
				if err != nil {
					t.Fatalf("standalone Book %d preparation: %v", i+1, err)
				}
				result := prepared[i]
				if result.preparation == nil || result.preparation.hasChildID != (options.ExpectedChildID != nil) || len(result.HTML) == 0 || len(result.PDF) != 0 || result.Navigation != nil {
					t.Fatalf("standalone Book %d preparation changed its context or claimed final output", i+1)
				}
				nav, err := nativeNavigation(*result.PreparedDocument, options)
				if err != nil {
					t.Fatal(err)
				}
				nav, err = bindNativeNavigationPurposes(result.HTML, nav, *result.PreparedDocument)
				if err != nil {
					t.Fatal(err)
				}
				body, err := applyNavigationOccurrences(result.HTML, *result.PreparedDocument, false)
				if err != nil {
					t.Fatal(err)
				}
				body, err = applyNativeNavigationMode(body, nav, false)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Count(string(body), `<table class="reader-fixed reader-fixed-context reader-contents">`) != 1 {
					t.Fatal("final navigation contents table lost its layout binding")
				}
				if err := validateSingleNavigation(body, nav); err != nil {
					t.Fatalf("standalone Book %d local navigation: %v", i+1, err)
				}
			}
			out, omissions, err := FinalizeReaderPair(context.Background(), set, prepared, expected, aidraft.Disabled)
			if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
				t.Fatalf("standalone context accepted as a prepared pair: %v", err)
			}
		})
	}
}

func TestNavigationPreparationPublicInlineIdentity(t *testing.T) {
	stored, set := navigationPreparationFixture(t, "available")
	stored.ChildID, set.ChildID = "", ""
	prepared, expected := navigationPrepareCurrentPair(t, stored, set)
	for i, result := range prepared {
		if result.preparation == nil || !result.preparation.hasChildID || result.preparation.childID != "" {
			t.Fatalf("inline Book %d lost explicit empty identity", i+1)
		}
		if err := validateReaderPreparation(result, set, expected); err != nil {
			t.Fatalf("inline Book %d preparation: %v", i+1, err)
		}
	}
}

func TestNavigationPreparationRejectsChangedValidatedOutput(t *testing.T) {
	for _, change := range []string{"unchanged", "html", "raw", "prepared", "layout", "source_hash", "docx", "pdf", "unsealed", "unbound", "child", "date", "name", "model", "prescription", "parents", "logo", "planner", "pair", "care_snapshot", "care_binding", "care_seal", "mark"} {
		t.Run(change, func(t *testing.T) {
			_, set := pairReferenceFixture(t)
			expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
			set.Book1.Metadata.PrescriptionPhoto = &ChildPhoto{Caption: "Recorded caption"}
			set.Book1.Metadata.ParentsPhoto = &ChildPhoto{Caption: "Recorded caption"}
			set.Book1.Sections = []Section{{Planner: &plannerView{gap: "Recorded scope"}}}
			set.Book1.specialCare = &specialCareContext{snapshot: specialCareSnapshot{ChildID: set.ChildID}, seal: "source"}
			set.Book1.specialCareSeal = "source"
			set.Book2.MealSections[0].Recipes[0].Mark = &DishMark{SVG: "<svg></svg>"}
			raw := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", TemplateSHA256: "source"}}
			prepared := raw
			result := ReaderResult{Result: bookdocx.Result{Document: prepared.Document}, HTML: []byte("<p>Validated source text</p>"), RawDocument: &raw, PreparedDocument: &prepared, LayoutVersion: ReaderLayoutVersion, SourceDOCXSHA256: "source", SourceDOCXBytes: 1}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedChildID: &set.ChildID, PairedReferences: &expected}
			if change == "unbound" {
				options.Book1SourceContract = Book1SourceLegacyUnbound
			}
			var err error
			result, err = sealReaderPreparation(result, options)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "html":
				result.HTML[3] = 'X'
			case "raw":
				result.RawDocument.TemplateSHA256 = "other"
			case "prepared":
				result.PreparedDocument.TemplateSHA256 = "other"
			case "layout":
				result.LayoutVersion += "other"
			case "source_hash":
				result.SourceDOCXSHA256 = "other"
			case "docx":
				result.DOCX = []byte("changed source")
			case "pdf":
				result.PDF = []byte("already finalized")
			case "unsealed":
				result.preparation = nil
			case "child":
				set.ChildID += "other"
			case "date":
				set.AsOf = set.AsOf.AddDate(0, 0, 1)
				set.Book1.Metadata.GenerationDate, set.Book2.Metadata.GenerationDate = set.AsOf, set.AsOf
			case "name":
				set.Book1.Child.DisplayName += "other"
				set.Book2.Child.DisplayName = set.Book1.Child.DisplayName
			case "model":
				set.Book2.MealSections[0].Recipes[0].Title += "other"
			case "prescription":
				set.Book1.Metadata.PrescriptionPhoto.Caption += "other"
			case "parents":
				set.Book1.Metadata.ParentsPhoto.Caption += "other"
			case "logo":
				set.Book1.Metadata.Logo += "other"
			case "planner":
				set.Book1.Sections[0].Planner.gap += "other"
			case "pair":
				expected.References[0].SourceKey += "other"
			case "care_snapshot":
				set.Book1.specialCare.snapshot.ChildID += "other"
			case "care_binding":
				set.Book1.specialCare.seal += "other"
			case "care_seal":
				set.Book1.specialCareSeal += "other"
			case "mark":
				set.Book2.MealSections[0].Recipes[0].Mark.SVG += "changed"
			}
			err = validateReaderPreparation(result, set, expected)
			if (err == nil) != (change == "unchanged") {
				t.Fatalf("preparation mutation %s: %v", change, err)
			}
		})
	}
}

func TestNavigationPreparationRejectsEmptyPairIdentityChangesBeforePrinting(t *testing.T) {
	for _, state := range []string{"held", "none_selected"} {
		for _, change := range []string{"child", "generation", "unbound"} {
			t.Run(state+"/"+change, func(t *testing.T) {
				_, set := pairReferenceFixture(t)
				set.RecipeReferences, set.Book2.MealSections = nil, nil
				expected := PairedReferenceExpectation{State: state}
				options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedChildID: &set.ChildID, PairedReferences: &expected}
				if change == "unbound" {
					options.Book1SourceContract = Book1SourceLegacyUnbound
				}
				result, err := sealReaderPreparation(ReaderResult{HTML: []byte("<p>Scope</p>")}, options)
				if err != nil {
					t.Fatal(err)
				}
				switch change {
				case "child":
					set.ChildID += "different"
				case "generation":
					set.AsOf = set.AsOf.AddDate(0, 0, 1)
					set.Book1.Metadata.GenerationDate, set.Book2.Metadata.GenerationDate = set.AsOf, set.AsOf
				}
				printed, _, err := FinalizeReaderPair(context.Background(), set, [2]ReaderResult{result, result}, expected, aidraft.Disabled)
				if err == nil || !strings.Contains(err.Error(), "preparation") || len(printed[0].PDF)+len(printed[1].PDF) != 0 {
					t.Fatalf("changed preparation reached later finalization: %v", err)
				}
			})
		}
	}
}
