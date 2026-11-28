package book

import "fmt"

func parentIngredientIndexText(text string, options ReaderOptions, slot string) string {
	if slot != "B2-54" || options.Book2 == nil {
		return text
	}
	matched := false
	for _, block := range nativeIngredientIndex(*options.Book2) {
		if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == text {
			matched = true
			break
		}
	}
	if !matched {
		return text
	}
	for _, meal := range options.Book2.MealSections {
		for _, card := range meal.Recipes {
			for i, ingredient := range card.Ingredients {
				ordinal := ingredient.SourceOrdinal
				if ordinal == 0 {
					ordinal = i + 1
				}
				text = replaceParentToken(text, fmt.Sprintf("%s (%d)", card.RecipeID, ordinal), card.RecipeID)
			}
		}
	}
	return text
}
