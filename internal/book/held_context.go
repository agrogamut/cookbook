package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

const heldStageReferenceScope = "General age-stage reference. These rows do not establish this child's prescribed texture or swallowing clearance."

var heldScheduleSources = map[string]struct{ SHA, Paragraph, Purpose, Text string }{
	"en": {"04ac1c951c0600fc77918a761b39314281822f08e889e96dcaa0ece333376dc7", "p41", "Purpose", "Provide practical schedules linked to Book 2."},
	"bn": {"6ecb9a89f356d6c3bb6472f50d0bb592bc8d324c8965130b1bfd79bfbee7bd70", "p39", "উদ্দেশ্য", "বই 2 কোড যুক্ত বাস্তব খাদ্য ও পানীয়ের সময়সূচি দেওয়া।"},
	"hi": {"685083a537341614c85c158d241d97d0c1a01e2225f58e3eaea4ff208ffbd7cf", "p39", "उद्देश्य", "पुस्तक 2 के स्थायी संकेतों से जुड़ी व्यावहारिक समय-सारणी देना।"},
}

func heldStageScope(stage *AgeStage) string {
	age := "Source age range not available."
	if stage.StageCode != "" && stage.DisplayAge != "" {
		age = fmt.Sprintf("%s (%d-%d months).", stage.DisplayAge, stage.AgeFrom, stage.AgeTo)
	}
	status := "Source status not available."
	if stage.ReviewStatus != "" {
		status = "Source status: " + stage.ReviewStatus
	}
	return strings.Join([]string{heldStageReferenceScope, stage.StageName, age, status}, " ")
}

func parentSectionContext(s Section) Section {
	if s.BlockID == "B1-001" && s.Purpose == "Create child's personalized opening profile" &&
		strings.Join(s.Covers, "\x00") == "Child name\x00DOB\x00age\x00sex\x00location\x00language\x00family food pattern\x00school/activity context" {
		s.Purpose, s.Covers = "", nil
	}
	if s.BlockID == "B1-002" && s.Purpose == "Translate consultation into measurable goals" &&
		strings.Join(s.Covers, "\x00") == "Top 3\u20135 goals\x00priority problems\x00follow-up date\x00who approved the plan" {
		s.Purpose, s.Covers = "", nil
	}
	if s.BlockID == "B1-007" && s.Subtitle == "Responsive feeding" && s.Purpose == "Guide HOW parents feed, not just what" &&
		strings.Join(s.Covers, "\x00") == "Hunger/satiety cues\x00low-pressure feeding\x00repeated exposure\x00family mealtime approach" {
		s.Purpose = ""
	}
	if s.BlockID == "B1-013" && s.Subtitle == "What to monitor now" && s.Purpose == "Place age-relevant monitoring beside reference/normal parameter" &&
		strings.Join(s.Covers, "\x00") == "Age-specific table: domain/parameter\x00reference expectation\x00child's actual\x00parent note\x00when concerning" {
		s.Purpose, s.Covers = "", nil
	}
	if s.BlockID == "B1-025" && s.Subtitle == "Sleep habits and sleep-quality monitoring" && s.Purpose == "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding" &&
		strings.Join(s.Covers, "\x00") == "Bedtime/wake routine\x00naps when age-relevant\x00sleep environment\x00screen-before-bed habit\x00night waking\x00snoring/mouth breathing and daytime sleepiness" {
		s.Purpose = ""
	}
	if s.BlockID == "B1-022" && s.Subtitle == "Evidence/version page" && s.Purpose == "Make commercial book auditable" &&
		strings.Join(s.Covers, "\x00") == "Guideline/version list\x00generation date\x00reviewer names/roles\x00limitations\x00emergency disclaimer" {
		s.Subtitle, s.Purpose, s.Covers = "", "", nil
	}
	if s.BlockID == "B1-DATAQUALITY-01" && s.Purpose == "What this book actually has on file for this child, checked against the stored record rather than assumed." {
		s.Purpose = "Information included in the profile used to generate this copy."
	}
	if s.RecipeHold != nil && s.BlockID == "B1-NUTRITION-01" {
		const prefix = "Ranked against the "
		const suffix = " -- the same rubric this child's Book 2 recipes are scored against, so the two books agree on what \"a good recipe for this child\" means."
		if strings.HasPrefix(s.Purpose, prefix) && strings.HasSuffix(s.Purpose, suffix) {
			s.Purpose = parentTargetMarkerText("Nutrition reference: " + strings.TrimSuffix(strings.TrimPrefix(s.Purpose, prefix), suffix) + ".")
		}
	}
	return s
}

