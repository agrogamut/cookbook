package book

import (
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

// Recorded values are not identifiers to resolve, even when an alias happens to match.
func validateParentRecordedOptions(options ReaderOptions, labels *parentLabels) error {
	check := func(slot string, values ...string) error {
		for _, value := range values {
			if err := labels.check(value, "recorded/"+slot); err != nil {
				return err
			}
		}
		return nil
	}
	identity := func(slot string, child ChildSummary, credits []CreditRow) error {
		if err := check(slot+"/child", child.DisplayName, child.DateOfBirth, child.Sex, child.Language, child.MeasuredOn); err != nil {
			return err
		}
		for _, value := range []*string{child.WeightKg, child.HeightCm} {
			if value != nil {
				if err := check(slot+"/measurement", *value); err != nil {
					return err
				}
			}
		}
		for i, credit := range credits {
			if err := check(fmt.Sprintf("%s/credit/%d", slot, i), credit.Name, credit.Role); err != nil {
				return err
			}
		}
		return nil
	}
	if book := options.Book1; book != nil {
		if err := identity("book1", book.Child, book.SignoffCredits); err != nil {
			return err
		}
		for si, section := range book.Sections {
			for ri, row := range section.Rows {
				slot := fmt.Sprintf("book1/section/%d/row/%d", si, ri)
				if err := check(slot+"/note", row.Note); err != nil {
					return err
				}
				if section.TemplateID == "B1-PROFILE-01" {
					if err := check(slot+"/profile", row.Label); err != nil {
						return err
					}
				}
			}
			for ri, row := range section.Growth {
				if err := check(fmt.Sprintf("book1/section/%d/growth/%d", si, ri), row.MeasuredOn, row.WeightKg, row.HeightCm, row.HeadCircumCm, row.ZScores, row.Interpretation, row.MeasuredBy); err != nil {
					return err
				}
			}
		}
	}
	if book := options.Book2; book != nil {
		return identity("book2", book.Child, book.SignoffCredits)
	}
	return nil
}

func parentRecordedField(label string) bool {
	switch label {
	case "Recorded growth target", "Recorded target date", "Recorded measurement plan", "Recorded by", "Recorded source":
		return true
	case "Name", "Child", "Printed name", "Examining doctor", "Doctor", "Measured by",
		"Date of birth", "Age in completed months", "Recorded language", "Region",
		"Weight", "Height / length", "Head circumference", "Recorded z-scores", "Clinician note", "Recorded note",
		"Recorded value", "Class", "Personalized summary", "Actual observation", "Observed date", "Concern / action",
		"Given date & time", "Brand / batch", "Reaction / note", "Next due",
		"Clinical finding", "Medicine", "Dose", "Frequency", "Duration", "Instruction",
		"Nutrition & home advice", "Recommendation", "Review date", "Next appointment",
		"Reports reviewed on", "Registration no.", "Signature", "Date":
		return true
	}
	return false
}

func parentRecordedCell(table *bookdocx.Table, row, column int) bool {
	values := table.Rows[row]
	return !table.Header && len(values) == 2 && column == 1 && parentRecordedField(values[0]) ||
		row > 0 && column < len(table.Rows[0]) && parentRecordedField(table.Rows[0][column])
}

func validateParentRecordedTable(table *bookdocx.Table, labels *parentLabels, slot string) error {
	for ri, row := range table.Rows {
		for ci, value := range row {
			if parentRecordedCell(table, ri, ci) {
				if err := labels.check(value, fmt.Sprintf("%s/recorded/row/%d/column/%d", slot, ri, ci)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
