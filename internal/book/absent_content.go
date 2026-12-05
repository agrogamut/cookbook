package book

import (
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func displayText(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return value
}

func displayTexts(values []string) []string {
	var visible []string
	for _, value := range values {
		if displayText(value) != "" {
			visible = append(visible, value)
		}
	}
	return visible
}

func displayRecipeMeta(values []RecipeMeta) []RecipeMeta {
	var visible []RecipeMeta
	for _, value := range values {
		if displayText(value.Value) != "" {
			visible = append(visible, value)
		}
	}
	return visible
}

// Only these optional, unpopulated destinations are absent-content placeholders.
// Safety prerequisites, source-validation gaps and writable forms remain visible.
var absentModuleGaps = map[string]string{
	"B1-05": "No birth or medical history was recorded in this profile.",
	"B1-12": "No child-specific growth target, target date or next-measurement plan was recorded.",
	"B1-18": "No measured food-intake record and approved numerical nutrient targets are available for an intake-gap calculation.",
	"B1-23": "No child-specific water volume or drinking schedule was recorded.",
	"B1-24": "No approved beverage schedule or beverage-master collection was supplied.",
	"B1-42": "No tooth-eruption observations or dental chart were recorded.",
	"B1-45": "No dental visit date, examination result or next appointment was supplied.",
	"B2-15": "No selected recipe has a mapped dessert, festival or travel-use category. Meal names alone do not establish those uses.",
}

func (n *NativeSet) suppressAbsentModules() {
	for bi := range n.Books {
		for code, module := range n.Books[bi].Modules {
			if len(module.Blocks)+len(module.Entries) != 0 || module.Suppressed {
				continue
			}
			if generatedGapIsAbsent(code, module.Gap) {
				module.Suppressed = true
				module.RetainForValidation = code == "B1-49"
				n.Books[bi].Modules[code] = module
			}
		}
	}
}

func readerBlockHasContent(block bookdocx.Block) bool {
	return block.HasDisplayContent()
}

func readerModuleHasContent(module bookdocx.Module) bool {
	if module.DisplaySuppressed() {
		return false
	}
	if strings.TrimSpace(module.Gap) != "" || len(module.Entries) > 0 {
		return true
	}
	for _, block := range module.Blocks {
		if readerBlockHasContent(block) {
			return true
		}
	}
	return false
}

func compactSection(section Section) (Section, bool) {
	section.Rows = displaySectionRows(section)
	if section.BlockID == "B1-NUTRITION-01" && section.TemplateID == "B1-NUTRITION-01" && emptyNutritionPurpose(section.Purpose) {
		section.Purpose = ""
	}
	switch section.TemplateID {
	case "B1-NUTRITION-01", "B1-DATAQUALITY-01":
		rows := section.Rows
		section.Rows = nil
		for _, row := range rows {
			if strings.TrimSpace(row.Note) != "" || strings.TrimSpace(row.Reference) != "" {
				section.Rows = append(section.Rows, row)
			}
		}
	default:
		return section, true
	}
	summary := len(displayTexts(section.Covers)) > 0 || section.TemplateID == "B1-NUTRITION-01" && displayText(section.Purpose) != ""
	return section, summary || len(section.Rows) > 0 || section.Callout != nil || section.DoctorApproachNote != nil || len(section.Prose) > 0
}

func emptyNutritionPurpose(purpose string) bool {
	for _, frame := range [][2]string{
		{"Ranked against the ", " -- the same rubric this child's Book 2 recipes are scored against, so the two books agree on what \"a good recipe for this child\" means."},
		{"Nutrition reference: ", "."},
	} {
		body, ok := strings.CutPrefix(purpose, frame[0])
		if !ok {
			continue
		}
		body, ok = strings.CutSuffix(body, frame[1])
		if !ok {
			continue
		}
		name, reason, ok := strings.Cut(body, " target (")
		if !ok {
			continue
		}
		reason, ok = strings.CutSuffix(reason, ")")
		if ok && strings.TrimSpace(name) == "" && strings.TrimSpace(reason) == "" {
			return true
		}
	}
	return false
}

func displayAllergyStatus(value string) string {
	if value == "No active allergy declarations recorded" {
		return ""
	}
	return displayText(value)
}

func displaySectionRows(section Section) []Row {
	var rows []Row
	for _, row := range section.Rows {
		if section.BlockID == "B1-DATAQUALITY-01" && section.TemplateID == "B1-DATAQUALITY-01" && row.Note == "Not recorded" && row.Reference == "" {
			switch row.Label {
			case "Growth measurement recorded", "Allergy status declared", "Clinical condition history recorded", "Feeding / diet practice declared", "Food preferences recorded":
				continue
			}
		}
		if section.BlockID == "B1-001" && section.TemplateID == "B1-PROFILE-01" && row.Label == "Allergy status" && row.Note == "No active allergy declarations recorded" && row.Reference == "" {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func parentLegacyCompact(model any) any {
	book1 := func(book Book1) Book1 {
		sections := make([]Section, 0, len(book.Sections))
		for _, section := range book.Sections {
			cleaned, visible := compactSection(section)
			if !visible {
				continue
			}
			sections = append(sections, cleaned)
		}
		book.Sections = sections
		if len(book.Sections) > 0 {
			book.Sections[0].StartsPart = true
		}
		return book
	}
	book2 := func(book Book2) Book2 {
		meals := make([]MealSection, 0, len(book.MealSections))
		for _, meal := range book.MealSections {
			if len(meal.Recipes) > 0 {
				meals = append(meals, meal)
			}
		}
		book.MealSections = meals
		return book
	}
	switch book := model.(type) {
	case Book1:
		return book1(book)
	case *Book1:
		if book != nil {
			copy := book1(*book)
			return &copy
		}
	case Book2:
		return book2(book)
	case *Book2:
		if book != nil {
			copy := book2(*book)
			return &copy
		}
	}
	return model
}
