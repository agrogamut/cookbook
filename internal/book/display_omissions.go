package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func validateReaderDisplayOmissions(content bookdocx.ReaderDocument) error {
	for _, node := range content.Nodes {
		if module := node.Module; module != nil {
			if err := module.Content.ValidateDisplayOmissions(module.Code); err != nil {
				return err
			}
		}
	}
	return nil
}

func projectReaderNotices(content bookdocx.ReaderDocument, labels *parentLabels) (bookdocx.ReaderDocument, error) {
	if err := validateReaderDisplayOmissions(content); err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	if content.Version != "" {
		for _, book := range []int{1, 2} {
			titles, err := bookdocx.ModuleTitles(book, content.Language, content.Version)
			if err != nil {
				return bookdocx.ReaderDocument{}, err
			}
			for code, title := range titles {
				labels.add(code, title)
			}
		}
	} else {
		for _, node := range content.Nodes {
			if node.Module == nil {
				continue
			}
			var title strings.Builder
			for _, paragraph := range node.Module.Title {
				title.WriteString(parentBook2Runs(paragraph.Runs))
			}
			labels.add(node.Module.Code, title.String())
		}
	}
	project := func(blocks []bookdocx.Block, slot string) ([]bookdocx.Block, error) {
		out := make([]bookdocx.Block, 0, len(blocks))
		for i, block := range blocks {
			if block.DisplayOmitted() {
				continue
			}
			if block.ProtectedNotice() {
				text, err := labels.clean(parentBook2Runs(block.Paragraph.Runs), slot)
				if err != nil {
					return nil, err
				}
				visible := nativeText(text)
				visible.Source, visible.Role = block.Source, block.Role
				if i > 0 && blocks[i-1].DisplayOmitted() {
					visible.Role = blocks[i-1].Role
				}
				block = visible
			}
			out = append(out, block)
		}
		return out, nil
	}
	out := content
	out.Nodes = append([]bookdocx.ReaderNode(nil), content.Nodes...)
	for i, node := range content.Nodes {
		if node.Module == nil {
			continue
		}
		module := *node.Module
		var err error
		module.Content.Blocks, err = project(module.Content.Blocks, module.Code)
		if err != nil {
			return bookdocx.ReaderDocument{}, err
		}
		module.Content.Entries = append([]bookdocx.Entry(nil), module.Content.Entries...)
		for j := range module.Content.Entries {
			entry := &module.Content.Entries[j]
			entry.Blocks, err = project(entry.Blocks, module.Code+"/entry/"+entry.ID)
			if err != nil {
				return bookdocx.ReaderDocument{}, err
			}
		}
		out.Nodes[i].Module = &module
	}
	return out, nil
}

func nativeAbsentText(code, text string) bookdocx.Block {
	blocks := nativeNoticeBlocks(bookdocx.NoticeOwner{Module: code}, "", text)
	if len(blocks) != 1 {
		panic("mixed generated notice requires its visible scope")
	}
	return blocks[0]
}

func nativeAbsentScope(code, text, scope string) []bookdocx.Block {
	blocks := nativeNoticeBlocks(bookdocx.NoticeOwner{Module: code}, "", text)
	if scope == "" && len(blocks) != 1 || scope != "" && (len(blocks) != 2 || parentBook2Runs(blocks[1].Paragraph.Runs) != scope) {
		panic("generated notice scope differs from its canonical source")
	}
	return blocks
}

func nativeNoticeBlocks(owner bookdocx.NoticeOwner, source, text string) []bookdocx.Block {
	id, date, found := bookdocx.GeneratedNoticeID(owner.Module, source, text)
	if !found {
		panic("unknown generated notice at " + owner.Module)
	}
	owner.Date = date
	blocks, err := bookdocx.NewGeneratedNotice(id, owner)
	if err != nil {
		panic(err)
	}
	return blocks
}

