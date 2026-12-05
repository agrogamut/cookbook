package book

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func combinedCollectionCopy(t *testing.T, original bookdocx.ReaderDocument) bookdocx.ReaderDocument {
	t.Helper()
	copy := original
	copy.Nodes = combinedCopyDocument(t, original, true).Nodes
	copy.Omissions = append([]bookdocx.Omission(nil), original.Omissions...)
	copy.RecipeReferences = append([]bookdocx.RecipeReference(nil), original.RecipeReferences...)
	return copy
}

func combinedBook2PurposeControls(t *testing.T, prepared [2]ReaderResult, set Set, expected PairedReferenceExpectation, state string, nav navigationDocument) {
	t.Helper()
	original := *prepared[1].PreparedDocument
	before, _ := json.Marshal(original)
	defer func() {
		after, _ := json.Marshal(original)
		if !bytes.Equal(before, after) {
			t.Fatal("collection controls changed the original audit")
		}
		for _, result := range prepared {
			if err := validateReaderPreparation(result, set, expected); err != nil {
				t.Fatal(err)
			}
		}
	}()
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &expected}
	t.Run("missing_visible_signoff", func(t *testing.T) {
		doc := combinedCollectionCopy(t, original)
		found := false
		for _, node := range doc.Nodes {
			if module := node.Module; module != nil && module.Code == "B2-56" {
				found = true
				var blocks []bookdocx.Block
				for _, block := range module.Content.Blocks {
					if block.Role != "signoff-heading" && block.Role != "signoff-table" {
						blocks = append(blocks, block)
					}
				}
				module.Content.Blocks = blocks
			}
		}
		if !found {
			t.Fatal("positive fixture has no sign-off source")
		}
		if _, err := nativeNavigation(doc, options); err == nil || !strings.Contains(err.Error(), "no retained source") || !strings.Contains(err.Error(), "/t1/r10") {
			t.Fatalf("hidden provenance supplied missing visible roles: %v", err)
		}
	})
	if state != "none_selected" {
		return
	}
	parts, err := bookdocx.MasterContents(2, original.Language, original.Version)
	if err != nil {
		t.Fatal(err)
	}
	var sources []bookdocx.ContentsPart
	for _, part := range parts {
		if strings.HasSuffix(part.RowSlot, "/t1/r2") || strings.HasSuffix(part.RowSlot, "/t1/r10") {
			sources = append(sources, part)
			for _, doc := range []*bookdocx.ReaderDocument{prepared[1].RawDocument, prepared[1].PreparedDocument} {
				if allowed, err := doc.RecipeCollectionPurposeOmitted(part); err != nil || !allowed {
					t.Fatalf("raw/prepared collection authority missing: %v", err)
				}
			}
			found := false
			for _, entry := range nav.Contents {
				if entry.RowSlot != part.RowSlot {
					continue
				}
				found = true
				if entry.Purpose == "" || entry.Purpose == part.Purpose || entry.Purpose == models.SwallowingReviewMessage || len(entry.PurposeSlots) == 0 {
					t.Fatal("completed-empty purpose restored a promise or hold")
				}
				for _, slot := range entry.PurposeSlots {
					identity := slot == "B2-01.title" || slot == "B2-02.title" || slot == "B2-03.title"
					if strings.HasSuffix(part.RowSlot, "/r2") && !identity || strings.HasSuffix(part.RowSlot, "/r10") && !strings.HasPrefix(slot, "B2-56.output.blocks/") {
						t.Fatalf("purpose used a hidden or unrelated source: %s", slot)
					}
				}
			}
			if !found {
				t.Fatal("completed-empty contents row was removed")
			}
		}
	}
	if len(sources) != 2 {
		t.Fatal("collection source rows missing")
	}
	for _, change := range []string{"missing_context", "missing_expectation", "missing_runs", "incomplete_run", "selected_card", "selection_hold", "fallback_error", "book_hold", "available_outcome", "expected_reference"} {
		t.Run("selection_"+change, func(t *testing.T) {
			b1, b2, expectation := set.Book1, set.Book2, expected
			context := ReaderOptions{Book1: &b1, Book2: &b2, PairedReferences: &expectation}
			switch change {
			case "missing_context":
				context.Book2 = nil
			case "missing_expectation":
				context.PairedReferences = nil
			case "missing_runs":
				b2.SelectionRuns = nil
			case "incomplete_run":
				run := syntheticCompletedEmptyRun()
				run.Result.Steps = nil
				b2.SelectionRuns = []SelectionRun{run}
			case "selected_card":
				b2.MealSections = []MealSection{{Recipes: []RecipeCard{{RecipeID: "unexpected-card"}}}}
			case "selection_hold":
				b2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold"}}
			case "fallback_error":
				b2.FallbackAttempts = []FallbackAttempt{{State: "error"}}
			case "book_hold":
				_, held := navigationPreparationFixture(t, "held")
				b1.RecipeHold = held.Book1.RecipeHold
			case "available_outcome":
				expectation.State = "available"
			case "expected_reference":
				expectation.References = []bookdocx.RecipeReference{{Number: 1}}
			}
			if _, err := nativeNavigation(original, context); err == nil {
				t.Fatalf("accepted unproved completed-empty selection: %s", change)
			}
		})
	}
	for _, change := range []string{"lost_collection_proof", "restored_r2", "restored_r10", "missing_index", "duplicate_index", "wrong_owner", "visible_index", "lost_index_proof", "changed_notice", "unexpected_reference"} {
		t.Run("collection_"+change, func(t *testing.T) {
			doc := combinedCollectionCopy(t, original)
			var index int
			found := false
			for i, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B2-54" {
					index, found = i, true
				}
			}
			if !found || len(doc.Nodes[index].Module.Content.Blocks) == 0 {
				t.Fatal("empty ingredient index proof missing from fixture")
			}
			switch change {
			case "lost_collection_proof":
				doc = combinedCopyDocument(t, original, true)
				encoded, _ := json.Marshal(doc)
				if !bytes.Equal(before, encoded) {
					t.Fatal("private collection proof loss changed public bytes")
				}
			case "restored_r2", "restored_r10":
				part := sources[0]
				if change == "restored_r10" {
					part = sources[1]
				}
				*navigationTestPurposeCell(t, &doc, part.RowSlot) = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: part.Purpose}}}, SourceSlot: part.RowSlot + "/c3/p1"}}
			case "missing_index":
				doc.Nodes = append(doc.Nodes[:index], doc.Nodes[index+1:]...)
			case "duplicate_index":
				doc.Nodes = append(doc.Nodes, doc.Nodes[index])
			case "wrong_owner":
				doc.Nodes[index].Module.Code = "B2-53"
			case "visible_index":
				doc.Nodes[index].Module.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Unexpected visible index")}}
			case "lost_index_proof":
				doc.Nodes[index].Module.Content = combinedCopyDocument(t, original, false).Nodes[index].Module.Content
			case "changed_notice":
				doc.Nodes[index].Module.Content.Blocks[0].Paragraph.Runs[0].Text += " changed"
			case "unexpected_reference":
				doc.RecipeReferences = []bookdocx.RecipeReference{{Number: 1}}
			}
			if _, err := nativeNavigation(doc, options); err == nil {
				t.Fatalf("accepted changed collection authority: %s", change)
			}
		})
	}
	for _, change := range []string{"purpose", "row", "heading", "modules", "template"} {
		t.Run("collection_source_"+change, func(t *testing.T) {
			for _, source := range sources {
				doc, part := original, source
				switch change {
				case "purpose":
					part.Purpose += " changed"
				case "row":
					part.RowSlot += "-moved"
				case "heading":
					part.HeadingSlot += "-moved"
				case "modules":
					part.Modules = []string{"B2-56"}
				case "template":
					doc.TemplateSHA256 = strings.Repeat("0", 64)
				}
				if allowed, err := doc.RecipeCollectionPurposeOmitted(part); err == nil && allowed {
					t.Fatalf("changed source received collection authority: %s", change)
				}
			}
		})
	}
	for _, target := range []string{"raw", "prepared"} {
		t.Run("collection_seal_"+target, func(t *testing.T) {
			changed := prepared
			originalDoc := prepared[1].RawDocument
			if target == "prepared" {
				originalDoc = prepared[1].PreparedDocument
			}
			copy := combinedCopyDocument(t, *originalDoc, true)
			oldBytes, _ := json.Marshal(originalDoc)
			newBytes, _ := json.Marshal(copy)
			if !bytes.Equal(oldBytes, newBytes) {
				t.Fatal("collection seal control changed public bytes")
			}
			if target == "raw" {
				changed[1].RawDocument = &copy
			} else {
				changed[1].PreparedDocument = &copy
			}
			out, omissions, err := FinalizeReaderPair(context.Background(), set, changed, expected, aidraft.Disabled)
			if err == nil || !strings.Contains(err.Error(), "preparation") || !reflect.DeepEqual(out, [2]ReaderResult{}) || len(omissions) != 0 {
				t.Fatalf("private collection proof loss reached later finalization: %v", err)
			}
		})
	}
}
