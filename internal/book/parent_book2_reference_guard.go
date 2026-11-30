package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func validateParentBook2References(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	if doc.Book != 2 {
		return nil
	}
	const token = "B2-56"
	current := options.Book1SourceContract == Book1SourceCurrent
	held := options.Book2 != nil && options.Book2.RecipeHold != nil
	expected := map[string]RecipeCard{}
	if current && options.Book2 != nil && !held {
		for _, meal := range options.Book2.MealSections {
			module := recipeMealModule(meal.Title)
			for _, card := range meal.Recipes {
				_, key := recipeIdentity(card)
				if module != "" {
					identity := module + "\x00" + card.RecipeID + "\x00" + key
					if key == "" {
						return fmt.Errorf("Book 2 internal reference source is unavailable or changed")
					}
					if _, duplicate := expected[identity]; duplicate {
						return fmt.Errorf("Book 2 internal reference source is unavailable or changed")
					}
					expected[identity] = card
				}
			}
		}
	}
	seen := map[string]bool{}
	summarySeen := false
	invalid := func() error { return fmt.Errorf("Book 2 internal reference source is unavailable or changed") }
	check := func(text string) error {
		if strings.Contains(text, token) {
			return invalid()
		}
		return nil
	}
	for _, node := range doc.Nodes {
		if node.Paragraph != nil {
			if err := check(parentBook2Runs(node.Paragraph.Runs)); err != nil {
				return err
			}
		}
		if node.Table != nil {
			for _, row := range node.Table.Rows {
				for _, cell := range row.Cells {
					for _, p := range cell {
						if err := check(parentBook2Runs(p.Runs)); err != nil {
							return err
						}
					}
				}
			}
		}
		m := node.Module
		if m == nil || m.Code == "B2-56" {
			continue
		}
		if current && m.Code == "B2-43" {
			if held || summarySeen || len(m.Content.Blocks) != 1 || len(m.Content.Entries) != 0 || m.Content.Blocks[0].Paragraph == nil || m.Content.Blocks[0].Source != "" || parentBook2Runs(m.Content.Blocks[0].Paragraph.Runs) != parentBook2ModuleText["B2-43"][0].Source {
				return invalid()
			}
			summarySeen = true
		}
		for _, p := range m.Title {
			if err := check(parentBook2Runs(p.Runs)); err != nil {
				return err
			}
		}
		if err := check(m.Content.Gap); err != nil {
			return err
		}
		validateBlocks := func(blocks []bookdocx.Block, entry *bookdocx.Entry) error {
			var card RecipeCard
			if current && entry != nil {
				key := m.Code + "\x00" + entry.ID + "\x00" + entry.SourceKey
				var found bool
				card, found = expected[key]
				if !found || seen[key] || len(blocks) <= 4 || blocks[4].Paragraph == nil || blocks[4].Source != "" || parentBook2Runs(blocks[4].Paragraph.Runs) != "Immutable revision and source locator: B2-56, "+card.RecipeID {
					return invalid()
				}
				seen[key] = true
				policyCount := 0
				locatorCount := 0
				inSafety := false
				for i, block := range blocks {
					if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == "Immutable revision and source locator: B2-56, "+card.RecipeID {
						if i != 4 {
							return invalid()
						}
						locatorCount++
					}
					if block.Role == "recipe-section-47" {
						inSafety = true
					}
					if block.Role == "recipe-section-48" {
						inSafety = false
					}
					if card.SourcePolicy != nil && block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == "Derived source contract: "+card.SourcePolicy.Version+"; provenance in B2-56." {
						if !inSafety || block.Source != "" {
							return invalid()
						}
						policyCount++
					}
				}
				if locatorCount != 1 || (card.SourcePolicy != nil && policyCount != 1) {
					return invalid()
				}
			}
			for _, block := range blocks {
				if block.Paragraph != nil {
					text := parentBook2Runs(block.Paragraph.Runs)
					if strings.Contains(text, token) {
						known := block.Source == "" && entry == nil && m.Code == "B2-43" && text == parentBook2ModuleText["B2-43"][0].Source
						if block.Source == "" && entry != nil && (m.Code == "B2-09" || m.Code == "B2-10" || m.Code == "B2-11" || m.Code == "B2-12" || m.Code == "B2-13" || m.Code == "B2-14") && options.Book2 != nil {
							for _, meal := range options.Book2.MealSections {
								for _, card := range meal.Recipes {
									_, sourceKey := recipeIdentity(card)
									if card.RecipeID != entry.ID || sourceKey != entry.SourceKey || recipeMealModule(meal.Title) != m.Code {
										continue
									}
									known = known || text == "Immutable revision and source locator: B2-56, "+card.RecipeID
									if card.SourcePolicy != nil {
										known = known || text == "Derived source contract: "+card.SourcePolicy.Version+"; provenance in B2-56."
									}
								}
							}
						}
						if !known {
							return invalid()
						}
					}
				}
				if block.Table != nil {
					for _, row := range block.Table.Rows {
						for _, cell := range row {
							if err := check(cell); err != nil {
								return err
							}
						}
					}
				}
				if block.Image != nil {
					if err := check(block.Image.Alt); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := validateBlocks(m.Content.Blocks, nil); err != nil {
			return err
		}
		for _, entry := range m.Content.Entries {
			if err := validateBlocks(entry.Blocks, &entry); err != nil {
				return err
			}
		}
	}
	if current && ((!held && !summarySeen) || len(seen) != len(expected)) {
		return invalid()
	}
	return nil
}
