package book

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func bindNativeNavigationPurposes(document []byte, nav navigationDocument, prepared bookdocx.ReaderDocument, options ...ReaderOptions) (navigationDocument, error) {
	fail := func(err error) (navigationDocument, error) { return navigationDocument{}, err }
	prepared, err := navigationDisplayDocument(prepared, options...)
	if err != nil {
		return fail(err)
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return fail(err)
	}
	ids := map[string]*html.Node{}
	duplicate := map[string]bool{}
	_ = navigationWalk(root, func(n *html.Node) error {
		if id := navigationAttr(n, "id"); id != "" {
			duplicate[id] = duplicate[id] || ids[id] != nil
			ids[id] = n
		}
		return nil
	})
	modules := map[string]*bookdocx.ReaderModule{}
	for _, node := range prepared.Nodes {
		if node.Module != nil {
			modules[node.Module.Code] = node.Module
		}
	}
	nav = cloneNavigationDocument(nav)
	for i := range nav.Contents {
		entry := &nav.Contents[i]
		var values, paths []string
		for _, slot := range entry.PurposeSlots {
			if strings.HasPrefix(slot, "master/") {
				cell := navigationAncestor(ids[slot+"/p1"], "td")
				if cell == nil || duplicate[slot+"/p1"] || navigationNodeText(cell) != strings.Join(strings.Fields(entry.Purpose), " ") {
					return fail(fmt.Errorf("navigation master purpose is absent or changed in the rendered contents: %s", slot))
				}
				values, paths = append(values, navigationNodeText(cell)), append(paths, slot)
				continue
			}
			code, _, ok := strings.Cut(slot, ".")
			module := modules[code]
			if !ok || module == nil {
				return fail(fmt.Errorf("navigation purpose source is unknown: %s", slot))
			}
			section := ids[code]
			if duplicate[code] {
				return fail(fmt.Errorf("navigation purpose source is ambiguous: %s", code))
			}
			if slot == code+".title" {
				if section == nil {
					continue
				}
				heading := ids[slot]
				if duplicate[slot] {
					return fail(fmt.Errorf("navigation purpose heading is ambiguous: %s", slot))
				}
				if heading != nil {
					owner := heading
					for owner != nil && owner != section {
						owner = owner.Parent
					}
					if owner == nil {
						return fail(fmt.Errorf("navigation purpose heading belongs to another section: %s", slot))
					}
				}
				if heading == nil {
					_ = navigationWalk(section, func(n *html.Node) error {
						if heading == nil && n.Type == html.ElementNode && (n.Data == "h2" || n.Data == "h3" || n.Data == "h4") && navigationNodeText(n) != "" {
							heading = n
						}
						return nil
					})
				}
				if heading == nil || navigationNodeText(heading) == "" {
					return fail(fmt.Errorf("navigation purpose has no retained heading: %s", code))
				}
				values, paths = append(values, navigationNodeText(heading)), append(paths, navigationNodePath(section, heading))
				continue
			}
			var value string
			if slot == code+".output.gap" {
				value = module.Content.Gap
			} else if index, ok := strings.CutPrefix(slot, code+".output.blocks/"); ok {
				n, err := strconv.Atoi(index)
				if err != nil || n < 0 || n >= len(module.Content.Blocks) || module.Content.Blocks[n].Paragraph == nil {
					return fail(fmt.Errorf("navigation purpose paragraph is missing: %s", slot))
				}
				value = parentBook2Runs(module.Content.Blocks[n].Paragraph.Runs)
			}
			value = strings.Join(strings.Fields(value), " ")
			if section == nil || value == "" || !strings.Contains(navigationNodeText(section), value) {
				return fail(fmt.Errorf("navigation purpose paragraph was not retained: %s", slot))
			}
			values, paths = append(values, value), append(paths, code)
		}
		if len(values) == 0 {
			return fail(fmt.Errorf("navigation purpose has no rendered source: %s", entry.RowSlot))
		}
		entry.Purpose, entry.PurposeRenderedSlots = navigationUniquePurpose(values), paths
	}
	return nav, nil
}
