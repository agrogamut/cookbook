package book

import (
	"bytes"
	"fmt"
	"html/template"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

type legacyContentsEntry struct {
	Group, Title, Purpose, Target, BlockID, PurposeSource string
	Number                                                int
	Fixed, Chapter                                        bool
}

func (b Book1) NavigationContents() ([]legacyContentsEntry, error) {
	out := []legacyContentsEntry{legacyFixedContents(1, "B1-LETTER-01")}
	for _, s := range b.Sections {
		title := s.Subtitle
		if title == "" {
			title = s.Title
		}
		purpose, source := s.Purpose, s.BlockID+".purpose"
		if purpose == "" {
			purpose = strings.Join(s.Covers, "; ")
			source = s.BlockID + ".covers"
		}
		if purpose == "" {
			source = ""
		}
		if s.TemplateID == dentalTemplate {
			if !exactDentalSection(s) {
				return nil, fmt.Errorf("legacy dental source section identity changed")
			}
			// The record-gap notice is omitted, so contents must bind to visible source.
			purpose, source = "", ""
		}
		out = append(out, legacyContentsEntry{Group: s.Title, Title: title, Purpose: purpose, Target: s.NavigationTarget(), BlockID: s.BlockID, PurposeSource: source})
	}
	for _, key := range []string{"B1-SIGNOFF-01", "B1-PRESCRIPTION-01", "B1-END-01"} {
		out = append(out, legacyFixedContents(1, key))
	}
	return out, validateLegacyContents(out)
}

func (b Book2) NavigationContents() ([]legacyContentsEntry, error) {
	out := []legacyContentsEntry{legacyFixedContents(2, "B2-PROFILE-01"), legacyFixedContents(2, "B2-SAFETY-01")}
	if b.RecipeHold != nil {
		out[0].Purpose, out[0].PurposeSource = b.RecipeHold.Message, "RecipeHold.Message"
	}
	if b.RecipeHold == nil {
		for _, meal := range b.MealSections {
			target := meal.NavigationTarget()
			out = append(out, legacyContentsEntry{Title: meal.Title, Target: target, BlockID: target, Chapter: true})
			for _, recipe := range meal.Recipes {
				out = append(out, legacyContentsEntry{Title: recipe.Title, Target: recipe.NavigationTarget(), BlockID: recipe.RecipeID, Number: recipe.Number})
			}
		}
		if b.RotationPlan != nil {
			out = append(out, legacyFixedContents(2, "B2-ROTATE-01"))
		}
	}
	for _, key := range []string{"B2-SIGNOFF-01", "B2-IMPRINT-01"} {
		out = append(out, legacyFixedContents(2, key))
	}
	return out, validateLegacyContents(out)
}

func legacyFixedContents(book int, key string) legacyContentsEntry {
	return legacyContentsEntry{BlockID: key, Target: navigationID(book, "fixed", key), Fixed: true}
}

func validateLegacyContents(entries []legacyContentsEntry) error {
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.BlockID == "" || entry.Target == "" || !entry.Fixed && strings.TrimSpace(entry.Title) == "" || seen[entry.Target] {
			return fmt.Errorf("legacy contents require unique source identities and titles")
		}
		seen[entry.Target] = true
	}
	return nil
}

func (s Section) NavigationTarget() string { return navigationID(1, "section", s.BlockID) }

func (r RecipeCard) NavigationTarget() string {
	_, key := recipeIdentity(r)
	return navigationID(2, "recipe", fmt.Sprintf("%s\x00%s\x00%d", key, r.RecipeID, r.Number))
}

func (s MealSection) NavigationTarget() string {
	return navigationID(2, "chapter", fmt.Sprintf("%s\x00%d", s.MealCategoryID, s.Number))
}

func (r MealPlanRow) NavigationTarget() string {
	if r.Reference == nil {
		return ""
	}
	return navigationRecipeID(2, *r.Reference)
}

