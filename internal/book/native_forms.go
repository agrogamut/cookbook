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

func nativeSectionRows(s Section) []bookdocx.Block {
	var blocks []bookdocx.Block
	var columns []string
	switch s.TemplateID {
	case "B1-DEV-01":
		columns = []string{"Domain", "Age-referenced skill from approved master", "Actual observation", "Observed date", "Concern / action"}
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
		} else if row.Note != "" {
			blocks = append(blocks, nativeText(row.Label+": "+row.Note))
		}
		rows = append(rows, values)
	}
	if len(rows) > 0 {
		blocks = append(blocks, nativeWritingTable(columns, rows, 0))
	}
	if s.TemplateID == "B1-GROWTH-01" || len(s.Growth) > 0 {
		rows = nil
		for _, row := range s.Growth {
			rows = append(rows, []string{row.MeasuredOn, row.WeightKg, row.HeightCm, row.HeadCircumCm, row.ZScores, row.Interpretation, row.MeasuredBy})
		}
		for range 3 {
			rows = append(rows, nil)
		}
		blocks = append(blocks, nativeWritingTable([]string{"Date", "Weight", "Height / length", "Head circumference", "Recorded z-scores", "Clinician note", "Measured by"}, rows, 0))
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
	if t.Alarm != "" {
		heading, body := nativeText("Warning: when this needs attention"), nativeText(t.Alarm)
		heading.Role, body.Role = "tracker-warning-heading", "tracker-warning-body"
		b = append(b, heading, body)
	}
	if t.Review != "" {
		b = append(b, nativeText("Who reviews this: "+t.Review))
	}
	if len(t.Columns) > 0 {
		b = append(b, nativeWritingTable(t.Columns, t.Prefilled, len(t.FlowRows())+len(t.TailRows())))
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
			b = append(b, nativeTable(row))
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
			for _, row := range meal.Rows {
				rows = append(rows, []string{row.Dish, "", row.Serving, ""})
			}
			b = append(b, nativeWritingTable([]string{"Dish (from Book 2)", "Usual time", "Amount", "Notes"}, rows, 0))
		}
	}
	if s.Stage.Facet == "approach" {
		b = append(b, nativeText("What happened at meals"), nativeWritingTable([]string{"Date", "What worked", "Food refused", "Behaviour at the meal"}, nil, 10))
	}
	return b
}
