package book

import (
	"fmt"
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerPairIndex(out *strings.Builder, refs []bookdocx.RecipeReference) {
	for _, ref := range refs {
		readerRow(out, fmt.Sprintf(`<p id="recipe-link-%d"><strong>%s: %s</strong><br>Find in Book 2, %s: %s.</p>`,
			ref.Number, html.EscapeString(ref.Meal), html.EscapeString(ref.Title), html.EscapeString(ref.Meal), html.EscapeString(ref.Title)))
	}
}

func readerPairEntry(refs []bookdocx.RecipeReference, module string, index int, entry bookdocx.Entry) *bookdocx.RecipeReference {
	for _, ref := range refs {
		if ref.Module == module && ref.Entry == index && ref.RecipeID == entry.ID && ref.SourceKey == entry.SourceKey {
			return &ref
		}
	}
	return nil
}

func readerPairReturn(ref bookdocx.RecipeReference) string {
	return fmt.Sprintf(`<p class="recipe-return">Return to Book 1, Recipe links: %s, %s.</p>`, html.EscapeString(ref.Meal), html.EscapeString(ref.Title))
}
