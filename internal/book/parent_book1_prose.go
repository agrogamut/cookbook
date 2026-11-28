package book

import (
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const parentBook1MasterSHA = "04ac1c951c0600fc77918a761b39314281822f08e889e96dcaa0ece333376dc7"

type parentBook1Text struct{ Source, Display string }

var parentBook1MasterText = map[string]parentBook1Text{
	"p70":           {"Book 1 parent FAQ framework", "Book 1 parent questions"},
	"p71":           {"The final personalized edition answers only questions relevant to the child profile. Answers must use approved parent-facing content and preserve medical review and emergency boundaries.", "Medical review and emergency guidance still apply."},
	"t15/r14/c2/p1": {"How are allergy tags and recipe exclusions used?", "How are allergy information and recipe exclusions used?"},
	"p79":           {"Release and review controls", "Review checklist"},
	"p84":           {"☐  Book 1 and Book 2 codes cross-validated", "☐  Book 1 and Book 2 references checked"},
	"p88":           {"☐  Version, date and evidence identifiers present", "☐  Version, date and evidence references recorded"},
}

const parentBook1FAQSourceGap = "The supplied fixed FAQ questions have no approved answer master. Answer cells remain blank."
const parentBook1FAQDisplayGap = "Answers to these questions are not available in the supplied content."

func prepareParentBook1Prose(doc *bookdocx.ReaderDocument) error {
	if doc.Book != 1 || doc.Language != "en" {
		return nil
	}
	checkIdentity := func() error {
		if doc.Version != "v1" || doc.TemplateSHA256 != parentBook1MasterSHA {
			return fmt.Errorf("parent Book 1 prose source identity changed")
		}
		return nil
	}
	project := func(p *bookdocx.ReaderParagraph) error {
		key := strings.TrimPrefix(p.SourceSlot, "master/book1/en/v1/")
		rule, ok := parentBook1MasterText[key]
		if !ok || key == p.SourceSlot {
			return nil
		}
		if err := checkIdentity(); err != nil {
			return err
		}
		if parentBook2Runs(p.Runs) != rule.Source {
			return fmt.Errorf("parent Book 1 prose changed at %s", p.SourceSlot)
		}
		parentBook2Replace(&p.Runs, rule.Display)
		return nil
	}
	// Keep source nodes in place: fixed tables use their preceding context count.
	for _, node := range doc.Nodes {
		if node.Paragraph != nil {
			if err := project(node.Paragraph); err != nil {
				return err
			}
		}
		if table := node.Table; table != nil {
			for ri := range table.Rows {
				for ci := range table.Rows[ri].Cells {
					for pi := range table.Rows[ri].Cells[ci] {
						if err := project(&table.Rows[ri].Cells[ci][pi]); err != nil {
							return err
						}
					}
				}
			}
		}
		if module := node.Module; module != nil && module.Code == "B1-61" && module.Content.Gap == parentBook1FAQSourceGap {
			if err := checkIdentity(); err != nil {
				return err
			}
			module.Content.Gap = parentBook1FAQDisplayGap
		}
	}
	return nil
}
