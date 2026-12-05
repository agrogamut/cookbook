package book

import (
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func nativeSignoff(child ChildSummary, meta Metadata, credits []CreditRow) []bookdocx.Block {
	if len(credits) == 0 {
		return nil
	}
	b := []bookdocx.Block{nativeText("Sign-off"), nativeText(fmt.Sprintf("For %s; release %s; generated %s.", child.DisplayName, meta.ReleaseID, meta.GenerationDate.Format("2006-01-02")))}
	for _, credit := range credits {
		heading := nativeText(credit.Role)
		table := nativeWritingTable([]string{"Printed name", "Signature", "Date"}, [][]string{{credit.Name, "", ""}}, 0)
		heading.Role, table.Role = "signoff-heading", "signoff-table"
		b = append(b, heading, table)
	}
	return b
}

func nativePrescription(b Book1) []bookdocx.Block {
	if b.Metadata.PrescriptionPhoto != nil {
		return nil
	}
	blocks := []bookdocx.Block{
		nativeText("Prescription & Recommendation"),
		nativeText("Personalised clinical note and follow-up sheet, for " + b.Child.DisplayName + ". To be completed by the examining doctor."),
		nativeWritingTable([]string{"Child", "Date of birth", "Age", "Examining doctor"}, [][]string{{b.Child.DisplayName, b.Child.DateOfBirth, b.Child.AgeLabel, ""}}, 0),
		nativeWritingTable([]string{"Clinical finding"}, nil, 3),
		nativeText("Prescription"),
		nativeWritingTable([]string{"Medicine", "Dose", "Frequency", "Duration", "Instruction"}, nil, 4),
		nativeText("Priority recommendations"),
	}
	blocks[0].Role, blocks[1].Role = "intro-heading", "intro-body"
	blocks[4].Role, blocks[5].Role = "writing-heading", "writing-table"
	var rows [][]string
	for _, label := range prescriptionPriorities {
		rows = append(rows, []string{label, ""})
	}
	blocks = append(blocks, nativeWritingTable([]string{"Priority", "Recommendation"}, rows, 0),
		nativeWritingTable([]string{"Nutrition & home advice"}, nil, 3),
		nativeWritingTable([]string{"Review date", "Next appointment", "Reports reviewed on"}, nil, 1),
		nativeWritingTable([]string{"Doctor", "Signature", "Registration no.", "Date"}, nil, 1))
	return blocks
}

func nativeWritingHeading(label string, table bookdocx.Block) []bookdocx.Block {
	heading := nativeText(label)
	heading.Role, table.Role = "writing-heading", "writing-table"
	return []bookdocx.Block{heading, table}
}

func nativeSectionRows(s Section) []bookdocx.Block {
	if s.TemplateID == recordedGrowthPlanID {
		var rows [][]string
		for _, row := range s.Rows {
			rows = append(rows, []string{row.Label, row.Note})
		}
		if len(rows) == 0 {
			return nil
		}
		return []bookdocx.Block{nativeFields(rows...)}
	}
	s.Rows = displaySectionRows(s)
	if s.TemplateID == "B1-NUTRITION-01" || s.TemplateID == "B1-DATAQUALITY-01" {
		var references []bookdocx.Block
		headers := []string{"Domain", "Guidance"}
		if s.TemplateID == "B1-DATAQUALITY-01" {
			headers = []string{"Field", "Status"}
		}
		table := nativeFields(headers)
		table.Table.Header = true
		for _, row := range s.Rows {
			if displayText(row.Reference) != "" {
				references = append(references, nativeTable([]string{row.Label, row.Reference, row.Note}))
				continue
			}
			table.Table.Rows = append(table.Table.Rows, []string{row.Label, row.Note})
		}
		return append([]bookdocx.Block{table}, references...)
	}
	var blocks []bookdocx.Block
	var columns []string
	switch s.TemplateID {
	case "B1-DEV-01":
		columns = []string{"Domain", "Age-referenced skill", "Actual observation", "Observed date", "Concern / action"}
	case "B1-VAX-01":
		columns = []string{"Age / due", "Vaccine", "Given date & time", "Brand / batch", "Reaction / note", "Next due"}
	case "B1-PROFILE-01":
		columns = []string{"Current profile", "Personalized summary"}
	}
	var rows [][]string
	for _, row := range s.Rows {
		if len(columns) == 0 {
			blocks = append(blocks, nativeTable([]string{row.Label, row.Reference, row.Note}))
			continue
		}
		values := []string{row.Label, row.Reference}
		if s.TemplateID == "B1-PROFILE-01" {
			values[1] = row.Note
		} else if s.TemplateID == "B1-DEV-01" && row.Note != "" {
			values[0] += "\n" + row.Note
		} else if row.Note != "" {
			blocks = append(blocks, nativeText(row.Label+": "+row.Note))
		}
		rows = append(rows, values)
	}
	if len(rows) > 0 {
		table := nativeWritingTable(columns, rows, 0)
		if s.TemplateID == "B1-DEV-01" {
			table.Table.Widths = []int{23, 28, 19, 14, 16}
		} else if s.TemplateID == "B1-VAX-01" {
			table.Table.Widths = []int{13, 29, 17, 17, 13, 11}
		}
		blocks = append(blocks, table)
	}
	if s.TemplateID == "B1-GROWTH-01" || len(s.Growth) > 0 {
		rows = nil
		for _, row := range s.Growth {
			rows = append(rows, []string{row.MeasuredOn, row.WeightKg, row.HeightCm, row.HeadCircumCm, row.ZScores, row.Interpretation, row.MeasuredBy})
		}
		for range 3 {
			rows = append(rows, nil)
		}
		table := nativeWritingTable([]string{"Date", "Weight", "Height / length", "Head circumference", "Recorded z-scores", "Recorded note", "Measured by"}, rows, 0)
		if s.BlockID == "B1-003" {
			table.Table.Widths = []int{16, 10, 11, 20, 13, 17, 13}
		}
		blocks = append(blocks, table)
	}
	return blocks
}

func nativeWritingTable(columns []string, rows [][]string, blankRows int) bookdocx.Block {
	table := &bookdocx.Table{Header: true, Writable: true, Rows: [][]string{append([]string(nil), columns...)}}
	for _, values := range rows {
		row := make([]string, len(columns))
		copy(row, values)
		table.Rows = append(table.Rows, row)
	}
	if len(rows) == 0 {
		for range blankRows {
			table.Rows = append(table.Rows, make([]string, len(columns)))
		}
	}
	if len(columns) > 7 {
		// Preserve wide source forms as numbered records instead of shrinking writing cells.
		wide := &bookdocx.Table{Header: true, Writable: true, Rows: [][]string{{"Row", "Field", "Recorded value"}}}
		for i, values := range table.Rows[1:] {
			for j, label := range columns {
				wide.Rows = append(wide.Rows, []string{fmt.Sprint(i + 1), label, values[j]})
			}
		}
		table = wide
	}
	return bookdocx.Block{Table: table}
}

func nativeTracker(t TrackerSpec) []bookdocx.Block {
	b := []bookdocx.Block{nativeText(t.Title + ": " + t.Parameter), nativeText(t.Reference), nativeText(t.Frequency)}
	b[0].Role, b[1].Role, b[2].Role = "intro-heading", "intro-body", "intro-body"
	if t.Alarm != "" {
		heading, body := nativeText("Warning: when this needs attention"), nativeText(t.Alarm)
		heading.Role, body.Role = "tracker-warning-heading", "tracker-warning-body"
		b = append(b, heading, body)
	}
	if t.Review != "" {
		b = append(b, nativeText("Who reviews this: "+t.Review))
	}
	if len(t.Columns) > 0 {
		table := nativeWritingTable(t.Columns, t.Prefilled, len(t.FlowRows())+len(t.TailRows()))
		if len(t.Columns) <= 7 {
			table.Table.Widths = append([]int(nil), t.Widths...)
		}
		b = append(b, table)
	}
	return b
}

func nativeStageDetails(s Section) []bookdocx.Block {
	r := s.Stage.Current
	b := []bookdocx.Block{nativeText(r.DisplayAge)}
	var rows [][]string
	switch s.Stage.Facet {
	case "target":
		rows = [][]string{{"Feeding phase", r.Phase}, {"Variety", r.VarietyRule}, {"Animal-source foods", r.AnimalSourceRule}, {"Fruit and vegetables", r.FruitVegRule}, {"Honey", r.HoneyRule}, {"Salt and sugar", r.SaltSugar}, {"Warning: choking safety at this age", r.ChokingRisk}, {"Warning: choking safety at this age", r.ChokingControl}, {"Warning: this cannot be relaxed", r.HardExclusion}, {"Note: when to contact the clinician", r.EscalationTriggers}}
	case "schedule":
		rows = [][]string{{"Meals, if breastfed", r.BreastfedMeals}, {"Snacks, if breastfed", r.BreastfedSnacks}, {"Meals, if not breastfed", r.NonBreastfedMeals}, {"Meal consistency", r.ConsistencyRule}, {"Utensils and hygiene", r.HygieneRule}}
	case "approach":
		rows = [][]string{{"Caregiver's role", r.CaregiverMode}, {"Finger food", r.FingerFood}, {"Family food", r.FamilyFood}}
	case "comparison":
		table := &bookdocx.Table{Header: true, Rows: [][]string{{"Stage", "Age", "Meals", "Texture", "Self-feeding", "Variety"}}}
		for _, stage := range []*AgeStage{s.Stage.Prev, r, s.Stage.Next} {
			if stage != nil {
				table.Rows = append(table.Rows, []string{stage.StageCode, stage.DisplayAge, stage.NonBreastfedMeals, stage.TextureMinimum, stage.SelfFeeding, stage.VarietyRule})
			}
		}
		b = append(b, bookdocx.Block{Table: table})
	}
	for _, row := range rows {
		if row[1] != "" {
			b = append(b, nativeFields(row))
		}
	}
	if s.Stage.Facet == "schedule" && s.RecipeHold == nil {
		b = append(b, nativeText("This week's plan"))
		if len(s.WeeklyMealPlan) == 0 {
			b = append(b, nativeWritingTable([]string{"Meal", "Usual time", "Dish (from Book 2)", "Amount", "Notes"}, nil, 8))
		}
		for _, meal := range s.WeeklyMealPlan {
			b = append(b, nativeText(meal.Title))
			var rows [][]string
			occurrences := map[int][]bookdocx.RecipeOccurrence{}
			for i, row := range meal.Rows {
				rows = append(rows, []string{row.Dish, "", row.Serving, ""})
				occurrence := missingRecipeOccurrence("")
				if row.Reference != nil {
					occurrence = referenceOccurrence(*row.Reference)
				}
				occurrences[i+1] = []bookdocx.RecipeOccurrence{occurrence}
			}
			table := nativeWritingTable([]string{"Dish (from Book 2)", "Usual time", "Amount", "Notes"}, rows, 0)
			table.Table.RecipeOccurrences = occurrences
			b = append(b, table)
		}
	}
	if s.Stage.Facet == "approach" {
		b = append(b, nativeWritingHeading("What happened at meals", nativeWritingTable([]string{"Date", "What worked", "Food refused", "Behaviour at the meal"}, nil, 10))...)
	}
	return b
}
