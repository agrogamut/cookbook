package book

import (
	"fmt"
	"strings"
)

type nativeInternalReference struct {
	text  string
	owner nativeFallbackOwner
}

func (n *NativeSet) captureInternalReferences() {
	n.internalReferences = make(map[string]nativeInternalReference)
	if n.fallback == nil {
		return
	}
	for key, module := range n.Books[1].Modules {
		prefix := nativeModulePath(2, key)
		var cells []nativeCell
		if key == "B2-43" {
			cells = nativeBlockCells(module.Blocks, prefix)
		}
		for i := range module.Entries {
			cells = append(cells, nativeBlockCells(module.Entries[i].Blocks, fmt.Sprintf("%s/Entries/%d", prefix, i))...)
		}
		for _, cell := range cells {
			text := *cell.Value
			known := key == "B2-43" && text == parentBook2ModuleText["B2-43"][0].Source
			for _, card := range n.fallback.Cards {
				known = known || text == "Immutable revision and source locator: B2-56, "+card.RecipeID
				if card.SourcePolicy != nil {
					known = known || text == "Derived source contract: "+card.SourcePolicy.Version+"; provenance in B2-56."
				}
			}
			owner := n.fallback.Bindings[cell.Path].Owner
			if known && owner.Source != "" {
				n.internalReferences[cell.Path] = nativeInternalReference{text, owner}
			}
		}
	}
}

func (n *NativeSet) checkInternalReference(cell nativeCell) (bool, error) {
	expected, ok := n.internalReferences[cell.Path]
	if ok {
		if *cell.Value != expected.text || n.fallback == nil || n.fallback.Bindings[cell.Path].Owner != expected.owner {
			return false, fmt.Errorf("Book 2 internal reference source changed")
		}
		return true, nil
	}
	if strings.HasPrefix(cell.Path, nativeModulePath(2, "B2-")) && !strings.HasPrefix(cell.Path, nativeModulePath(2, "B2-56")+"/") && strings.Contains(*cell.Value, "B2-56") {
		return false, fmt.Errorf("Book 2 internal reference source is unavailable")
	}
	return false, nil
}

func (n *NativeSet) verifyInternalReferences() error {
	seen := make(map[string]bool)
	for key, module := range n.Books[1].Modules {
		prefix := nativeModulePath(2, key)
		cells := nativeBlockCells(module.Blocks, prefix)
		for i := range module.Entries {
			cells = append(cells, nativeBlockCells(module.Entries[i].Blocks, fmt.Sprintf("%s/Entries/%d", prefix, i))...)
		}
		for _, cell := range cells {
			internal, err := n.checkInternalReference(cell)
			if err != nil {
				return err
			}
			if internal {
				seen[cell.Path] = true
			}
		}
	}
	for path := range n.internalReferences {
		if !seen[path] {
			return fmt.Errorf("Book 2 internal reference source is unavailable")
		}
	}
	return nil
}