func nativeNoticeSource(code string, block bookdocx.Block) bookdocx.Block {
	blocks := nativeNoticeBlocks(bookdocx.NoticeOwner{Module: code}, block.Source, parentBook2Runs(block.Paragraph.Runs))
	if len(blocks) != 1 {
		panic("mixed source notice requires its visible scope")
	}
	return blocks[0]
}

func generatedGapIsAbsent(code, text string) bool {
	if text == "" {
		return false
	}
	if text == absentModuleGaps[code] {
		return true
	}
	for _, ids := range absentProviderModules[code] {
		if text == "No applicable provider content was assembled from "+strings.Join(ids, ", ")+" for this child's recorded age and profile." {
			return true
		}
	}
	if text == absentGeneratedGaps[code] {
		return true
	}
	if code == "B1-49" && text == plannerMissing {
		return true
	}
	if meals := absentMealCategories[code]; meals != "" && text == "No eligible recipe was selected from the source meal categories "+meals+" for this child." {
		return true
	}
	if category := absentFoodGroups[code]; category != "" && text == "Selected source ingredients have no verified "+category+" group crosswalk. Their original names and occurrence IDs remain in modules B2-44 and B2-54." {
		return true
	}
	if target := absentRecipeTargets[code]; target != "" && text == "No explicit selected-recipe category mapping for "+target+" has been recorded. Ingredient names and unverified nutrient estimates are not used to infer that category." {
		return true
	}
	for number, subject := range nativeBeverageSubjects() {
		if code == fmt.Sprintf("B2-%02d", number) && text == fmt.Sprintf("No eligible selected beverage records or dedicated source master support %q.", subject) {
			return true
		}
	}
	return false
}

func displayLabel(label, value string) string {
	if displayText(value) == "" {
		return ""
	}
	return label + value
}

func nativeLabeledText(label, value string) bookdocx.Block {
	return nativeText(displayLabel(label, value))
}

func nativeGapBlock(code, text string) bookdocx.Block {
	if generatedGapIsAbsent(code, text) {
		return nativeAbsentText(code, text)
	}
	return nativeText(text)
}

func nativeGapBlocks(code, text string) []bookdocx.Block {
	for _, rule := range absentScopeParagraphs[code] {
		if text == rule.Source {
			return nativeAbsentScope(code, text, rule.Display)
		}
	}
	return []bookdocx.Block{nativeGapBlock(code, text)}
}

var absentScopeParagraphs = map[string][]parentBook2Text{
	"B1-17": {
		{"Selected recipes retain their source serving grams in Book 2's recipe cards. Household-measure conversions, cooked yields and child-specific portion prescriptions are unavailable.", "Selected recipes retain their source serving grams in Book 2's recipe cards."},
		{"Selected recipes retain their source serving grams in Book 2's recipe cards. Recipe-specific household-measure conversions, cooked yields and child-specific portion prescriptions are unavailable.", "Selected recipes retain their source serving grams in Book 2's recipe cards."},
	},
	"B1-05": {{"Birth details, medical reports and medicine records are not collected by this profile.", ""}},
	"B1-19": {{"These are selected meal categories, not a timed daily feeding schedule. No clock times were recorded.", "These are selected meal categories, not a timed daily feeding schedule."}},
	"B1-22": {{"Travel and festival plans are not recorded; school-tiffin entries appear only when selected from their source meal category.", ""}},
	"B1-52": {{"Recorded flags are not a specialist plan. No structured clinician-authored diet, fluid or treatment plan was recorded.", "Recorded flags are not a specialist plan."}},
	"B1-55": {{"This is the provider's reference schedule. No administered vaccination dates, doses or clinician catch-up plan were recorded.", "This is the provider's reference schedule."}},
	"B1-60": {{"Structured medicine doses, laboratory results and appointment dates are not recorded.", ""}},
}

