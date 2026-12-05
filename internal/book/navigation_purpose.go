package book

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func navigationPurpose(doc bookdocx.ReaderDocument, part bookdocx.ContentsPart, displayed string, modules map[string]*bookdocx.ReaderModule, collectionOmitted bool, options ...ReaderOptions) (string, []string, error) {
	allowed, err := navigationBlankPurposeSource(doc, part)
	if err != nil {
		return "", nil, err
	}
	heldSlot := navigationHoldSlot(doc.Book, modules)
	if heldSlot != "" && len(doc.RecipeReferences) != 0 {
		return "", nil, fmt.Errorf("held navigation contains selected recipe references")
	}
	if doc.Book == 1 && heldSlot != "" && strings.HasSuffix(part.RowSlot, "/t1/r6") {
		source, ok := heldScheduleSources[doc.Language]
		if ok && source.SHA == doc.TemplateSHA256 && part.Purpose == source.Text {
			if displayed != "" {
				return "", nil, fmt.Errorf("held navigation restored a schedule purpose")
			}
			return models.SwallowingReviewMessage, []string{heldSlot}, nil
		}
	}
	if doc.Book == 2 && heldSlot != "" && (strings.HasSuffix(part.RowSlot, "/t1/r2") || strings.HasSuffix(part.RowSlot, "/t1/r10")) {
		if displayed != "" {
			return "", nil, fmt.Errorf("held navigation restored a recipe purpose")
		}
		for number := 9; number <= 54; number++ {
			if m := modules[fmt.Sprintf("B2-%02d", number)]; m != nil && !m.Content.Suppressed {
				return "", nil, fmt.Errorf("held navigation retains recipe module %s", m.Code)
			}
		}
		if strings.HasSuffix(part.RowSlot, "/t1/r2") {
			return models.SwallowingReviewMessage, []string{heldSlot}, nil
		}
		allowed = true
	}
	if collectionOmitted && heldSlot == "" {
		if displayed != "" {
			return "", nil, fmt.Errorf("completed-empty navigation restored a recipe purpose")
		}
		if err := navigationCompletedEmptySelection(doc, options); err != nil {
			return "", nil, err
		}
		allowed = true
	}
	if displayed != "" {
		if allowed || displayed != part.Purpose {
			return "", nil, fmt.Errorf("navigation purpose source or guarded projection changed at %s", part.RowSlot)
		}
		if !navigationNeedsCoverage(doc, part) {
			return displayed, []string{part.RowSlot + "/c3"}, nil
		}
		return navigationPurposeCoverage(part, modules)
	}
	if !allowed {
		return "", nil, fmt.Errorf("navigation purpose has no guarded omission at %s", part.RowSlot)
	}
	return navigationPurposeCoverage(part, modules)
}

func navigationCompletedEmptySelection(doc bookdocx.ReaderDocument, options []ReaderOptions) error {
	if len(options) != 1 || options[0].Book2 == nil || options[0].PairedReferences == nil {
		return fmt.Errorf("completed-empty navigation requires its selection context")
	}
	context := options[0]
	expected := context.PairedReferences
	if doc.Book != 2 || doc.Language != context.Book2.Metadata.Language || len(doc.RecipeReferences) != 0 || expected.State != "none_selected" || expected.Reason == "" || len(expected.References) != 0 || context.Book2.RecipeHold != nil || context.Book1 != nil && context.Book1.RecipeHold != nil {
		return fmt.Errorf("completed-empty navigation selection state is inconsistent")
	}
	if empty, reason := completedEmptyRecipeSelection(*context.Book2); !empty {
		return fmt.Errorf("completed-empty navigation selection is unproved: %s", reason)
	}
	return nil
}

func navigationNeedsCoverage(doc bookdocx.ReaderDocument, part bookdocx.ContentsPart) bool {
	row := strings.TrimPrefix(part.RowSlot, fmt.Sprintf("master/book%d/%s/%s/t1/", doc.Book, doc.Language, doc.Version))
	if doc.Book == 1 {
		return row == "r5" || row == "r6"
	}
	return row == "r2" || row == "r4" || row == "r5" || row == "r7" || row == "r10"
}

var navigationScopeSources = map[string]string{
	"B1-14": "Provider target actions are guidance. No individual calorie or macronutrient prescription is recorded.",
	"B1-15": "No child-specific micronutrient dose or calculated deficiency is recorded.",
	"B1-16": "No individualized daily fluid volume or fibre target is recorded.",
	"B1-19": "These are selected meal categories, not a timed daily feeding schedule.",
}

const navigationIndexScope = "Index of recipes already selected for this child; categories retain the named source field and are not nutrient measurements or treatment prescriptions."

