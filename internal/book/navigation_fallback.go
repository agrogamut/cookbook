package book

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type SelectedRecipeSnapshot struct {
	Formula          string `json:"formula"`
	ContentSHA256    string `json:"content_sha256"`
	OriginSHA256     string `json:"origin_sha256"`
	GenerationSHA256 string `json:"generation_sha256"`
	ImportContext    string `json:"import_context"`
}

type selectedRecipeSeal struct {
	Source, OriginSHA256, ProfileSHA256, CardSHA256, DisplaySHA256 string
	ChildID, ChildSHA256, DisplayChildSHA256, Language             string
	Generation                                                     time.Time
	Number                                                         int
	ContextSHA256, SealSHA256                                      string
}

func selectedSnapshotHash(value any) (string, error) {
	digest, err := readerPreparationHash(value)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest), nil
}

func selectedCardHash(card RecipeCard) (string, error) {
	// Number is bound separately so repeated selections retain their source identity.
	card.Number = 0
	mark := ""
	if card.Mark != nil {
		mark = string(card.Mark.SVG)
	}
	return selectedSnapshotHash(struct {
		Card RecipeCard
		Mark string
	}{card, mark})
}

func selectedSealHash(seal selectedRecipeSeal) (string, error) {
	seal.SealSHA256 = ""
	return selectedSnapshotHash(seal)
}

func selectedSealValid(seal *selectedRecipeSeal) bool {
	if seal == nil {
		return false
	}
	digest, err := selectedSealHash(*seal)
	return err == nil && digest == seal.SealSHA256
}

func sealFallbackOrigin(card RecipeCard, origin, profile any) (RecipeCard, error) {
	if card.selectedSnapshot != nil || card.Source != fallbackRecipeSource || card.RecipeID == "" || card.RecipeVersion == "" || card.Number != 0 || card.SourceRevision != nil || card.SourceCandidateID != "" {
		return RecipeCard{}, fmt.Errorf("fallback origin is incomplete or already bound")
	}
	seal := &selectedRecipeSeal{Source: card.Source}
	var err error
	seal.OriginSHA256, err = selectedSnapshotHash(origin)
	if err != nil {
		return RecipeCard{}, err
	}
	seal.ProfileSHA256, err = selectedSnapshotHash(profile)
	if err != nil {
		return RecipeCard{}, err
	}
	seal.CardSHA256, err = selectedCardHash(card)
	if err != nil {
		return RecipeCard{}, err
	}
	seal.SealSHA256, err = selectedSealHash(*seal)
	if err != nil {
		return RecipeCard{}, err
	}
	card.selectedSnapshot = seal
	return card, nil
}

func fallbackDisplayCard(card RecipeCard, language string) RecipeCard {
	card.SelectionReasons = slices.Clone(card.SelectionReasons)
	for i, reason := range card.SelectionReasons {
		if strings.HasPrefix(reason, "Nutrition target ") {
			card.SelectionReasons[i] = parentTargetMarkerText(reason)
		}
	}
	if language == "en" {
		card.Ingredients = slices.Clone(card.Ingredients)
		for i := range card.Ingredients {
			card.Ingredients[i].Bengali = ""
		}
	}
	return card
}

func bindFallbackSelections(book *Book2, childID string) error {
	meals := slices.Clone(book.MealSections)
	for mi := range meals {
		meals[mi].Recipes = slices.Clone(meals[mi].Recipes)
		for ri := range meals[mi].Recipes {
			card := &meals[mi].Recipes[ri]
			origin := card.selectedSnapshot
			if origin == nil {
				if card.Source == fallbackRecipeSource {
					return fmt.Errorf("fallback validated origin is unavailable")
				}
				continue
			}
			digest, err := selectedCardHash(*card)
			if err != nil || !selectedSealValid(origin) || origin.Source != card.Source || origin.CardSHA256 != digest || origin.Number != 0 || !origin.Generation.IsZero() || card.selectedDisplay || card.Number < 1 || book.Metadata.GenerationDate.IsZero() || book.Metadata.Language == "" {
				return fmt.Errorf("fallback selected content changed before generation binding")
			}
			seal := *origin
			seal.ChildID, seal.Generation, seal.Language, seal.Number = childID, book.Metadata.GenerationDate, book.Metadata.Language, card.Number
			seal.ChildSHA256, err = selectedSnapshotHash(book.Child)
			if err != nil {
				return err
			}
			child := book.Child
			child.NutritionTargetReason = parentTargetMarkerText(child.NutritionTargetReason)
			seal.DisplayChildSHA256, err = selectedSnapshotHash(child)
			if err != nil {
				return err
			}
			seal.DisplaySHA256, err = selectedCardHash(fallbackDisplayCard(*card, seal.Language))
			if err != nil {
				return err
			}
			seal.ContextSHA256, err = selectedSnapshotHash(struct {
				ChildID, Child, Profile, Language string
				Generation                        time.Time
			}{childID, seal.ChildSHA256, seal.ProfileSHA256, seal.Language, seal.Generation})
			if err != nil {
				return err
			}
			seal.SealSHA256, err = selectedSealHash(seal)
			if err != nil {
				return err
			}
			card.selectedSnapshot = &seal
		}
	}
	book.MealSections = meals
	return nil
}