var absentGeneratedGaps = map[string]string{
	"B1-10": whoChartGap,
	"B1-20": "No approved seven-day assignment of these selected recipes to dates or meals was supplied.",
	"B1-21": "No four-week rotation, repetition limits or dated meal assignments were supplied.",
	"B1-39": observationInputGap,
	"B1-49": plannerScheduleGap,
	"B1-52": "No chronic-condition or specialist treatment plan was recorded.",
	"B1-60": "No structured clinical-history, medicine, laboratory-result or visit-record fields were supplied.",
	"B1-61": parentBook1FAQSourceGap,
	"B1-62": "No parent questions or consultation notes were recorded. Writing areas remain blank.",
	"B2-06": "No applicable provider allergen guide was assembled.",
	"B2-34": "No validated allergy-specific ingredient substitutions or replacement quantities were supplied.",
	"B2-49": "No validated substitution table or equivalent quantities were supplied for the selected recipes.",
	"B2-50": "No approved seven-day recipe schedule was recorded. The selected-recipe index does not assign days.",
	"B2-51": "No approved four-week recipe rotation or repetition policy was supplied.",
	"B2-52": "No approved beverage rotation or dated beverage schedule was supplied.",
	"B2-53": "No dated acceptance, exposure or reaction observations were supplied. Tracking cells remain blank.",
	"B2-55": parentBook1FAQSourceGap,
}

var absentMealCategories = map[string]string{
	"B2-09": "Breakfast", "B2-10": "Mid-morning", "B2-11": "Lunch", "B2-12": "School Tiffin", "B2-13": "Evening snack, Snack", "B2-14": "Dinner",
}

var absentFoodGroups = map[string]string{
	"B2-16": "rice, cereal or millet", "B2-17": "dal, pulse or soy", "B2-18": "vegetable or fruit", "B2-19": "milk or milk alternative", "B2-20": "egg", "B2-21": "fish", "B2-22": "chicken or mutton",
}

var absentRecipeTargets = map[string]string{
	"B2-23": "growth or energy", "B2-24": "protein", "B2-25": "iron", "B2-26": "calcium or bone", "B2-27": "fibre or bowel", "B2-29": "fever or poor intake", "B2-30": "diarrhoea or vomiting", "B2-31": "constipation",
}

var absentProviderModules = map[string][][]string{
	"B1-07": {{"B1-018"}}, "B1-08": {{"B1-008"}}, "B1-09": {{"B1-003"}}, "B1-11": {{"B1-003"}},
	"B1-13": {{"B1-003"}}, "B1-14": {{"B1-NUTRITION-01"}}, "B1-15": {{"B1-NUTRITION-01"}}, "B1-16": {{"B1-005"}},
	"B1-25": {{"B1-005"}}, "B1-26": {{"B1-008"}}, "B1-27": {{"B1-008", "B1-027"}}, "B1-28": {{"B1-007"}},
	"B1-29": {{"B1-007", "B1-019"}}, "B1-30": {{"B1-007"}}, "B1-31": {{"B1-014"}}, "B1-32": {{"B1-011"}},
	"B1-33": {{"B1-012"}}, "B1-34": {{"B1-029"}}, "B1-35": {{"B1-029"}}, "B1-36": {{"B1-028"}},
	"B1-37": {{"B1-023"}}, "B1-38": {{"B1-023"}}, "B1-40": {{"B1-017", "B1-024"}}, "B1-41": {{"B1-023"}},
	"B1-43": {{"B1-026"}}, "B1-44": {{"B1-026"}}, "B1-46": {{"B1-026"}}, "B1-47": {{"B1-025"}}, "B1-48": {{"B1-025"}},
	"B1-50": {{"B1-015", "B1-016"}}, "B1-51": {{"B1-NUTRITION-01"}}, "B1-53": {{"B1-016"}}, "B1-54": {{"B1-012", "B1-018"}},
	"B1-55": {{"B1-009"}}, "B1-56": {{"B1-010"}}, "B1-58": {{"B1-018"}},
	"B1-59": {{"B1-019", "B1-020", "B1-021", "B1-031"}, {"B1-020", "B1-021", "B1-031"}}, "B1-63": {{"B1-022"}},
}
