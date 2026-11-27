package book

const parentIngredientFormula = "For each ingredient: quantity in grams divided by 100, multiplied by the nutrient value per 100 g. Add the results for all ingredients."

func parentNutritionFormula(source string) string {
	// Migration 0010 defines this exact sum and its ingredient-mass basis.
	switch source {
	case "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected":
		return parentIngredientFormula + " Uses corrected ingredient nutrition."
	case "sum(quantity_g / 100 * ingredient value per 100 g)":
		return parentIngredientFormula
	}
	return source
}
