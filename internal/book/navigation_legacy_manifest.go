package book

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func applyLegacyNavigation(document []byte, book int, references []bookdocx.RecipeReference) ([]byte, navigationDocument, error) {
	nav := navigationDocument{Book: book, Template: fmt.Sprintf("%x", sha256.Sum256(document)), References: slices.Clone(references)}
	fail := func(err error) ([]byte, navigationDocument, error) { return nil, navigationDocument{}, err }
	if book != 1 && book != 2 {
		return fail(fmt.Errorf("legacy navigation has unknown book identity"))
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return fail(err)
	}
	ids := map[string]*html.Node{}
	var purposes []*html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		if id := navigationAttr(n, "id"); id != "" {
			if ids[id] != nil {
				return fmt.Errorf("legacy navigation has duplicate destination %s", id)
			}
			ids[id] = n
		}
		if navigationAttr(n, "data-navigation-purpose") != "" {
			purposes = append(purposes, n)
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	seen := map[string]bool{}
	for _, cell := range purposes {
		target := navigationAttr(cell, "data-navigation-purpose")
		row := navigationAncestor(cell, "tr")
		if ids[target] == nil || row == nil || seen[target] {
			return fail(fmt.Errorf("legacy contents destination is missing or ambiguous: %s", target))
		}
		var columns []*html.Node
		for n := row.FirstChild; n != nil; n = n.NextSibling {
			if n.Type == html.ElementNode && n.Data == "td" {
				columns = append(columns, n)
			}
		}
		var sources []string
		if len(columns) != 4 || columns[2] != cell || json.Unmarshal([]byte(navigationAttr(cell, "data-navigation-purpose-sources")), &sources) != nil || len(sources) == 0 {
			return fail(fmt.Errorf("legacy contents source contract changed: %s", target))
		}
		entry := navigationContents{RowSlot: "legacy/contents/" + target, Target: target, Title: navigationNodeText(columns[1]), Purpose: navigationNodeText(cell), PurposeSlots: sources}
		if entry.Title == "" || entry.Purpose == "" {
			return fail(fmt.Errorf("legacy contents text is incomplete: %s", target))
		}
		seen[target] = true
		nav.Contents = append(nav.Contents, entry)
		nav.Targets = append(nav.Targets, navigationTarget{ID: target, Slot: target, Kind: "contents"})
	}
	if len(nav.Contents) == 0 {
		return fail(fmt.Errorf("legacy navigation has no contents inventory"))
	}
	if book == 1 {
		if len(references) > 0 {
			var bound []bookdocx.RecipeReference
			if err := navigationWalk(root, func(node *html.Node) error {
				if node.Type == html.ElementNode && node.Data == "body" {
					return json.Unmarshal([]byte(navigationAttr(node, "data-selected-recipe-references")), &bound)
				}
				return nil
			}); err != nil || !slices.Equal(bound, references) {
				return fail(fmt.Errorf("legacy selected occurrence inventory changed"))
			}
		}
		guide := ids[navigationID(1, "section", "B1-FIXED-03")]
		if guide == nil && len(references) > 0 {
			return fail(fmt.Errorf("legacy reading guidance is missing"))
		}
		if guide != nil {
			target := navigationReadingGuideID()
			if ids[target] == nil {
				var heading *html.Node
				_ = navigationWalk(guide, func(node *html.Node) error {
					if heading == nil && node.Type == html.ElementNode && node.Data == "h2" {
						heading = node
					}
					return nil
				})
				if heading == nil {
					return fail(fmt.Errorf("legacy reading guidance heading is missing"))
				}
				link := navigationElement("a", "id", target, "href", "#"+target, "class", "navigation-link")
				for heading.FirstChild != nil {
					child := heading.FirstChild
					heading.RemoveChild(child)
					link.AppendChild(child)
				}
				heading.AppendChild(link)
			}
			nav.Targets = append(nav.Targets, navigationTarget{ID: target, Slot: target, Kind: "reading-guide"})
		}
	} else {
		occurrences := map[string]bool{}
		for _, ref := range references {
			target := navigationRecipeID(2, ref)
			n := ids[target]
			if n == nil || occurrences[target] {
				return fail(fmt.Errorf("legacy paired occurrence is missing or duplicated: %s", target))
			}
			occurrences[target] = true
			p := navigationElement("p", "class", "recipe-return", "data-navigation-remote", "1", "data-recipe-return", target)
			navigationText(p, "Using this recipe with Book 1: see How to use both books, ")
			locator := navigationElement("span", "class", "navigation-locator")
			navigationText(locator, "p. ")
			locator.AppendChild(navigationPage(1, navigationReadingGuideID(), false))
			p.AppendChild(locator)
			n.AppendChild(p)
		}
	}

	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return fail(err)
	}
	return out.Bytes(), nav, nil
}
