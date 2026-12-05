package book

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const navigationCSS = `.navigation-page{display:inline-block;min-width:4ch;white-space:nowrap;font-variant-numeric:tabular-nums;text-align:right}.navigation-locator{display:inline-block;white-space:nowrap}.navigation-page-cell{width:18mm}a.navigation-link{color:inherit;text-decoration:none}`

func navigationElement(tag string, attrs ...string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: tag}
	for i := 0; i < len(attrs); i += 2 {
		n.Attr = append(n.Attr, html.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func navigationText(n *html.Node, text string) {
	n.AppendChild(&html.Node{Type: html.TextNode, Data: text})
}

func navigationAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func navigationWalk(root *html.Node, fn func(*html.Node) error) error {
	if err := fn(root); err != nil {
		return err
	}
	for n := root.FirstChild; n != nil; n = n.NextSibling {
		if err := navigationWalk(n, fn); err != nil {
			return err
		}
	}
	return nil
}

func navigationAncestor(n *html.Node, tag string) *html.Node {
	for ; n != nil; n = n.Parent {
		if n.Type == html.ElementNode && n.Data == tag {
			return n
		}
	}
	return nil
}

func navigationClear(n *html.Node) {
	for n.FirstChild != nil {
		n.RemoveChild(n.FirstChild)
	}
}

func navigationPage(book int, target string, local bool) *html.Node {
	n := navigationElement("span", "class", "navigation-page", "data-navigation-book", strconv.Itoa(book), "data-navigation-target", target)
	navigationText(n, "?")
	if !local {
		return n
	}
	a := navigationElement("a", "class", "navigation-link", "href", "#"+target)
	a.AppendChild(n)
	return a
}

// Navigation is a display projection. Source nodes and audit snapshots remain unchanged.
func applyNativeNavigation(document []byte, nav navigationDocument) ([]byte, error) {
	return applyNativeNavigationMode(document, nav, true)
}

func applyNativeNavigationMode(document []byte, nav navigationDocument, paired bool) ([]byte, error) {
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, err
	}
	ids := map[string]*html.Node{}
	needed := map[string]bool{}
	for _, target := range nav.Targets {
		needed[target.Slot], needed[target.ID] = true, true
	}
	for _, entry := range nav.Contents {
		needed[entry.RowSlot+"/c1/p1"] = true
	}
	var head *html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		if n.Type != html.ElementNode {
			return nil
		}
		if n.Data == "head" {
			head = n
		}
		if id := navigationAttr(n, "id"); id != "" {
			if ids[id] != nil && needed[id] {
				return fmt.Errorf("navigation HTML has duplicate destination %s", id)
			}
			ids[id] = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if head == nil {
		return nil, fmt.Errorf("navigation HTML has no head")
	}
	style := navigationElement("style")
	navigationText(style, navigationCSS)
	head.AppendChild(style)
	for _, target := range nav.Targets {
		n := ids[target.Slot]
		if n == nil || ids[target.ID] != nil {
			return nil, fmt.Errorf("navigation HTML destination missing or duplicated: %s", target.Slot)
		}
		anchor := navigationElement("a", "id", target.ID, "href", "#"+target.ID, "class", "navigation-link")
		// Keep a real link at each destination so the PDF exposes even remote-only targets.
		for n.FirstChild != nil {
			child := n.FirstChild
			n.RemoveChild(child)
			anchor.AppendChild(child)
		}
		n.AppendChild(anchor)
		if nav.Book == 2 && target.Kind == "recipe" {
			page := navigationElement("p")
			navigationText(page, "Book 2, p. ")
			page.AppendChild(navigationPage(2, target.ID, true))
			n.AppendChild(page)
		}
	}
	var contentsTable *html.Node
	for _, entry := range nav.Contents {
		first := ids[entry.RowSlot+"/c1/p1"]
		row := navigationAncestor(first, "tr")
		if row == nil {
			return nil, fmt.Errorf("navigation contents row missing: %s", entry.RowSlot)
		}
		table := navigationAncestor(row, "table")
		if contentsTable != nil && contentsTable != table {
			return nil, fmt.Errorf("navigation contents rows span unrelated tables")
		}
		contentsTable = table
		var cells []*html.Node
		for n := row.FirstChild; n != nil; n = n.NextSibling {
			if n.Type == html.ElementNode && n.Data == "td" {
				cells = append(cells, n)
			}
		}
		if len(cells) != 3 {
			return nil, fmt.Errorf("navigation contents columns changed")
		}
		navigationClear(cells[2])
		navigationText(cells[2], entry.Purpose)
		page := navigationElement("td", "class", "navigation-page-cell")
		page.AppendChild(navigationPage(nav.Book, entry.Target, true))
		row.AppendChild(page)
	}
	if contentsTable == nil {
		return nil, fmt.Errorf("navigation contents table is missing")
	}
	classFound := false
	for i := range contentsTable.Attr {
		if contentsTable.Attr[i].Key == "class" {
			contentsTable.Attr[i].Val += " reader-contents"
			classFound = true
			break
		}
	}
	if !classFound {
		contentsTable.Attr = append(contentsTable.Attr, html.Attribute{Key: "class", Val: "reader-contents"})
	}
	if err := navigationWalk(contentsTable, func(n *html.Node) error {
		if navigationAttr(n, "colspan") == "3" {
			for i := range n.Attr {
				if n.Attr[i].Key == "colspan" {
					n.Attr[i].Val = "4"
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for n := contentsTable.FirstChild; n != nil; n = n.NextSibling {
		if n.Data == "colgroup" {
			n.AppendChild(navigationElement("col", "class", "navigation-page-cell"))
		}
	}
	prefix := nav.Contents[0].RowSlot[:strings.LastIndex(nav.Contents[0].RowSlot, "/")+1]
	header := navigationAncestor(ids[prefix+"r1/c1/p1"], "tr")
	if header == nil {
		return nil, fmt.Errorf("navigation contents header is missing")
	}
	cell := navigationElement("td", "class", "navigation-page-cell")
	navigationText(cell, "Page")
	header.AppendChild(cell)
	for _, ref := range nav.References {
		if !paired || nav.Book == 1 {
			continue
		}
		var n *html.Node
		if nav.Book == 1 {
			n = ids[fmt.Sprintf("recipe-link-%d", ref.Number)]
		} else {
			article := navigationAncestor(ids[fmt.Sprintf("selected-recipe-%d", ref.Number)], "article")
			if article != nil {
				_ = navigationWalk(article, func(child *html.Node) error {
					if navigationAttr(child, "class") == "recipe-return" && navigationAttr(child, "data-recipe-return") == navigationRecipeID(2, ref) {
						n = child
					}
					return nil
				})
			}
		}
		if n == nil {
			return nil, fmt.Errorf("navigation paired reference is missing")
		}
		navigationText(n, " Page ")
		n.AppendChild(navigationPage(1, navigationReadingGuideID(), false))
		navigationText(n, ".")
	}
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
