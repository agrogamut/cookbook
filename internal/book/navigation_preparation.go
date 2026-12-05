package book

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type readerPreparation struct {
	document, context [32]byte
	childID           string
	hasChildID        bool
	contract          Book1SourceContract
}

func readerPreparationHash(value any) ([32]byte, error) {
	hash := sha256.New()
	if err := json.NewEncoder(hash).Encode(value); err != nil {
		return [32]byte{}, fmt.Errorf("reader preparation snapshot: %w", err)
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

func readerPreparationDocument(result ReaderResult) ([32]byte, error) {
	var omissions [2][][32]byte
	var collections [2][32]byte
	for i, document := range []*bookdocx.ReaderDocument{result.RawDocument, result.PreparedDocument} {
		if document == nil {
			continue
		}
		var err error
		collections[i], err = document.RecipeCollectionOmissionDigest()
		if err != nil {
			return [32]byte{}, fmt.Errorf("reader preparation collection omission proof: %w", err)
		}
		for _, node := range document.Nodes {
			if module := node.Module; module != nil {
				digest, err := module.Content.DisplayOmissionDigest(module.Code)
				if err != nil {
					return [32]byte{}, fmt.Errorf("reader preparation omission proof: %w", err)
				}
				omissions[i] = append(omissions[i], digest)
			}
		}
	}
	return readerPreparationHash(struct {
		Result                  bookdocx.Result
		Raw, Prepared           *bookdocx.ReaderDocument
		HTML                    []byte
		Layout, SourceDOCXSHA256 string
		Availability            ReaderDOCXAvailability
		SourceDOCXBytes          int
		OmissionProofs           [2][][32]byte
		CollectionProofs         [2][32]byte
	}{result.Result, result.RawDocument, result.PreparedDocument, result.HTML, result.LayoutVersion, result.SourceDOCXSHA256, result.DOCXAvailability, result.SourceDOCXBytes, omissions, collections})
}

func readerPreparationContext(b1 *Book1, b2 *Book2, expected *PairedReferenceExpectation) ([32]byte, error) {
	// These presentation fields are deliberately excluded from the public model JSON.
	type hiddenMetadata struct {
		Logo                       string
		ParentsPhoto, Prescription *ChildPhoto
	}
	type plannerSnapshot struct {
		Present bool
		Blocks  []bookdocx.Block
		Gap     string
	}
	type careSnapshot struct {
		Snapshot          *specialCareSnapshot
		BindingSeal, Seal string
	}
	var hidden [2]hiddenMetadata
	var planners []plannerSnapshot
	var care careSnapshot
	var marks [][]string
	var fallbackSeals [][]*selectedRecipeSeal
	var fallbackDisplay [][]bool
	if b1 != nil {
		hidden[0] = hiddenMetadata{string(b1.Metadata.Logo), b1.Metadata.ParentsPhoto, b1.Metadata.PrescriptionPhoto}
		care.Seal = b1.specialCareSeal
		if b1.specialCare != nil {
			care.Snapshot, care.BindingSeal = &b1.specialCare.snapshot, b1.specialCare.seal
		}
		for _, section := range b1.Sections {
			entry := plannerSnapshot{}
			if section.Planner != nil {
				entry = plannerSnapshot{true, section.Planner.blocks, section.Planner.gap}
			}
			planners = append(planners, entry)
		}
	}
	if b2 != nil {
		hidden[1] = hiddenMetadata{string(b2.Metadata.Logo), b2.Metadata.ParentsPhoto, b2.Metadata.PrescriptionPhoto}
		for _, meal := range b2.MealSections {
			var entries []string
			var seals []*selectedRecipeSeal
			var display []bool
			for _, recipe := range meal.Recipes {
				markup := ""
				if recipe.Mark != nil {
					markup = string(recipe.Mark.SVG)
				}
				entries = append(entries, markup)
				seals = append(seals, recipe.selectedSnapshot)
				display = append(display, recipe.selectedDisplay)
			}
			marks = append(marks, entries)
			fallbackSeals = append(fallbackSeals, seals)
			fallbackDisplay = append(fallbackDisplay, display)
		}
	}
	return readerPreparationHash(struct {
		Book1           *Book1
		Book2           *Book2
		Expected        *PairedReferenceExpectation
		Hidden          [2]hiddenMetadata
		Planners        []plannerSnapshot
		Care            careSnapshot
		Marks           [][]string
		FallbackSeals   [][]*selectedRecipeSeal
		FallbackDisplay [][]bool
		Book2Display    bool
	}{b1, b2, expected, hidden, planners, care, marks, fallbackSeals, fallbackDisplay, b2 != nil && b2.selectedDisplay})
}

func sealReaderPreparation(result ReaderResult, options ReaderOptions) (ReaderResult, error) {
	proof := &readerPreparation{contract: options.Book1SourceContract}
	var err error
	proof.document, err = readerPreparationDocument(result)
	if err != nil {
		return ReaderResult{}, err
	}
	proof.context, err = readerPreparationContext(options.Book1, options.Book2, options.PairedReferences)
	if err != nil {
		return ReaderResult{}, err
	}
	if options.ExpectedChildID != nil {
		proof.childID, proof.hasChildID = *options.ExpectedChildID, true
	}
	result.preparation = proof
	return result, nil
}

func validateReaderPreparation(result ReaderResult, set Set, expected PairedReferenceExpectation) error {
	proof := result.preparation
	if proof == nil || proof.contract != Book1SourceCurrent || !proof.hasChildID || proof.childID != set.ChildID || result.Navigation != nil || len(result.PDF) != 0 {
		return fmt.Errorf("navigation requires unchanged current-source preparation for this child")
	}
	document, err := readerPreparationDocument(result)
	if err != nil {
		return err
	}
	context, err := readerPreparationContext(&set.Book1, &set.Book2, &expected)
	if err != nil {
		return err
	}
	if document != proof.document || context != proof.context {
		return fmt.Errorf("navigation preparation or generation context changed after validation")
	}
	return nil
}