func validateParentOpeningSources(book *Book1, required bool) error {
	if book == nil {
		return nil
	}
	for _, section := range book.Sections {
		if !required && section.Purpose == "" && len(section.Covers) == 0 && (section.BlockID != "B1-022" || section.Subtitle == "") {
			continue
		}
		switch section.BlockID {
		case "B1-001":
			if section.Purpose != "Create child's personalized opening profile" || strings.Join(section.Covers, "\x00") != "Child name\x00DOB\x00age\x00sex\x00location\x00language\x00family food pattern\x00school/activity context" {
				return fmt.Errorf("Book 1 opening profile source is unavailable or changed")
			}
		case "B1-002":
			if section.Purpose != "Translate consultation into measurable goals" || strings.Join(section.Covers, "\x00") != "Top 3\u20135 goals\x00priority problems\x00follow-up date\x00who approved the plan" {
				return fmt.Errorf("Book 1 consultation source is unavailable or changed")
			}
		case "B1-007":
			if section.Subtitle != "Responsive feeding" || section.Purpose != "Guide HOW parents feed, not just what" || strings.Join(section.Covers, "\x00") != "Hunger/satiety cues\x00low-pressure feeding\x00repeated exposure\x00family mealtime approach" {
				return fmt.Errorf("Book 1 feeding approach source is unavailable or changed")
			}
		case "B1-013":
			if section.Subtitle != "What to monitor now" || section.Purpose != "Place age-relevant monitoring beside reference/normal parameter" || strings.Join(section.Covers, "\x00") != "Age-specific table: domain/parameter\x00reference expectation\x00child's actual\x00parent note\x00when concerning" {
				return fmt.Errorf("Book 1 monitoring outline source is unavailable or changed")
			}
		case "B1-025":
			if section.Subtitle != "Sleep habits and sleep-quality monitoring" || section.Purpose != "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding" || strings.Join(section.Covers, "\x00") != "Bedtime/wake routine\x00naps when age-relevant\x00sleep environment\x00screen-before-bed habit\x00night waking\x00snoring/mouth breathing and daytime sleepiness" {
				return fmt.Errorf("Book 1 sleep outline source is unavailable or changed")
			}
		case "B1-022":
			if section.Subtitle != "Evidence/version page" || section.Purpose != "Make commercial book auditable" || strings.Join(section.Covers, "\x00") != "Guideline/version list\x00generation date\x00reviewer names/roles\x00limitations\x00emergency disclaimer" {
				return fmt.Errorf("Book 1 reference outline source is unavailable or changed")
			}
		}
	}
	return nil
}

func nativeHeldSection(s Section, blocks []bookdocx.Block) []bookdocx.Block {
	if s.RecipeHold == nil || s.BlockID != "B1-006" {
		return blocks
	}
	// The source introduction specifies a recipe schedule, not the retained age reference.
	intro := 1
	for _, text := range append([]string{s.Subtitle, s.Purpose}, s.Covers...) {
		if text != "" {
			intro++
		}
	}
	return blocks[intro:]
}

func heldComparisonStages(page *StagePage) []*AgeStage {
	var out []*AgeStage
	for _, stage := range []*AgeStage{page.Prev, page.Current, page.Next} {
		if stage != nil {
			out = append(out, stage)
		}
	}
	return out
}

