package book

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func completeLegacyContentsPurposes(root *html.Node) error {
	var cells []*html.Node
	needed := map[string]bool{}
	if err := navigationWalk(root, func(n *html.Node) error {
		if target := navigationAttr(n, "data-navigation-purpose"); target != "" {
			if needed[target] {
				return fmt.Errorf("legacy contents repeat destination %s", target)
			}
			needed[target] = true
			cells = append(cells, n)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := navigationWalk(root, func(n *html.Node) error {
		key := navigationAttr(n, "data-navigation-fixed")
		if key == "" {
			return nil
		}
		book := 0
		switch key {
		case "B1-LETTER-01", "B1-SIGNOFF-01", "B1-PRESCRIPTION-01", "B1-END-01":
			book = 1
		case "B2-PROFILE-01", "B2-SAFETY-01", "B2-ROTATE-01", "B2-SIGNOFF-01", "B2-IMPRINT-01":
			book = 2
		default:
			return fmt.Errorf("legacy fixed contents source is unknown: %s", key)
		}
		id := navigationID(book, "fixed", key)
		if !needed[id] || navigationAttr(n, "id") != "" {
			return fmt.Errorf("legacy fixed contents source is missing or changed: %s", key)
		}
		n.Attr = append(n.Attr, html.Attribute{Key: "id", Val: id})
		return nil
	}); err != nil {
		return err
	}
	targets := map[string]*html.Node{}
	if err := navigationWalk(root, func(n *html.Node) error {
		id := navigationAttr(n, "id")
		if !needed[id] {
			return nil
		}
		if targets[id] != nil {
			return fmt.Errorf("legacy contents destination is ambiguous: %s", id)
		}
		targets[id] = n
		return nil
	}); err != nil {
		return err
	}
	for _, cell := range cells {
		target := navigationAttr(cell, "data-navigation-purpose")
		section := targets[target]
		if section == nil {
			return fmt.Errorf("legacy contents destination is missing: %s", target)
		}
		var sources []string
		purpose := navigationNodeText(cell)
		if purpose == "" {
			var err error
			purpose, sources, err = legacyRenderedPurpose(section)
			if err != nil {
				return err
			}
			navigationClear(cell)
			navigationText(cell, purpose)
		} else {
			source := navigationAttr(cell, "data-navigation-purpose-source")
			if source == "RecipeHold.Message" {
				if target != navigationID(2, "fixed", "B2-PROFILE-01") || purpose != models.SwallowingReviewMessage {
					return fmt.Errorf("legacy contents hold purpose changed")
				}
				_ = navigationWalk(root, func(n *html.Node) error {
					if n.Type == html.ElementNode && n.Data == "p" && navigationNodeText(n) == purpose {
						sources = append(sources, navigationNodePath(root, n))
					}
					return nil
				})
				if len(sources) == 0 {
					return fmt.Errorf("legacy contents hold purpose has no printed source")
				}
			} else if source == "" || !strings.Contains(navigationNodeText(section), purpose) {
				return fmt.Errorf("legacy contents purpose has no matching source: %s", target)
			} else {
				sources = []string{source}
			}
		}
		data, err := json.Marshal(sources)
		if err != nil {
			return err
		}
		cell.Attr = append(cell.Attr, html.Attribute{Key: "data-navigation-purpose-sources", Val: string(data)})
	}
	return navigationWalk(root, func(n *html.Node) error {
		target := navigationAttr(n, "data-navigation-title")
		group := false
		if target == "" {
			target, group = navigationAttr(n, "data-navigation-group"), true
		}
		if target == "" {
			return nil
		}
		section := targets[target]
		if section == nil || navigationNodeText(n) != "" {
			return fmt.Errorf("legacy fixed contents title source is missing or changed: %s", target)
		}
		heading := legacyFixedHeading(section, group)
		if heading == nil {
			if group {
				return nil
			}
			return fmt.Errorf("legacy fixed contents title is unavailable: %s", target)
		}
		navigationText(n, navigationNodeText(heading))
		n.Attr = append(n.Attr, html.Attribute{Key: "data-navigation-title-source", Val: navigationNodePath(section, heading)})
		return nil
	})
}

func legacyFixedHeading(section *html.Node, group bool) *html.Node {
	var heading, kicker *html.Node
	_ = navigationWalk(section, func(n *html.Node) error {
		if n.Type != html.ElementNode || n.Data != "h2" && !navigationHasClass(n, "kicker") || navigationNodeText(n) == "" {
			return nil
		}
		if n.Type == html.ElementNode && n.Data == "h2" && heading == nil {
			heading = n
		}
		if navigationHasClass(n, "kicker") && kicker == nil {
			kicker = n
		}
		return nil
	})
	if group || heading == nil {
		return kicker
	}
	return heading
}

func legacyRenderedPurpose(section *html.Node) (string, []string, error) {
	var descriptions, headings, fields, paragraphs []*html.Node
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, inPageHead bool) {
		if n.Type == html.ElementNode {
			if n.Data == "style" || n.Data == "script" || navigationHasClass(n, "kicker") || navigationHasClass(n, "navigation-own-page") {
				return
			}
			inPageHead = inPageHead || navigationHasClass(n, "page-head")
			if navigationHasClass(n, "block-purpose") || navigationHasClass(n, "block-covers") || navigationAttr(n, "data-navigation-description") != "" {
				descriptions = append(descriptions, n)
			} else if n.Data == "h3" || n.Data == "h4" {
				headings = append(headings, n)
			} else if n.Data == "th" || n.Data == "dt" || navigationHasClass(n, "label") {
				fields = append(fields, n)
			} else if n.Data == "p" && !inPageHead {
				paragraphs = append(paragraphs, n)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child, inPageHead)
		}
	}
	visit(section, false)
	if navigationAttr(section, "data-navigation-fixed") == "B2-PROFILE-01" {
		headings = nil
	}
	for _, candidates := range [][]*html.Node{descriptions, headings, fields, paragraphs} {
		var values, sources []string
		for _, n := range candidates {
			text := navigationNodeText(n)
			if text == "" || slices.Contains(values, text) {
				continue
			}
			values = append(values, text)
			sources = append(sources, navigationNodePath(section, n))
			if len(values) > 64 || len(strings.Join(values, "; ")) > 16<<10 {
				return "", nil, fmt.Errorf("legacy contents purpose exceeds source bounds")
			}
			// One complete source paragraph is enough when no headings or fields exist.
			if n.Data == "p" && !navigationHasClass(n, "block-purpose") && !navigationHasClass(n, "block-covers") {
				break
			}
		}
		if len(values) != 0 {
			return strings.Join(values, "; "), sources, nil
		}
	}
	return "", nil, fmt.Errorf("legacy contents purpose has no retained source: %s", navigationAttr(section, "id"))
}

func navigationHasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(navigationAttr(n, "class")), class)
}

func navigationNodeText(n *html.Node) string {
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "style" || n.Data == "script") {
			return
		}
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && n.Data == "br" {
			text.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "div", "section", "tr", "td", "th", "h1", "h2", "h3", "h4", "h5", "h6", "li", "dt", "dd":
				text.WriteByte(' ')
			}
		}
	}
	visit(n)
	return strings.Join(strings.Fields(text.String()), " ")
}

func navigationNodePath(root, node *html.Node) string {
	var path []string
	for n := node; n != nil && n != root; n = n.Parent {
		index := 0
		for previous := n.PrevSibling; previous != nil; previous = previous.PrevSibling {
			if previous.Type == html.ElementNode && previous.Data == n.Data {
				index++
			}
		}
		path = append(path, fmt.Sprintf("%s[%d]", n.Data, index))
	}
	slices.Reverse(path)
	return navigationAttr(root, "id") + "/" + strings.Join(path, "/")
}
