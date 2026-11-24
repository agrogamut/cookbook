package book

import "strings"

// These are the closed nutrition-marker choices displayed by both profile forms.
// Their words remain marker labels, separate from the provider's nutrition target names.
var parentTargetMarkers = map[string]string{
	"growth_faltering": "growth faltering", "thinness": "thinness",
	"overweight_under5": "overweight under5", "overweight_5to19": "overweight 5to19",
	"iron_deficiency": "iron deficiency", "calcium_bone": "calcium bone",
	"high_protein": "high protein", "vegetarian": "vegetarian", "vegan": "vegan",
	"picky_eating": "picky eating", "illness_recovery": "illness recovery",
}

func parentTargetMarkerText(text string) string {
	for key, label := range parentTargetMarkers {
		text = strings.ReplaceAll(text, `operator-selected marker "`+key+`"`, `operator-selected marker "`+label+`"`)
	}
	return text
}

func parentNativeTargetText(text string, options ReaderOptions, slot, recipeID string) string {
	if book := options.Book1; book != nil {
		for _, section := range book.Sections {
			switch {
			case (slot == "B1-14" || slot == "B1-15" || slot == "B1-51") && section.BlockID == "B1-NUTRITION-01" && section.TemplateID == "B1-NUTRITION-01":
				if text == section.Purpose {
					return parentTargetMarkerText(text)
				}
			case slot == "B1-06" && section.BlockID == "B1-WHYFIT-01" && section.TemplateID == "B1-WHYFIT-01":
				for _, prose := range section.Prose {
					if text == prose {
						return parentTargetMarkerText(text)
					}
				}
			}
		}
	}
	if book := options.Book2; book != nil {
		if slot == "B2-02" && text == book.Child.NutritionTargetReason {
			return parentTargetMarkerText(text)
		}
		if recipeID != "" {
			for _, meal := range book.MealSections {
				for _, card := range meal.Recipes {
					if card.RecipeID != recipeID {
						continue
					}
					for _, reason := range card.SelectionReasons {
						if text == reason && strings.HasPrefix(reason, "Nutrition target ") {
							return parentTargetMarkerText(text)
						}
					}
				}
			}
		}
	}
	return text
}

func parentLegacyTargets(model any) any {
	switch book := model.(type) {
	case *Book1:
		return parentLegacyTargets(*book)
	case *Book2:
		return parentLegacyTargets(*book)
	case Book1:
		book.Sections = append([]Section(nil), book.Sections...)
		for i := range book.Sections {
			section := &book.Sections[i]
			if section.BlockID == "B1-NUTRITION-01" && section.TemplateID == "B1-NUTRITION-01" {
				section.Purpose = parentTargetMarkerText(section.Purpose)
			}
			if section.BlockID == "B1-WHYFIT-01" && section.TemplateID == "B1-WHYFIT-01" {
				section.Prose = append([]string(nil), section.Prose...)
				for i := range section.Prose {
					section.Prose[i] = parentTargetMarkerText(section.Prose[i])
				}
			}
		}
		return book
	case Book2:
		book.Child.NutritionTargetReason = parentTargetMarkerText(book.Child.NutritionTargetReason)
		book.MealSections = append([]MealSection(nil), book.MealSections...)
		for mi := range book.MealSections {
			meal := &book.MealSections[mi]
			meal.Recipes = append([]RecipeCard(nil), meal.Recipes...)
			for ci := range meal.Recipes {
				card := &meal.Recipes[ci]
				card.SelectionReasons = append([]string(nil), card.SelectionReasons...)
				for i, reason := range card.SelectionReasons {
					if strings.HasPrefix(reason, "Nutrition target ") {
						card.SelectionReasons[i] = parentTargetMarkerText(reason)
					}
				}
			}
		}
		return book
	}
	return model
}
