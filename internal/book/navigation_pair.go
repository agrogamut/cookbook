package book

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/madamgy/recipie/internal/aidraft"
)

func freezeNavigationPair(set Set, documents [2][]byte, manifests *[2]navigationDocument, expected PairedReferenceExpectation) error {
	if err := validateFallbackBook(set.Book2, &set.ChildID, false); err != nil {
		return err
	}
	meta := [2]Metadata{set.Book1.Metadata, set.Book2.Metadata}
	if set.AsOf.IsZero() || !meta[0].GenerationDate.Equal(set.AsOf) || !meta[1].GenerationDate.Equal(set.AsOf) || meta[0].Language != meta[1].Language || meta[0].Language == "" {
		return fmt.Errorf("navigation generation identity is inconsistent")
	}
	if set.Book1.Child.DisplayName != set.Book2.Child.DisplayName || set.Book1.Child.DateOfBirth != set.Book2.Child.DateOfBirth || set.Book1.Child.AgeMonths != set.Book2.Child.AgeMonths {
		return fmt.Errorf("navigation child identity is inconsistent")
	}
	selected, err := completeNavigationReferences(set.Book2)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(selected, set.RecipeReferences) {
		return fmt.Errorf("navigation selected recipe snapshot changed")
	}
	switch expected.State {
	case "available":
		if meta[0].Language != "en" || hasHeldSelectionTrace(set.Book2) || len(selected) != len(expected.References) {
			return fmt.Errorf("navigation selected recipe outcome is inconsistent")
		}
		for i, ref := range selected {
			if ref.Pointer != expected.References[i] {
				return fmt.Errorf("navigation selected occurrence changed")
			}
		}
	case "none_selected":
		if empty, reason := completedEmptyRecipeSelection(set.Book2); !empty {
			return fmt.Errorf("navigation empty selection is unproved: %s", reason)
		}
	case "held":
		if set.Book1.RecipeHold == nil || set.Book2.RecipeHold == nil || !reflect.DeepEqual(set.Book1.RecipeHold, set.Book2.RecipeHold) || expected.Reason != set.Book1.RecipeHold.Message || len(set.RecipeReferences) != 0 {
			return fmt.Errorf("navigation held selection is inconsistent")
		}
		for _, section := range set.Book2.MealSections {
			if len(section.Recipes) != 0 {
				return fmt.Errorf("navigation held selection contains recipes")
			}
		}
	}
	var hashes [2][32]byte
	var digests [2]string
	for i := range manifests {
		m := &manifests[i]
		if m.Book != i+1 || m.PairKey != "" || len(documents[i]) == 0 {
			return fmt.Errorf("navigation document generation is inconsistent")
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &expected}
		if err := validatePairedReferences(m.References, options); err != nil {
			return err
		}
		m.CrossBookPages = true
		hashes[i], digests[i] = sha256.Sum256(documents[i]), m.digest()
	}
	frozen, err := json.Marshal(struct {
		ChildID     string
		Generation  string
		Language    string
		References  []RecipePairReference
		Expectation PairedReferenceExpectation
		Documents   [2][32]byte
		Manifests   [2]string
	}{set.ChildID, set.AsOf.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), meta[0].Language, set.RecipeReferences, expected, hashes, digests})
	if err != nil {
		return fmt.Errorf("navigation generation snapshot: %w", err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256(frozen))
	manifests[0].PairKey, manifests[1].PairKey = key, key
	return nil
}

// FinalizeReaderPair measures and verifies the two prepared books from one assembly.
func FinalizeReaderPair(ctx context.Context, set Set, prepared [2]ReaderResult, expected PairedReferenceExpectation, drafter aidraft.Drafter) ([2]ReaderResult, []string, error) {
	fail := func(err error) ([2]ReaderResult, []string, error) { return [2]ReaderResult{}, nil, err }
	for _, result := range prepared {
		if err := validateReaderPreparation(result, set, expected); err != nil {
			return fail(err)
		}
	}
	var documents [2][]byte
	var manifests [2]navigationDocument
	var metadata [2]Metadata
	var footers [2]string
	languages := [2]string{set.Book1.Metadata.Language, set.Book2.Metadata.Language}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &expected}
	for i, result := range prepared {
		if result.PreparedDocument == nil || result.RawDocument == nil || result.Book != i+1 || result.PreparedDocument.Book != i+1 || result.RawDocument.Book != i+1 || result.Language != languages[i] || result.PreparedDocument.Language != result.Language || result.RawDocument.Language != result.Language || result.TemplateSHA256 != result.PreparedDocument.TemplateSHA256 || result.TemplateSHA256 != result.RawDocument.TemplateSHA256 || !slices.Equal(result.PreparedDocument.RecipeReferences, expected.References) || !slices.Equal(result.RawDocument.RecipeReferences, expected.References) {
			return fail(fmt.Errorf("navigation requires both validated prepared books"))
		}
		var err error
		manifests[i], err = nativeNavigation(*result.PreparedDocument, options)
		if err != nil {
			return fail(err)
		}
		manifests[i], err = bindNativeNavigationPurposes(result.HTML, manifests[i], *result.PreparedDocument, options)
		if err != nil {
			return fail(err)
		}
		documents[i], err = applyNavigationOccurrences(result.HTML, *result.PreparedDocument, true, options)
		if err != nil {
			return fail(err)
		}
		documents[i], err = applyNativeNavigation(documents[i], manifests[i])
		if err != nil {
			return fail(err)
		}
		metadata[i], err = readerMetadata(i+1, result.Language, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
		if err != nil {
			return fail(err)
		}
		footers[i], err = readerFooter(metadata[i])
		if err != nil {
			return fail(err)
		}
	}
	var omissions []string
	var err error
	var prescription *ChildPhoto
	if set.Book1.Metadata.PrescriptionPhoto != nil {
		prescription, err = ParsePhoto(string(set.Book1.Metadata.PrescriptionPhoto.DataURI), set.Book1.Metadata.PrescriptionPhoto.Caption)
		if err != nil || prescription == nil {
			return fail(fmt.Errorf("navigation prescription upload is unavailable: %v", err))
		}
		documents[0], manifests[0], omissions, err = appendNavigationPrescription(ctx, documents[0], manifests[0], set.Book1, drafter)
		if err != nil {
			return fail(err)
		}
	}
	if err := freezeNavigationPair(set, documents, &manifests, expected); err != nil {
		return fail(err)
	}
	labels, err := newParentLabels(ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
	if err != nil {
		return fail(err)
	}
	validate := func(i int, body []byte) error {
		if i == 0 && prescription != nil {
			return validateNavigationPrescriptionHTML(body, labels, prescription)
		}
		return validateParentHTML(body, labels)
	}
	for i, document := range documents {
		if err := validate(i, document); err != nil {
			return fail(err)
		}
	}
	browser, err := sharedBrowser()
	if err != nil {
		return fail(err)
	}
	pdfs, audit, err := printNavigationPair(ctx, documents, manifests, func(ctx context.Context, i int, body []byte) ([]byte, error) {
		if err := validate(i, body); err != nil {
			return nil, err
		}
		return printIn(ctx, browser, body, metadata[i], footers[i])
	}, measureNavigationPDF)
	if err != nil {
		return fail(err)
	}
	for i := range prepared {
		prepared[i].HTML, err = fillNavigationPages(documents[i], [2]navigationPages{audit[0].Pages, audit[1].Pages}, false)
		if err != nil {
			return fail(err)
		}
		prepared[i].PDF, prepared[i].Navigation = pdfs[i], &audit[i]
	}
	return prepared, omissions, nil
}