func navigationPurposeCoverage(part bookdocx.ContentsPart, modules map[string]*bookdocx.ReaderModule) (string, []string, error) {
	var values, slots []string
	for _, code := range part.Modules {
		m := modules[code]
		if m == nil || !readerModuleHasContent(m.Content) {
			continue
		}
		if code == "B2-56" {
			// This renderer retains only the signature roles and their writing fields.
			for i, block := range m.Content.Blocks {
				if block.Role == "signoff-heading" && block.Paragraph != nil {
					if value := strings.TrimSpace(parentBook2Runs(block.Paragraph.Runs)); value != "" {
						values = append(values, value)
						slots = append(slots, fmt.Sprintf("%s.output.blocks/%d", code, i))
					}
				}
			}
			continue
		}
		if gap := strings.TrimSpace(m.Content.Gap); gap != "" {
			values = append(values, gap)
			slots = append(slots, code+".output.gap")
			continue
		}
		if len(m.Content.Entries) == 0 && !navigationBlocksHaveContent(m.Content.Blocks) {
			continue
		}
		scope := navigationScopeSources[code]
		if code >= "B2-16" && code <= "B2-27" || code >= "B2-29" && code <= "B2-31" {
			scope = navigationIndexScope
		}
		if scope != "" {
			found := false
			for i, block := range m.Content.Blocks {
				if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == scope {
					values = append(values, scope)
					slots = append(slots, fmt.Sprintf("%s.output.blocks/%d", code, i))
					found = true
					break
				}
			}
			if !found {
				return "", nil, fmt.Errorf("navigation scope source is missing or changed: %s", code)
			}
			continue
		}
		var title []string
		for _, paragraph := range m.Title {
			if value := strings.TrimSpace(parentBook2Runs(paragraph.Runs)); value != "" {
				title = append(title, value)
			}
		}
		if len(title) == 0 {
			return "", nil, fmt.Errorf("navigation retained module has no title: %s", code)
		}
		values = append(values, strings.Join(title, " "))
		slots = append(slots, code+".title")
	}
	if len(values) == 0 {
		return "", nil, fmt.Errorf("navigation purpose has no retained source at %s", part.RowSlot)
	}
	return navigationUniquePurpose(values), slots, nil
}

func navigationUniquePurpose(values []string) string {
	seen := map[string]bool{}
	var unique []string
	for _, value := range values {
		if !seen[value] {
			unique = append(unique, value)
			seen[value] = true
		}
	}
	return strings.Join(unique, "; ")
}

func navigationBlankPurposeSource(doc bookdocx.ReaderDocument, part bookdocx.ContentsPart) (bool, error) {
	slot := part.RowSlot + "/c3/p1"
	var claims []parentClaimSource
	if err := json.Unmarshal(parentClaimsJSON, &claims); err != nil {
		return false, err
	}
	for _, source := range claims {
		if source.Book == doc.Book && source.Language == doc.Language && source.Version == doc.Version && source.SHA256 == doc.TemplateSHA256 && source.Slots[slot] == part.Purpose {
			return true, nil
		}
	}
	if doc.Book == 2 && doc.Version == "v1" {
		rules, hash := parentBook2MasterText, parentBook2MasterSHA
		if doc.Language != "en" {
			source := parentBook2OtherMasters[doc.Language]
			rules, hash = source.Rules, source.SHA
		}
		key := strings.TrimPrefix(slot, "master/book2/"+doc.Language+"/v1/")
		if rule, ok := rules[key]; ok && hash == doc.TemplateSHA256 && rule.Source == part.Purpose && rule.Display == "" {
			return true, nil
		}
	}
	return false, nil
}

func navigationHoldSlot(book int, modules map[string]*bookdocx.ReaderModule) string {
	if m := modules[fmt.Sprintf("B%d-03", book)]; m != nil && !m.Content.Suppressed {
		for i, block := range m.Content.Blocks {
			if block.Source == "" && block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == models.SwallowingReviewMessage {
				return fmt.Sprintf("%s.output.blocks/%d", m.Code, i)
			}
		}
	}
	return ""
}

func navigationBlocksHaveContent(blocks []bookdocx.Block) bool {
	for _, block := range blocks {
		if block.Image != nil || block.Paragraph != nil && strings.TrimSpace(parentBook2Runs(block.Paragraph.Runs)) != "" {
			return true
		}
		if table := block.Table; table != nil {
			if table.Writable {
				return true
			}
			for _, row := range table.Rows {
				for _, value := range row {
					if strings.TrimSpace(value) != "" {
						return true
					}
				}
			}
		}
	}
	return false
}
