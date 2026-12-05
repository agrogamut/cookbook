package book

import (
	"fmt"
	"html"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerPairEntry(refs []bookdocx.RecipeReference, module string, index int, entry bookdocx.Entry) *bookdocx.RecipeReference {
	for _, ref := range refs {
		if ref.Module == module && ref.Entry == index && ref.RecipeID == entry.ID && ref.SourceKey == entry.SourceKey {
			return &ref
		}
	}
	return nil
}

func readerPairReturn(ref bookdocx.RecipeReference) string {
	return fmt.Sprintf(`<p class="recipe-return" data-recipe-return="%s">Using this recipe with Book 1: see How to use both books.</p>`, html.EscapeString(navigationRecipeID(2, ref)))
}