func fallbackSnapshotIdentity(card RecipeCard) (*SelectedRecipeSnapshot, bool) {
	seal := card.selectedSnapshot
	if !selectedSealValid(seal) || seal.Source != card.Source || seal.Generation.IsZero() || seal.ContextSHA256 == "" || seal.Number != card.Number || card.Number < 1 || card.SourceRevision != nil || card.SourceCandidateID != "" {
		return nil, false
	}
	digest, err := selectedCardHash(card)
	expected := seal.CardSHA256
	if card.selectedDisplay {
		expected = seal.DisplaySHA256
	}
	if err != nil || digest != expected {
		return nil, false
	}
	return &SelectedRecipeSnapshot{Formula: "selected-card-sha256-v1", ContentSHA256: seal.CardSHA256, OriginSHA256: seal.OriginSHA256, GenerationSHA256: seal.ContextSHA256, ImportContext: card.RecipeVersion}, true
}

func validateFallbackBook(book Book2, childID *string, display bool) error {
	if book.selectedDisplay != display {
		return fmt.Errorf("fallback display projection cannot replace its source")
	}
	for _, meal := range book.MealSections {
		for _, card := range meal.Recipes {
			if card.selectedSnapshot == nil {
				if card.Source == fallbackRecipeSource {
					return fmt.Errorf("fallback selected ownership is unavailable")
				}
				continue
			}
			seal := card.selectedSnapshot
			_, valid := fallbackSnapshotIdentity(card)
			child, err := selectedSnapshotHash(book.Child)
			expected := seal.ChildSHA256
			if display {
				expected = seal.DisplayChildSHA256
			}
			if !valid || err != nil || card.selectedDisplay != display || child != expected || !seal.Generation.Equal(book.Metadata.GenerationDate) || seal.Language != book.Metadata.Language || childID != nil && seal.ChildID != *childID {
				return fmt.Errorf("fallback selected content or generation context changed")
			}
		}
	}
	return nil
}

func fallbackBookHasProof(book Book2) bool {
	for _, meal := range book.MealSections {
		for _, card := range meal.Recipes {
			if card.selectedSnapshot != nil {
				return true
			}
		}
	}
	return false
}

func fallbackBookModel(model any) *Book2 {
	switch book := model.(type) {
	case Book2:
		return &book
	case *Book2:
		return book
	}
	return nil
}

func bindFallbackLegacyDisplay(source, projected any) (any, error) {
	original, display := fallbackBookModel(source), fallbackBookModel(projected)
	if original == nil || display == nil {
		return projected, nil
	}
	selected := map[int]*selectedRecipeSeal{}
	for _, meal := range original.MealSections {
		for _, card := range meal.Recipes {
			if card.selectedSnapshot != nil {
				if selected[card.Number] != nil {
					return nil, fmt.Errorf("fallback display occurrence is duplicated")
				}
				selected[card.Number] = card.selectedSnapshot
			}
		}
	}
	if len(selected) == 0 {
		return projected, nil
	}
	if err := validateFallbackBook(*original, nil, false); err != nil {
		return nil, err
	}
	copy := *display
	copy.MealSections = slices.Clone(copy.MealSections)
	for mi := range copy.MealSections {
		copy.MealSections[mi].Recipes = slices.Clone(copy.MealSections[mi].Recipes)
		for ri := range copy.MealSections[mi].Recipes {
			card := &copy.MealSections[mi].Recipes[ri]
			if card.selectedSnapshot == nil {
				continue
			}
			seal := selected[card.Number]
			digest, err := selectedCardHash(*card)
			if seal == nil || seal != card.selectedSnapshot || err != nil || digest != seal.DisplaySHA256 {
				return nil, fmt.Errorf("fallback display differs from its approved source projection")
			}
			delete(selected, card.Number)
			card.selectedDisplay = true
		}
	}
	if len(selected) != 0 {
		return nil, fmt.Errorf("fallback display lost a selected occurrence")
	}
	copy.selectedDisplay = true
	if err := validateFallbackBook(copy, nil, true); err != nil {
		return nil, err
	}
	return copy, nil
}