func heldComparisonRows(stage *AgeStage) [][]string {
	return [][]string{{"Stage", stage.StageName}, {"Age", stage.DisplayAge}, {"Meals, if not breastfed", stage.NonBreastfedMeals}, {"Texture", stage.TextureMinimum}, {"Self-feeding", stage.SelfFeeding}, {"Variety", stage.VarietyRule}}
}

func nativeHeldStage(s Section, blocks []bookdocx.Block) []bookdocx.Block {
	if s.RecipeHold == nil {
		return blocks
	}
	var out []bookdocx.Block
	var rows [][]string
	appendTable := func(stage *AgeStage, values [][]string) {
		if len(values) == 0 {
			return
		}
		heading, table := nativeText(heldStageScope(stage)), nativeTable(values...)
		heading.Role, table.Role = "stage-heading", "stage-table"
		out = append(out, heading, table)
	}
	flush := func() { appendTable(s.Stage.Current, rows); rows = nil }
	for _, block := range blocks {
		if block.Role == "stage-heading" {
			continue
		}
		if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == s.Stage.Current.DisplayAge {
			continue
		}
		if table := block.Table; table != nil && !table.Writable {
			if table.Header && s.Stage.Facet == "comparison" {
				flush()
				for _, stage := range heldComparisonStages(s.Stage) {
					appendTable(stage, heldComparisonRows(stage))
				}
				continue
			}
			rows = append(rows, table.Rows...)
			continue
		}
		flush()
		out = append(out, block)
	}
	flush()
	return out
}

func parentLegacyContext(model any) any {
	switch b := model.(type) {
	case *Book1:
		return parentLegacyContext(*b)
	case Book1:
		b.Sections = append([]Section(nil), b.Sections...)
		for i, s := range b.Sections {
			if b.RecipeHold != nil {
				s.RecipeHold = b.RecipeHold
			}
			s = parentSectionContext(s)
			if s.RecipeHold != nil && s.BlockID == "B1-006" {
				s.Title = "General age-stage reference"
				s.Subtitle, s.Purpose, s.Covers = "", s.RecipeHold.Message, nil
			}
			b.Sections[i] = s
		}
		return b
	}
	return model
}

func heldSafetyText(text string) string {
	text = strings.TrimSuffix(text, " The specific rules below are how those habits apply to this book's recipes.")
	return strings.Replace(text, "Food-safety practice behind every recipe in this book, drawn from", "Food-safety practice drawn from", 1)
}

func prepareParentHeldContext(doc *bookdocx.ReaderDocument) error {
	held := false
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil && m.Code == fmt.Sprintf("B%d-03", doc.Book) {
			for _, block := range m.Content.Blocks {
				if block.Source == "" && block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == models.SwallowingReviewMessage {
					held = true
				}
			}
		}
	}
	if !held {
		return nil
	}
	source, ok := heldScheduleSources[doc.Language]
	if doc.Book != 1 || !ok || doc.Version != "v1" {
		return nil
	}
	prefix := "master/book1/" + doc.Language + "/v1/"
	omit := func(p *bookdocx.ReaderParagraph) error {
		want := map[string]string{
			prefix + source.Paragraph: source.Purpose + "  " + source.Text,
			prefix + "t1/r6/c3/p1":    source.Text,
		}[p.SourceSlot]
		if want == "" {
			return nil
		}
		if doc.TemplateSHA256 != source.SHA || parentBook2Runs(p.Runs) != want {
			return fmt.Errorf("held schedule source changed at %s", p.SourceSlot)
		}
		parentBook2Replace(&p.Runs, "")
		return nil
	}
	for _, node := range doc.Nodes {
		if node.Paragraph != nil {
			if err := omit(node.Paragraph); err != nil {
				return err
			}
		}
		if table := node.Table; table != nil {
			for ri := range table.Rows {
				for ci := range table.Rows[ri].Cells {
					for pi := range table.Rows[ri].Cells[ci] {
						if err := omit(&table.Rows[ri].Cells[ci][pi]); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}
