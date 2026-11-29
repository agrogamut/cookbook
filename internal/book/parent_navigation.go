package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func prepareParentNavigation(content *bookdocx.ReaderDocument, labels *parentLabels, current bool) error {
	if content.Version != "" {
		if content.Book != 1 && content.Book != 2 {
			return fmt.Errorf("parent navigation requires book 1 or 2")
		}
		books := []int{3 - content.Book}
		if current {
			books = append(books, content.Book)
		}
		for _, book := range books {
			titles, err := bookdocx.ModuleTitles(book, content.Language, content.Version)
			if err != nil {
				return fmt.Errorf("parent navigation titles: %w", err)
			}
			for code, title := range titles {
				labels.add(code, title)
			}
		}
	}
	for i := range content.Nodes {
		module := content.Nodes[i].Module
		if module == nil || module.Code != "B1-04" {
			continue
		}
		var blocks []bookdocx.Block
		for _, block := range module.Content.Blocks {
			if !obsoleteParentNavigation(block) {
				blocks = append(blocks, block)
			}
		}
		module.Content.Blocks = blocks
	}
	return nil
}

func obsoleteParentNavigation(block bookdocx.Block) bool {
	if block.Source != "" || block.Paragraph == nil || block.Table != nil || block.Image != nil {
		return false
	}
	var text strings.Builder
	for _, run := range block.Paragraph.Runs {
		text.WriteString(run.Text)
	}
	// These exact native instructions require the identifiers the parent view omits.
	switch text.String() {
	case "Book1 uses modules B1-01 through B1-63. Book2 uses modules B2-01 through B2-56. Its selected-recipe index is in B2-03; the same recipe IDs are listed in B1-03.",
		"Final module page numbers are not recorded; use the fixed module codes and recipe IDs for cross-references.":
		return true
	}
	return false
}
