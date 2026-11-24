package book

import (
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func parentIngredientRuns(p *bookdocx.Paragraph, options ReaderOptions, recipeID, language string) {
	b := options.Book2
	if b == nil || language != "en" || len(p.Runs) != 2 {
		return
	}
	for _, meal := range b.MealSections {
		for _, card := range meal.Recipes {
			if recipeID != "" && card.RecipeID != recipeID {
				continue
			}
			for i, ingredient := range card.Ingredients {
				ordinal := ingredient.SourceOrdinal
				if ordinal == 0 {
					ordinal = i + 1
				}
				id := ""
				if ingredient.SourceID != "" {
					id = " [" + ingredient.SourceID + "]"
				}
				line := fmt.Sprintf("%d. %s%s: %s", ordinal, ingredient.Name, id, ingredient.Quantity)
				if ingredient.Bengali != "" && p.Runs[0].Text == line && p.Runs[1].Text == "\n"+ingredient.Bengali {
					p.Runs = p.Runs[:1]
					return
				}
			}
		}
	}
}

func parentLegacyIngredients(model any, language string) any {
	if language != "en" {
		return model
	}
	switch book := model.(type) {
	case *Book2:
		return parentLegacyIngredients(*book, language)
	case Book2:
		book.MealSections = append([]MealSection(nil), book.MealSections...)
		for mi := range book.MealSections {
			meal := &book.MealSections[mi]
			meal.Recipes = append([]RecipeCard(nil), meal.Recipes...)
			for ci := range meal.Recipes {
				card := &meal.Recipes[ci]
				card.Ingredients = append([]IngredientLine(nil), card.Ingredients...)
				for i := range card.Ingredients {
					card.Ingredients[i].Bengali = ""
				}
			}
		}
		return book
	}
	return model
}
