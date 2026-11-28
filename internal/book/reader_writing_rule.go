package book

import (
	"html"
	"strings"
	"unicode"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerWritingRule(p bookdocx.ReaderParagraph) string {
	if !readerWritingLine(&p) {
		return ""
	}
	var label bookdocx.Paragraph
	var rule strings.Builder
	for _, run := range p.Runs {
		if rule.Len() == 0 {
			if at := strings.IndexByte(run.Text, '_'); at >= 0 {
				rule.WriteString(run.Text[at:])
				run.Text = run.Text[:at]
			}
			label.Runs = append(label.Runs, run)
		} else {
			rule.WriteString(run.Text)
		}
	}
	for _, r := range rule.String() {
		if r != '_' && !unicode.IsSpace(r) {
			return ""
		}
	}
	return `<p class="reader-writing-line"` + readerSlotAttributes(p.SourceSlot, "fixed") + `><span class="reader-writing-label">` + readerRuns(label) + `</span><span class="reader-writing-rule" aria-hidden="true">` + html.EscapeString(rule.String()) + `</span></p>`
}
