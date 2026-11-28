package book

import "github.com/madamgy/recipie/internal/bookdocx"

// Book 1 Content Master!H22 is an instruction to the author.
func parentSafetyAuthoringPurpose(block bookdocx.Block, options ReaderOptions, slot string) bool {
	if slot != "B2-06" || options.Book1 == nil || block.Source != "" || block.Paragraph == nil || block.Table != nil || block.Image != nil {
		return false
	}
	for _, section := range options.Book1.Sections {
		if section.BlockID == "B1-018" && section.Title == "Allergy & Safety" && section.Subtitle == "Personal safety page" && section.Purpose == "Make exclusions obvious" {
			return parentBook2Runs(block.Paragraph.Runs) == section.Purpose
		}
	}
	return false
}
