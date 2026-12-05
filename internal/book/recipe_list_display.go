package book

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func navigationReadingGuideID() string { return navigationID(1, "reading-guide", "B1-03") }

func validateRecipeListSources(content bookdocx.ReaderDocument, options ReaderOptions) error {
	if content.Book != 2 || options.Book1SourceContract != Book1SourceCurrent || len(content.RecipeReferences) == 0 {
		return nil
	}
	if options.Book2 == nil {
		return fmt.Errorf("recipe list display requires the selected Book 2 source")
	}
	expected := map[string][]bookdocx.Block{
		"B2-03": nativeRecipeIndexAt(options.Book2.MealSections, nil, "B2-03"),
		"B2-05": nativeServing(*options.Book2),
	}
	for _, node := range content.Nodes {
		if module := node.Module; module != nil {
			if blocks, ok := expected[module.Code]; ok {
				if module.Content.Gap != "" || module.Content.Suppressed || len(module.Content.Entries) != 0 || !reflect.DeepEqual(module.Content.Blocks, blocks) {
					return fmt.Errorf("recipe list source changed at %s", module.Code)
				}
				delete(expected, module.Code)
			}
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("recipe list source coverage is incomplete")
	}
	return nil
}

// Vacant slots preserve the provenance positions used by navigation coverage.
func projectRecipeLists(content bookdocx.ReaderDocument) bookdocx.ReaderDocument {
	out := content
	out.Nodes = slices.Clone(content.Nodes)
	selected := map[bookdocx.RecipeOccurrence]bool{}
	for _, ref := range content.RecipeReferences {
		selected[referenceOccurrence(ref)] = true
	}
	for i, node := range content.Nodes {
		if node.Module == nil {
			continue
		}
		module := *node.Module
		if module.Code != "B1-03" && module.Code != "B2-03" && module.Code != "B2-05" {
			continue
		}
		module.Content.Blocks = slices.Clone(module.Content.Blocks)
		for j, block := range module.Content.Blocks {
			omit := false
			if module.Code == "B1-03" && len(content.RecipeReferences) > 0 {
				omit = !strings.HasPrefix(block.Source, fixedGuidancePrefix)
			} else if block.Paragraph != nil && block.Table == nil && block.Image == nil && block.Source == "" && block.Role == "" && len(block.RecipeOccurrences) == 1 {
				omit = selected[block.RecipeOccurrences[0]]
			}
			if omit {
				module.Content.Blocks[j] = bookdocx.Block{}
			}
		}
		out.Nodes[i].Module = &module
	}
	return out
}

func legacyIndexReferences(book *Book1) ([]bookdocx.RecipeReference, error) {
	var refs []bookdocx.RecipeReference
	seen := map[int]bool{}
	if book == nil {
		return nil, nil
	}
	for _, section := range book.Sections {
		if section.BlockID != "B1-RECIPEINDEX-01" {
			continue
		}
		for _, chapter := range section.RecipeLinkIndex {
			part, err := chapter.NavigationReferences()
			if err != nil {
				return nil, err
			}
			for _, ref := range part {
				if seen[ref.Number] {
					return nil, fmt.Errorf("duplicate legacy recipe occurrence")
				}
				seen[ref.Number] = true
				refs = append(refs, ref)
			}
		}
	}
	return refs, nil
}

func parentLegacyRecipeLists(model any) (any, error) {
	var book Book1
	switch value := model.(type) {
	case Book1:
		book = value
	case *Book1:
		book = *value
	default:
		return model, nil
	}
	if _, err := legacyIndexReferences(&book); err != nil {
		return nil, err
	}
	book.Sections = slices.Clone(book.Sections)
	book.Sections = slices.DeleteFunc(book.Sections, func(section Section) bool {
		return section.BlockID == "B1-RECIPEINDEX-01"
	})
	return book, nil
}

func bindLegacyIndexReferences(root *html.Node, book *Book1) error {
	refs, err := legacyIndexReferences(book)
	if err != nil || len(refs) == 0 {
		return err
	}
	data, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	return navigationWalk(root, func(node *html.Node) error {
		if node.Type == html.ElementNode && node.Data == "body" {
			node.Attr = append(node.Attr, html.Attribute{Key: "data-selected-recipe-references", Val: string(data)})
		}
		return nil
	})
}
