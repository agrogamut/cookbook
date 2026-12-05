package book

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

//go:embed provider_method_errata.json
var providerMethodErrataJSON []byte

type providerMethodErrata struct {
	Workbook       string                           `json:"workbook"`
	WorkbookSHA256 string                           `json:"workbook_sha256"`
	Sheet          string                           `json:"sheet"`
	Field          string                           `json:"field"`
	RecipeVersion  string                           `json:"recipe_version"`
	Before         string                           `json:"before"`
	After          string                           `json:"after"`
	Rows           map[string]providerMethodErratum `json:"rows"`
}

type providerMethodErratum struct {
	Row        int    `json:"row"`
	RawSHA256  string `json:"raw_sha256"`
	ByteOffset int    `json:"byte_offset"`
}

type parentMethodDisplay struct {
	Steps         []string
	Numbered      bool
	Qualification string
}

const sourcePortionQualification = "The serving amount shown is a recipe-source value. The source method refers to a prescribed portion; this does not establish a prescription for this child."

func parentRecipeMethod(card RecipeCard) (parentMethodDisplay, error) {
	display := parentMethodDisplay{Steps: card.MethodSteps}
	var source providerMethodErrata
	if err := json.Unmarshal(providerMethodErrataJSON, &source); err != nil {
		return display, fmt.Errorf("recipe method display source: %w", err)
	}
	if card.Source != "provider" || card.RecipeVersion != source.RecipeVersion || card.SourceRevision != nil || card.SourceCandidateID != "" {
		return display, nil
	}
	for _, step := range card.MethodSteps {
		if strings.Contains(step, "serve the prescribed portion under adult supervision.") && card.Serving != "" {
			display.Qualification = sourcePortionQualification
		}
	}
	rule, ok := source.Rows[card.RecipeID]
	if !ok || len(card.MethodSteps) != 1 {
		return display, nil
	}
	raw := card.MethodSteps[0]
	if nativeHash(raw) != rule.RawSHA256 {
		return display, nil
	}
	at := rule.ByteOffset
	if at < 1 || at+3 > len(raw) || raw[at-1:at+3] != " 4) " || source.Before != "4" || source.After != "5" {
		return display, fmt.Errorf("recipe method display offset changed for %s", card.RecipeID)
	}
	display.Steps = []string{raw[:at] + source.After + raw[at+1:]}
	display.Numbered = true
	return display, nil
}

func parentRecipeTags(tags []string) []string {
	result := make([]string, len(tags))
	for i, tag := range tags {
		result[i] = parentRecipeTag(tag)
	}
	return result
}

func parentRecipeTag(tag string) string {
	if value, ok := strings.CutPrefix(tag, "Clinical tag: "); ok {
		return "Recipe category: " + value
	}
	if value, ok := strings.CutPrefix(tag, "Growth target: "); ok {
		return "Recipe nutrition focus: " + value
	}
	return tag
}

func prepareParentRecipeDisplay(doc *bookdocx.ReaderDocument, options ReaderOptions) error {
	if doc.Book != 2 || doc.Language != "en" || options.Book2 == nil || options.Book2.RecipeHold != nil || options.Book1 != nil && options.Book1.RecipeHold != nil {
		return nil
	}
	for _, node := range doc.Nodes {
		module := node.Module
		if module == nil {
			continue
		}
		for i := range module.Content.Entries {
			entry := &module.Content.Entries[i]
			for _, meal := range options.Book2.MealSections {
				if recipeMealModule(meal.Title) != module.Code {
					continue
				}
				for _, card := range meal.Recipes {
					_, key := recipeIdentity(card)
					if key == "" || entry.ID != card.RecipeID || entry.SourceKey != key {
						continue
					}
					display, err := parentRecipeMethod(card)
					if err != nil {
						return err
					}
					var blocks []bookdocx.Block
					for _, block := range entry.Blocks {
						qualify := false
						if !block.ProtectedNotice() && block.Source == "" && block.Paragraph != nil && block.Table == nil && block.Image == nil {
							text := parentBook2Runs(block.Paragraph.Runs)
							for _, tag := range card.NutritionTags {
								if text == tag {
									parentBook2Replace(&block.Paragraph.Runs, parentRecipeTag(tag))
								}
							}
							for si, step := range card.MethodSteps {
								if text != step {
									continue
								}
								if display.Numbered {
									parentBook2Replace(&block.Paragraph.Runs, display.Steps[si])
								}
								qualify = display.Qualification != "" && strings.Contains(step, "serve the prescribed portion under adult supervision.")
							}
						}
						blocks = append(blocks, block)
						if qualify {
							blocks = append(blocks, nativeText(display.Qualification))
						}
					}
					entry.Blocks = blocks
				}
			}
		}
	}
	return nil
}
