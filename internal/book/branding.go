package book

import (
	"slices"
	"strings"
)

func (c renderContext) IsRecipeBook() bool {
	return slices.Contains(strings.Fields(c.BookClass), string(Kind2))
}
