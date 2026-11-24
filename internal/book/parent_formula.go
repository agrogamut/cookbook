package book

const parentIngredientFormula = "sum(ingredient quantity (g) / 100 * ingredient value per 100 g)"

func parentNutritionFormula(source string) string {
	// Migration 0010 defines this exact sum and its ingredient-mass basis.
	switch source {
	case "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected":
		return parentIngredientFormula + " using corrected ingredient nutrition"
	case "sum(quantity_g / 100 * ingredient value per 100 g)":
		return parentIngredientFormula
	}
	return source
}
