package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func auditSourceDocuments(t *testing.T, stored profile.Stored, set book.Set) (book.NativeSet, [2]*bookdocx.ReaderDocument, [2]*bookdocx.ReaderDocument, *book.PairedReferenceExpectation) {
	t.Helper()
	bindings := book.NativeBindings(stored, set)
	paired := bindings.PairedReferenceExpectation()
	var raws, prepared [2]*bookdocx.ReaderDocument
	for i, request := range bindings.Books {
		raw, err := bookdocx.ReadContent(context.Background(), request)
		if err != nil {
			t.Fatalf("read bound book %d: %v", i+1, err)
		}
		options := book.ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: i + 1, ExpectedLanguage: request.Language, PairedReferences: &paired}
		view, err := book.PrepareParentReader(raw, options)
		if err != nil {
			t.Fatalf("prepare bound book %d: %v", i+1, err)
		}
		raw.Document.DOCX = nil
		raws[i], prepared[i] = &raw, &view
	}
	return bindings, raws, prepared, &paired
}

func TestGenerationAuditPartialPairedSource(t *testing.T) {
	asOf := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	stored := profile.Stored{DisplayName: "Synthetic child", DateOfBirth: asOf.AddDate(0, -36, 0), LanguageID: "en"}
	id := book.RecipeIdentity{Source: "provider", RecipeID: "SYNTHETIC-001", Version: "fictional-version"}
	encoded, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256(encoded))
	card := book.RecipeCard{Source: id.Source, RecipeID: id.RecipeID, RecipeVersion: id.Version, Number: 1, Title: "Synthetic dish", MethodSteps: []string{"Synthetic method for a test."}}
	other := book.RecipeCard{Source: "provider", RecipeID: "SYNTHETIC-002", RecipeVersion: "fictional-version", Number: 2, Title: "Second synthetic dish"}
	pointer := bookdocx.RecipeReference{SourceKey: key, RecipeID: id.RecipeID, Number: 1, Title: card.Title, Meal: "Breakfast", Module: "B2-09", Entry: 0}
	set := book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{DisplayName: stored.DisplayName, AgeMonths: 36}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}, MealSections: []book.MealSection{{Title: "Breakfast", Recipes: []book.RecipeCard{card}}, {Title: "Unmapped meal", Recipes: []book.RecipeCard{other}}}}, RecipeReferences: []book.RecipePairReference{{Identity: id, Pointer: pointer}}}
	bindings, raw, prepared, paired := auditSourceDocuments(t, stored, set)
	if paired.State != "available" || paired.Reason == "" || !reflect.DeepEqual(paired.References, []bookdocx.RecipeReference{pointer}) {
		t.Fatalf("partial source outcome not retained: %+v", paired)
	}
	response := bookSetResponse{raw: raw, prepared: prepared, pairedReferences: paired, pdfs: [2][]byte{[]byte("fictional output one"), []byte("fictional output two")}}
	request := httptest.NewRequest("POST", "/api/books/generate.printed", nil)
	recordInlineBookInput(request, stored)
	audit, err := generationAudit(request, stored, profile.Stored{}, set, bindings, response)
	if err != nil {
		t.Fatal(err)
	}
	if audit.PairedReferences == nil || !reflect.DeepEqual(*audit.PairedReferences, *paired) || len(audit.Books[1].BindingEntries) != 1 || audit.Books[1].BindingEntries[0].SourceKey != key || audit.Books[1].BindingEntries[0].RecordID != id.RecipeID || len(audit.Books[1].RenderedEntries) != 1 || audit.Books[1].RenderedEntries[0].SourceKey != key || audit.Books[1].RenderedEntries[0].RecordID != id.RecipeID {
		t.Fatalf("observed entry or partial reference changed: %+v", audit.PairedReferences)
	}
}

func auditEmptySelection() []book.SelectionRun {
	return []book.SelectionRun{{State: "ran_with_zero_candidates", Result: models.EngineResult{Steps: []models.StepResult{{Step: 13, Name: "Recipe count target", Kind: "target", CandidatesOut: 0}}}}}
}

func withoutObservationSource(t *testing.T, source *bookdocx.ReaderDocument) *bookdocx.ReaderDocument {
	t.Helper()
	out := *source
	out.Nodes = append([]bookdocx.ReaderNode(nil), source.Nodes...)
	for i, node := range out.Nodes {
		if node.Module == nil || node.Module.Code != "B1-39" {
			continue
		}
		module := *node.Module
		module.Content.Blocks = nil
		removed := false
		for _, block := range node.Module.Content.Blocks {
			if strings.HasPrefix(block.Source, "supplied-word/observation/") {
				removed = true
				continue
			}
			module.Content.Blocks = append(module.Content.Blocks, block)
		}
		if !removed {
			t.Fatal("observation fixture lacks source blocks")
		}
		out.Nodes[i].Module = &module
		return &out
	}
	t.Fatal("observation fixture lacks B1-39")
	return nil
}