func navigationReferencesForSections(sections []MealSection) map[int]bookdocx.RecipeReference {
	refs, _ := buildRecipeReferences(Book2{MealSections: sections})
	out := map[int]bookdocx.RecipeReference{}
	for _, ref := range refs {
		out[ref.Pointer.Number] = ref.Pointer
	}
	return out
}

func navigationReferenceHTML(ref bookdocx.RecipeReference) (template.HTML, error) {
	return navigationReferenceForBook(ref, false)
}

func navigationLocalReferenceHTML(ref bookdocx.RecipeReference) (template.HTML, error) {
	return navigationReferenceForBook(ref, true)
}

func navigationReferenceForBook(ref bookdocx.RecipeReference, local bool) (template.HTML, error) {
	if ref.SourceKey == "" || ref.RecipeID == "" || ref.Number < 1 || ref.Module == "" || ref.Entry < 0 {
		return "", fmt.Errorf("recipe page reference has no exact occurrence")
	}
	var out bytes.Buffer
	if err := html.Render(&out, navigationPage(2, navigationRecipeID(2, ref), local)); err != nil {
		return "", err
	}
	return template.HTML(out.String()), nil
}

func navigationReturnTarget(ref bookdocx.RecipeReference) string {
	return navigationRecipeID(1, ref)
}

func (c ChapterRange) NavigationReferences() ([]bookdocx.RecipeReference, error) {
	if len(c.References) == 0 {
		return nil, nil
	}
	if len(c.References) != len(c.RecipeIDs) || len(c.References) != c.RecipeCount {
		return nil, fmt.Errorf("chapter recipe references are incomplete: %s", c.Title)
	}
	seen := map[int]bool{}
	for i, ref := range c.References {
		if ref.RecipeID != c.RecipeIDs[i] || ref.Meal != c.Title || ref.Title == "" || ref.SourceKey == "" || ref.Number < 1 || seen[ref.Number] {
			return nil, fmt.Errorf("chapter recipe reference has no exact occurrence: %s", c.Title)
		}
		seen[ref.Number] = true
	}
	return slices.Clone(c.References), nil
}

func (b Book2) NavigationRotation() (*RotationPlan, error) {
	if b.RotationPlan == nil {
		return nil, nil
	}
	refs, err := completeNavigationReferences(b)
	if err != nil {
		return nil, err
	}
	byID := map[string][]bookdocx.RecipeReference{}
	for _, ref := range refs {
		byID[ref.Pointer.RecipeID] = append(byID[ref.Pointer.RecipeID], ref.Pointer)
	}
	out := &RotationPlan{}
	for _, day := range b.RotationPlan.Days {
		copy := RotationDay{Day: day.Day, Meals: maps.Clone(day.Meals), References: map[string][]bookdocx.RecipeReference{}}
		for meal, id := range day.Meals {
			selected := byID[id]
			if len(selected) == 0 {
				return nil, fmt.Errorf("rotation recipe has no selected source occurrence: %s", id)
			}
			for _, ref := range selected {
				if ref.SourceKey != selected[0].SourceKey {
					return nil, fmt.Errorf("rotation recipe ID identifies multiple sources: %s", id)
				}
			}
			copy.References[meal] = selected
		}
		out.Days = append(out.Days, copy)
	}
	return out, nil
}

func validateLegacyRecipeProjections(set Set) error {
	if _, err := completeNavigationReferences(set.Book2); err != nil {
		return err
	}
	chapters := ChapterRecipeIndex(set.Book2.MealSections)
	plan := WeeklyMealPlanFromSections(set.Book2.MealSections)
	for _, section := range set.Book1.Sections {
		if len(section.RecipeLinkIndex) > 0 && !reflect.DeepEqual(section.RecipeLinkIndex, chapters) {
			return fmt.Errorf("legacy recipe index differs from the selected pair")
		}
		if len(section.WeeklyMealPlan) > 0 && !reflect.DeepEqual(section.WeeklyMealPlan, plan) {
			return fmt.Errorf("legacy meal reference differs from the selected pair")
		}
	}
	_, err := set.Book2.NavigationRotation()
	return err
}
