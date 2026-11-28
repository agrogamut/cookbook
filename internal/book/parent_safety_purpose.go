package book

import (
	"reflect"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const safetyAuthoringTopics = "Declared allergies, unsafe forms, substitutions, cross-contact note, choking/food-safety rules"

func exactSafetyAuthoringSection(section Section) bool {
	return section.BlockID == "B1-018" && section.Title == "Allergy & Safety" && section.Subtitle == "Personal safety page" && section.Purpose == "Make exclusions obvious"
}

// Book 1 Content Master!H22 is an instruction to the author.
func parentSafetyAuthoringPurpose(block bookdocx.Block, options ReaderOptions, slot string) bool {
	if (slot != "B2-06" && slot != "B1-07" && slot != "B1-54" && slot != "B1-58") || options.Book1 == nil || block.Source != "" || block.Paragraph == nil || block.Table != nil || block.Image != nil {
		return false
	}
	for _, section := range options.Book1.Sections {
		if !exactSafetyAuthoringSection(section) {
			continue
		}
		text := parentBook2Runs(block.Paragraph.Runs)
		if text == section.Purpose {
			return true
		}
		if reflect.DeepEqual(section.Covers, splitDeclared(safetyAuthoringTopics)) {
			for _, topic := range section.Covers {
				if text == topic {
					return true
				}
			}
		}
		if section.Safety != nil {
			if text == "Confirmed: " && len(section.Safety.Confirmed) == 0 {
				return true
			}
			if text == "Suspected: " && len(section.Safety.Suspected) == 0 {
				return true
			}
		}
	}
	return false
}

func parentLegacySafetyMetadata(book Book1) Book1 {
	if book.Metadata.Language != "en" {
		return book
	}
	book.Sections = append([]Section(nil), book.Sections...)
	for i := range book.Sections {
		section := &book.Sections[i]
		if !exactSafetyAuthoringSection(*section) {
			continue
		}
		section.Purpose = ""
		if reflect.DeepEqual(section.Covers, splitDeclared(safetyAuthoringTopics)) {
			section.Covers = nil
		}
	}
	return book
}