func TestGenerationAuditSourceObservations(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "held"}[held], func(t *testing.T) {
			asOf := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
			stored := profile.Stored{DisplayName: "Synthetic child", DateOfBirth: asOf.AddDate(0, -36, 0), LanguageID: "en", LinkedSwallowingConcern: held}
			set := book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{DisplayName: "Synthetic child", AgeMonths: 36}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}}
			if held {
				hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
				set.Book1.RecipeHold, set.Book2.RecipeHold = hold, hold
				set.Book2.SelectionRuns = []book.SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold}}}
			} else {
				set.Book2.SelectionRuns = auditEmptySelection()
			}
			bindings, raw, prepared, paired := auditSourceDocuments(t, stored, set)
			if paired.State != map[bool]string{false: "none_selected", true: "held"}[held] {
				t.Fatalf("unexpected same-generation pair outcome: %+v", paired)
			}
			response := bookSetResponse{raw: raw, prepared: prepared, pairedReferences: paired, pdfs: [2][]byte{[]byte("fictional output one"), []byte("fictional output two")}}
			request := httptest.NewRequest("POST", "/api/books/generate.printed", nil)
			recordInlineBookInput(request, stored)
			audit, err := generationAudit(request, stored, profile.Stored{}, set, bindings, response)
			if err != nil {
				t.Fatal(err)
			}
			if audit.ObservationSource == nil || audit.SleepSource == nil || audit.SafetySource == nil || audit.ToiletSelection == nil || audit.FoodRefusalSelection == nil || audit.FeedingFormsSource == nil || audit.PairedReferences.State != paired.State {
				t.Fatal("source audit or paired outcome missing")
			}
			if audit.ObservationSource.Phase != "raw-and-prepared" || audit.ObservationSource.Held != held || !reflect.DeepEqual(audit.ObservationSource.Expected, []string{"B1-09", "B1-39"}) || !reflect.DeepEqual(audit.ObservationSource.Effective, []string{"B1-09", "B1-39"}) {
				t.Fatalf("observation audit lost phase or source identity: %+v", audit.ObservationSource)
			}
			missing := response
			missing.raw[0] = nil
			if got, err := generationAudit(request, stored, profile.Stored{}, set, bindings, missing); err == nil || !reflect.DeepEqual(got, bookGenerationAudit{}) {
				t.Fatal("missing raw source produced a success audit")
			}
			drifted := *raw[0]
			drifted.Nodes = append([]bookdocx.ReaderNode(nil), raw[0].Nodes...)
			removed := false
			for i, node := range drifted.Nodes {
				if node.Module != nil && node.Module.Code == "B1-09" {
					drifted.Nodes = append(drifted.Nodes[:i], drifted.Nodes[i+1:]...)
					removed = true
					break
				}
			}
			if !removed {
				t.Fatal("fixed guidance fixture lacks B1-09")
			}
			drift := response
			drift.raw[0] = &drifted
			options := book.ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: paired}
			if _, err := book.PreparedObservationSourceFromRaw(drifted, *prepared[0], options); err == nil || !strings.Contains(err.Error(), "observation") {
				t.Fatalf("direct observation guard did not reject missing B1-09: %v", err)
			}
			if got, err := generationAudit(request, stored, profile.Stored{}, set, bindings, drift); err == nil || !strings.Contains(err.Error(), "observation source audit") || !reflect.DeepEqual(got, bookGenerationAudit{}) {
				t.Fatalf("missing raw B1-09 did not fail the observation audit: %v", err)
			}
			for _, phase := range []string{"raw", "prepared"} {
				lost := response
				if phase == "raw" {
					lost.raw[0] = withoutObservationSource(t, raw[0])
				} else {
					lost.prepared[0] = withoutObservationSource(t, prepared[0])
				}
				got, err := generationAudit(request, stored, profile.Stored{}, set, bindings, lost)
				if err == nil || !strings.Contains(err.Error(), "observation source audit") || !reflect.DeepEqual(got, bookGenerationAudit{}) {
					t.Fatalf("%s source loss did not fail the observation audit: %v", phase, err)
				}
			}
		})
	}
}
