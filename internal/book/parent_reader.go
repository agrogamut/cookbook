package book

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

// PrepareParentReader leaves the audit document intact and returns the exact parent view.
// Unknown identities block output; clinical text is never discarded to make a page pass.
func PrepareParentReader(content bookdocx.ReaderDocument, options ReaderOptions) (bookdocx.ReaderDocument, error) {
	if err := validateRecipeListSources(content, options); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := validateReaderDisplayOmissions(content); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := validateParentBook2References(content, options); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if content.Book == 1 {
		if err := validateCalculatedGrowthBook(options.Book1); err != nil {
			return bookdocx.ReaderDocument{}, err
		}
		required, err := book1FixedSourceRequired(options)
		if err != nil {
			return bookdocx.ReaderDocument{}, err
		}
		if err := validateParentOpeningSources(options.Book1, required); err != nil {
			return bookdocx.ReaderDocument{}, err
		}
	}
	if err := validateParentBook2Signoff(content, options); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	options = parentSourceOptions(options)
	labels, err := newParentLabels(options)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	body, err := json.Marshal(content.Nodes)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	out := content
	out.RecipeReferences = append([]bookdocx.RecipeReference(nil), content.RecipeReferences...)
	for _, ref := range out.RecipeReferences {
		if err := labels.check(ref.Title, "recipe-reference/title"); err != nil {
			return bookdocx.ReaderDocument{}, err
		}
		if err := labels.check(ref.Meal, "recipe-reference/meal"); err != nil {
			return bookdocx.ReaderDocument{}, err
		}
	}
	out.Nodes = nil
	if err := json.Unmarshal(body, &out.Nodes); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	for i := range content.Nodes {
		if original := content.Nodes[i].Module; original != nil {
			if err := bookdocx.CopyModuleDisplayOmissions(original.Code, original.Content, out.Nodes[i].Module.Content); err != nil {
				return bookdocx.ReaderDocument{}, err
			}
		}
	}
	if err := prepareParentSpecialCare(&out, options); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareToiletMedicalTitle(&out, toiletMedicalSelected(options.Book1)); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentRecipeDisplay(&out, options); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentBook1Prose(&out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentClaims(&out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentTechnical(&out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentBook2Prose(&out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentHeldContext(&out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if err := prepareParentNavigation(&out, labels, current); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	for _, node := range out.Nodes {
		if m := node.Module; m != nil {
			var title strings.Builder
			for _, paragraph := range m.Title {
				for _, run := range paragraph.Runs {
					title.WriteString(run.Text)
				}
			}
			labels.add(m.Code, title.String())
		}
	}
	cleanParagraph := func(p *bookdocx.ReaderParagraph) error {
		for i := range p.Runs {
			text, err := labels.clean(p.Runs[i].Text, p.SourceSlot)
			if err != nil {
				return err
			}
			p.Runs[i].Text = text
		}
		return nil
	}
	for i := range out.Nodes {
		n := &out.Nodes[i]
		if n.Paragraph != nil {
			if err := cleanParagraph(n.Paragraph); err != nil {
				return bookdocx.ReaderDocument{}, err
			}
		}
		if n.Table != nil {
			for ri := range n.Table.Rows {
				for ci := range n.Table.Rows[ri].Cells {
					for pi := range n.Table.Rows[ri].Cells[ci] {
						if err := cleanParagraph(&n.Table.Rows[ri].Cells[ci][pi]); err != nil {
							return bookdocx.ReaderDocument{}, err
						}
					}
				}
			}
		}
		if m := n.Module; m != nil {
			for i := range m.Title {
				if err := cleanParagraph(&m.Title[i]); err != nil {
					return bookdocx.ReaderDocument{}, err
				}
			}
			m.Content.Gap = parentGap(m.Content.Gap)
			if m.Content.Gap, err = labels.clean(m.Content.Gap, m.Code+"/gap"); err != nil {
				return bookdocx.ReaderDocument{}, err
			}
			if m.Content.Blocks, err = parentBlocks(m.Content.Blocks, labels, options, m.Code, "", out.Language); err != nil {
				return bookdocx.ReaderDocument{}, err
			}
			for i := range m.Content.Entries {
				e := &m.Content.Entries[i]
				if e.Blocks, err = parentBlocks(e.Blocks, labels, options, m.Code+"/entry/"+e.ID, e.ID, out.Language); err != nil {
					return bookdocx.ReaderDocument{}, err
				}
			}
		}
	}
	if err := validateReaderDisplayOmissions(out); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	return out, nil
}

func parentGap(text string) string {
	const start = "No applicable provider content was assembled from "
	const end = " for this child's recorded age and profile."
	if strings.HasPrefix(text, start) && strings.HasSuffix(text, end) {
		return "No applicable provider content was assembled" + end
	}
	return text
}

var parentFieldLabels = map[string]string{
	"Min_Age_Months": "Minimum age (months)", "Max_Age_Months": "Maximum age (months)",
	"Diet_Type": "Diet", "Allergen_Tags": "Allergens", "Clinical_Tag": "Clinical context",
	"Growth_Target": "Growth target", "Book1_Use": "Guidance context", "Book2_Use": "Recipe context",
	"Nutrient_Gap": "Nutrition information gap", "Review_Status": "Review status", "Data_Quality": "Data quality",
}

func parentBlocks(blocks []bookdocx.Block, labels *parentLabels, options ReaderOptions, slot, recipeID, language string) ([]bookdocx.Block, error) {
	var out []bookdocx.Block
	for i, block := range blocks {
		path := fmt.Sprintf("%s/block/%d", slot, i)
		if block.ProtectedNotice() {
			for _, run := range block.Paragraph.Runs {
				// Validate display wording without changing the canonical audit bytes.
				if _, err := labels.clean(parentGap(run.Text), path); err != nil {
					return nil, err
				}
			}
			out = append(out, block)
			continue
		}
		if block.Source != "" {
			if err := checkParentSourceBlock(block, labels, path); err != nil {
				return nil, err
			}
			out = append(out, block)
			continue
		}
		omit, err := parentSafetyBlockOmission(block, options, slot)
		if err != nil {
			return nil, err
		}
		if omit {
			continue
		}
		if p := block.Paragraph; p != nil {
			if parentSafetyAuthoringPurpose(block, options, slot) {
				continue
			}
			parentIngredientRuns(p, options, recipeID, language)
			var combined strings.Builder
			for _, run := range p.Runs {
				combined.WriteString(run.Text)
			}
			if parentInternalParagraph(combined.String(), options) {
				continue
			}
			for ri := range p.Runs {
				text := parentNativeTargetText(p.Runs[ri].Text, options, slot, recipeID)
				text = parentIngredientIndexText(text, options, slot)
				text = parentGap(text)
				text = parentAnnotations(text, options, recipeID)
				for field, label := range parentFieldLabels {
					text = replaceParentToken(text, field, label)
				}
				if b := options.Book2; b != nil {
					for _, meal := range b.MealSections {
						for _, card := range meal.Recipes {
							for field := range card.SourceFields {
								if strings.HasSuffix(field, "_Adaptation_Rule") {
									text = replaceParentToken(text, field, "Adaptation guidance")
								}
							}
						}
					}
				}
				var err error
				if p.Runs[ri].Text, err = labels.clean(text, path); err != nil {
					return nil, err
				}
			}
		}
		if t := block.Table; t != nil {
			if err := validateParentRecordedTable(t, labels, path); err != nil {
				return nil, err
			}
			if block.Role == "safety-record" && len(t.Rows) == 2 && len(t.Rows[0]) == 4 {
				t.Rows[0][0] = t.Rows[0][1]
			}
			for ri := range t.Rows {
				if len(t.Rows[ri]) == 2 && t.Rows[ri][0] == "Derived formula" {
					t.Rows[ri][0] = "Nutrition calculation (derived)"
					t.Rows[ri][1] = parentNutritionFormula(t.Rows[ri][1])
				}
				for ci, text := range t.Rows[ri] {
					// Validation above rejects unresolved codes; recorded values are never labels.
					if parentRecordedCell(t, ri, ci) {
						continue
					}
					if label, ok := parentFieldLabels[text]; ok {
						text = label
					}
					if strings.HasPrefix(text, "ingredient_master ") && len(t.Rows[ri]) == 4 {
						text = "Ingredient"
					}
					if len(t.Rows[ri]) == 4 && ci == 3 && t.Rows[ri][2] == "Ingredient" {
						text = strings.Replace(text, "; food_group=", "; food group: ", 1)
					}
					if text == "Original recipe ID" || text == "Recipe ID" || text == "Source ID" || text == "SOP ID" {
						text = "Reference"
					}
					var err error
					if t.Rows[ri][ci], err = labels.clean(text, fmt.Sprintf("%s/row/%d/column/%d", path, ri, ci)); err != nil {
						return nil, err
					}
				}
			}
		}
		if block.Image != nil {
			if err := labels.check(block.Image.Alt, path+"/alt"); err != nil {
				return nil, err
			}
		}
		out = append(out, block)
	}
	return out, nil
}

func checkParentSourceBlock(block bookdocx.Block, labels *parentLabels, path string) error {
	if block.Paragraph != nil {
		var text strings.Builder
		for _, run := range block.Paragraph.Runs {
			text.WriteString(run.Text)
		}
		if err := labels.check(text.String(), path); err != nil {
			return err
		}
	}
	if block.Table != nil {
		for _, row := range block.Table.Rows {
			for _, text := range row {
				if err := labels.check(text, path); err != nil {
					return err
				}
			}
		}
	}
	if block.Image != nil {
		return labels.check(block.Image.Alt, path+"/alt")
	}
	return nil
}

func parentAnnotations(text string, options ReaderOptions, recipeID string) string {
	for _, item := range []struct {
		child ChildSummary
		meta  Metadata
	}{parentBook1Identity(options), parentBook2Identity(options)} {
		if text == fmt.Sprintf("For %s; release %s; generated %s.", item.child.DisplayName, item.meta.ReleaseID, item.meta.GenerationDate.Format("2006-01-02")) {
			return fmt.Sprintf("For %s; generated %s.", item.child.DisplayName, item.meta.GenerationDate.Format("2006-01-02"))
		}
	}
	if b := options.Book1; b != nil {
		for _, section := range b.Sections {
			if text == section.BlockID+": "+section.Title {
				return section.Title
			}
			for _, d := range section.Domains {
				if text == d.ID+": "+d.Domain {
					return d.Domain
				}
			}
			for _, illness := range section.Illness {
				if text == illness.ID+": "+illness.Situation {
					return illness.Situation
				}
			}
		}
	}
	if b := options.Book2; b != nil {
		for _, meal := range b.MealSections {
			for _, card := range meal.Recipes {
				if recipeID != "" && card.RecipeID != recipeID {
					continue
				}
				if text == fmt.Sprintf("%d. %s [%s]", card.Number, card.Title, card.RecipeID) {
					return card.Title
				}
				for i, ingredient := range card.Ingredients {
					if ingredient.SourceID == "" {
						continue
					}
					ordinal := ingredient.SourceOrdinal
					if ordinal == 0 {
						ordinal = i + 1
					}
					prefix := fmt.Sprintf("%d. %s [%s]: %s", ordinal, ingredient.Name, ingredient.SourceID, ingredient.Quantity)
					if text == prefix {
						return fmt.Sprintf("%d. %s: %s", ordinal, ingredient.Name, ingredient.Quantity)
					}
					prefix = ingredient.Name + " [" + ingredient.SourceID + "]: "
					if strings.HasPrefix(text, prefix) {
						return ingredient.Name + ": " + strings.TrimPrefix(text, prefix)
					}
				}
			}
		}
	}
	return text
}

func parentBook1Identity(options ReaderOptions) struct {
	child ChildSummary
	meta  Metadata
} {
	if options.Book1 != nil {
		return struct {
			child ChildSummary
			meta  Metadata
		}{options.Book1.Child, options.Book1.Metadata}
	}
	return struct {
		child ChildSummary
		meta  Metadata
	}{}
}

func parentBook2Identity(options ReaderOptions) struct {
	child ChildSummary
	meta  Metadata
} {
	if options.Book2 != nil {
		return struct {
			child ChildSummary
			meta  Metadata
		}{options.Book2.Child, options.Book2.Metadata}
	}
	return struct {
		child ChildSummary
		meta  Metadata
	}{}
}

func parentInternalParagraph(text string, options ReaderOptions) bool {
	if b := options.Book2; b != nil {
		for _, meal := range b.MealSections {
			for _, card := range meal.Recipes {
				if text == "Source: "+card.Source || text == "Immutable revision and source locator: B2-56, "+card.RecipeID || text == "Revision: "+card.RecipeVersion {
					return true
				}
				if c := card.SourceRevision; c != nil {
					for _, locator := range []string{"Archive SHA256: " + c.ArchiveSHA256, "Member SHA256: " + c.MemberSHA256, "Workbook: " + c.Workbook, fmt.Sprintf("Case %d; %s row %d; workbook %s", c.Case, c.Sheet, c.Row, c.Workbook)} {
						if text == locator {
							return true
						}
					}
				}
				if p := card.SourcePolicy; p != nil {
					if text == "Policy contract SHA256: "+p.ContractSHA256 || text == "Derived source contract: "+p.Version+"; provenance in B2-56." {
						return true
					}
				}
			}
		}
	}
	return false
}
