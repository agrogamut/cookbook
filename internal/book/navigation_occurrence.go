package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"slices"

	"github.com/madamgy/recipie/internal/bookdocx"
	dom "golang.org/x/net/html"
)

func recipeOccurrence(card RecipeCard) bookdocx.RecipeOccurrence {
	_, key := recipeIdentity(card)
	return bookdocx.RecipeOccurrence{SourceKey: key, RecipeID: card.RecipeID, Number: card.Number}
}

func referenceOccurrence(ref bookdocx.RecipeReference) bookdocx.RecipeOccurrence {
	return bookdocx.RecipeOccurrence{SourceKey: ref.SourceKey, RecipeID: ref.RecipeID, Number: ref.Number}
}

func recipeOccurrenceBlock(block bookdocx.Block, card RecipeCard) bookdocx.Block {
	block.RecipeOccurrences = []bookdocx.RecipeOccurrence{recipeOccurrence(card)}
	return block
}

func readerOccurrenceMarker(refs []bookdocx.RecipeOccurrence) string {
	if len(refs) == 0 {
		return ""
	}
	data, _ := json.Marshal(refs)
	return `<span data-navigation-occurrences="` + html.EscapeString(string(data)) + `"></span>`
}

func navigationOccurrenceKey(refs []bookdocx.RecipeOccurrence) string {
	data, _ := json.Marshal(refs)
	return string(data)
}

func navigationOccurrenceInventory(doc bookdocx.ReaderDocument, options ...ReaderOptions) (map[string]int, error) {
	doc, err := navigationDisplayDocument(doc, options...)
	if err != nil {
		return nil, err
	}
	expected := map[string]int{}
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil || !readerModuleHasContent(m.Content) || doc.Book == 1 && m.Code == "B1-03" && len(doc.RecipeReferences) > 0 {
			continue
		}
		for _, block := range m.Content.Blocks {
			if len(block.RecipeOccurrences) > 0 {
				if block.Paragraph == nil {
					return nil, fmt.Errorf("recipe occurrence has no paragraph in %s", m.Code)
				}
				expected[navigationOccurrenceKey(block.RecipeOccurrences)]++
			}
			if block.Table != nil {
				for row, refs := range block.Table.RecipeOccurrences {
					if row < 0 || row >= len(block.Table.Rows) || block.Table.Header && row == 0 || len(refs) == 0 {
						return nil, fmt.Errorf("recipe occurrence has no data row in %s", m.Code)
					}
					expected[navigationOccurrenceKey(refs)]++
				}
			}
		}
	}
	return expected, nil
}

func applyNavigationOccurrences(document []byte, doc bookdocx.ReaderDocument, paired bool, options ...ReaderOptions) ([]byte, error) {
	expected, err := navigationOccurrenceInventory(doc, options...)
	if err != nil {
		return nil, err
	}
	root, err := dom.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, err
	}
	byOccurrence := map[bookdocx.RecipeOccurrence]bookdocx.RecipeReference{}
	for _, ref := range doc.RecipeReferences {
		key := referenceOccurrence(ref)
		if key.SourceKey == "" || key.RecipeID == "" || key.Number < 1 || byOccurrence[key].Number != 0 {
			return nil, fmt.Errorf("recipe page reference identity is missing or ambiguous")
		}
		byOccurrence[key] = ref
	}
	if err := navigationWalk(root, func(n *dom.Node) error {
		encoded := navigationAttr(n, "data-navigation-occurrences")
		if encoded == "" {
			return nil
		}
		if n.Type != dom.ElementNode || n.Data != "span" || n.FirstChild != nil {
			return fmt.Errorf("recipe reference marker was changed after rendering")
		}
		var refs []bookdocx.RecipeOccurrence
		if json.Unmarshal([]byte(encoded), &refs) != nil || len(refs) == 0 || len(refs) > bookdocx.MaxEntries {
			return fmt.Errorf("recipe page reference metadata is invalid")
		}
		key := navigationOccurrenceKey(refs)
		if expected[key] < 1 {
			return fmt.Errorf("rendered recipe reference is outside its source projection")
		}
		expected[key]--
		var resolved []bookdocx.RecipeReference
		for _, occurrence := range refs {
			ref, ok := byOccurrence[occurrence]
			if !ok {
				return fmt.Errorf("recipe page reference has no selected occurrence: %s number %d", occurrence.RecipeID, occurrence.Number)
			}
			resolved = append(resolved, ref)
		}
		if !paired && doc.Book == 1 {
			return nil
		}
		navigationText(n, " (Book 2, ")
		for i, ref := range resolved {
			if i > 0 {
				navigationText(n, "; ")
			}
			if len(refs) > 1 {
				navigationText(n, ref.Title+": ")
			}
			navigationText(n, "p. ")
			n.AppendChild(navigationPage(2, navigationRecipeID(2, ref), doc.Book == 2))
		}
		navigationText(n, ")")
		return nil
	}); err != nil {
		return nil, err
	}
	for _, count := range expected {
		if count != 0 {
			return nil, fmt.Errorf("a source recipe reference was lost during display projection")
		}
	}
	var out bytes.Buffer
	if err := dom.Render(&out, root); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func tableRecipeOccurrences(refs map[int][]bookdocx.RecipeOccurrence, row int) string {
	return readerOccurrenceMarker(refs[row])
}

func uniqueRecipeOccurrences(refs []bookdocx.RecipeOccurrence) []bookdocx.RecipeOccurrence {
	var out []bookdocx.RecipeOccurrence
	for _, ref := range refs {
		if !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

func missingRecipeOccurrence(id string) bookdocx.RecipeOccurrence {
	return bookdocx.RecipeOccurrence{RecipeID: id}
}
