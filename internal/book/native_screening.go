package book

import "github.com/madamgy/recipie/internal/bookdocx"

func nativeScreeningWarning(text string) []bookdocx.Block {
	heading, body := nativeText("Allergy screening"), nativeText(text)
	heading.Role, body.Role = "warning-heading", "warning-body"
	return []bookdocx.Block{heading, body}
}
