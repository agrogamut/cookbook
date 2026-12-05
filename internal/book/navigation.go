package book

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type navigationContents struct {
	RowSlot              string   `json:"row_slot"`
	Target               string   `json:"target"`
	Title                string   `json:"title"`
	Purpose              string   `json:"purpose"`
	PurposeSlots         []string `json:"purpose_slots"`
	PurposeRenderedSlots []string `json:"purpose_rendered_slots,omitempty"`
}

type navigationTarget struct {
	ID   string `json:"id"`
	Slot string `json:"slot"`
	Kind string `json:"kind"`
}

type navigationDocument struct {
	CrossBookPages bool                       `json:"cross_book_pages"`
	Book           int                        `json:"book"`
	PairKey        string                     `json:"pair_key"`
	Template       string                     `json:"template"`
	Contents       []navigationContents       `json:"contents"`
	Targets        []navigationTarget         `json:"targets"`
	References     []bookdocx.RecipeReference `json:"references"`
}

func navigationID(book int, kind, slot string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", book, kind, slot)))
	return fmt.Sprintf("nav-%x", sum[:])
}

func navigationRecipeID(book int, ref bookdocx.RecipeReference) string {
	return navigationID(book, "recipe", fmt.Sprintf("%s\x00%s\x00%d", ref.SourceKey, ref.RecipeID, ref.Number))
}

func completeNavigationReferences(b Book2) ([]RecipePairReference, error) {
	if err := validateFallbackBook(b, nil, b.selectedDisplay); err != nil {
		return nil, err
	}
	refs, omissions := buildRecipeReferences(b)
	if len(omissions) != 0 {
		return nil, fmt.Errorf("navigation recipe coverage is incomplete: %s", strings.Join(omissions, " "))
	}
	if len(refs) != b.RecipeCount() {
		return nil, fmt.Errorf("navigation recipe coverage is incomplete: %d selected cards have %d exact references", b.RecipeCount(), len(refs))
	}
	return refs, nil
}

func nativeNavigation(doc bookdocx.ReaderDocument, options ...ReaderOptions) (navigationDocument, error) {
	source := doc
	doc, err := navigationDisplayDocument(doc, options...)
	if err != nil {
		return navigationDocument{}, err
	}
	nav := navigationDocument{Book: doc.Book, Template: doc.TemplateSHA256, References: slices.Clone(doc.RecipeReferences)}
	manifest, err := bookdocx.Bindings(doc.Book, doc.Language, doc.Version)
	if err != nil || manifest.SHA256 != doc.TemplateSHA256 {
		return nav, fmt.Errorf("navigation master identity changed")
	}
	parts, err := bookdocx.MasterContents(doc.Book, doc.Language, doc.Version)
	if err != nil {
		return nav, err
	}
	paragraphs := map[string]string{}
	modules := map[string]*bookdocx.ReaderModule{}
	rows := map[string]bookdocx.ReaderRow{}
	prefix := fmt.Sprintf("master/book%d/%s/%s/t1/", doc.Book, doc.Language, doc.Version)
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil && p.SourceSlot != "" {
			if _, exists := paragraphs[p.SourceSlot]; exists {
				return nav, fmt.Errorf("duplicate navigation source slot %s", p.SourceSlot)
			}
			paragraphs[p.SourceSlot] = parentBook2Runs(p.Runs)
		}
		if m := node.Module; m != nil {
			if modules[m.Code] != nil {
				return nav, fmt.Errorf("duplicate navigation module %s", m.Code)
			}
			modules[m.Code] = m
		}
		if node.Table == nil {
			continue
		}
		for _, row := range node.Table.Rows {
			if len(row.Cells) != 3 || len(row.Cells[0]) != 1 {
				continue
			}
			slot := row.Cells[0][0].SourceSlot
			if !strings.HasPrefix(slot, prefix) || !strings.HasSuffix(slot, "/c1/p1") {
				continue
			}
			key := strings.TrimSuffix(slot, "/c1/p1")
			if _, exists := rows[key]; exists {
				return nav, fmt.Errorf("duplicate navigation contents row %s", key)
			}
			rows[key] = row
		}
	}
	delete(rows, strings.TrimSuffix(prefix, "/")+"/r1")
	for _, part := range parts {
		row, exists := rows[part.RowSlot]
		if !exists {
			if paragraphs[part.HeadingSlot] != "" {
				return nav, fmt.Errorf("navigation contents row missing for %s", part.HeadingSlot)
			}
			for _, code := range part.Modules {
				if m := modules[code]; m != nil && readerModuleHasContent(m.Content) {
					return nav, fmt.Errorf("navigation contents row missing for retained module %s", code)
				}
			}
			continue
		}
		delete(rows, part.RowSlot)
		if paragraphs[part.HeadingSlot] == "" {
			return nav, fmt.Errorf("navigation heading missing for %s", part.RowSlot)
		}
		text := func(cell []bookdocx.ReaderParagraph) string {
			var lines []string
			for _, p := range cell {
				if value := strings.TrimSpace(parentBook2Runs(p.Runs)); value != "" {
					lines = append(lines, value)
				}
			}
			return strings.Join(lines, " ")
		}
		entry := navigationContents{RowSlot: part.RowSlot, Title: text(row.Cells[1]), Purpose: text(row.Cells[2]), PurposeSlots: []string{part.RowSlot + "/c3"}}
		if entry.Title == "" {
			return nav, fmt.Errorf("navigation title missing for %s", part.RowSlot)
		}
		collectionOmitted, err := source.RecipeCollectionPurposeOmitted(part)
		if err != nil {
			return nav, err
		}
		entry.Purpose, entry.PurposeSlots, err = navigationPurpose(doc, part, entry.Purpose, modules, collectionOmitted, options...)
		if err != nil {
			return nav, err
		}
		entry.Target = navigationID(doc.Book, "part", part.HeadingSlot)
		nav.Contents = append(nav.Contents, entry)
		nav.Targets = append(nav.Targets, navigationTarget{ID: entry.Target, Slot: part.HeadingSlot, Kind: "part"})
	}
	if len(rows) != 0 || len(nav.Contents) == 0 {
		return nav, fmt.Errorf("navigation contents are missing or contain unknown rows")
	}
	if doc.Book == 1 && len(nav.References) > 0 {
		guide := modules["B1-03"]
		if guide == nil || !readerModuleHasContent(guide.Content) {
			return nav, fmt.Errorf("navigation reading guidance is missing")
		}
		nav.Targets = append(nav.Targets, navigationTarget{ID: navigationReadingGuideID(), Slot: "B1-03.title", Kind: "reading-guide"})
	}
	for _, ref := range nav.References {
		if doc.Book == 1 {
			continue
		}
		slot := ""
		if doc.Book == 2 {
			m := modules[ref.Module]
			if m == nil || ref.Entry < 0 || ref.Entry >= len(m.Content.Entries) {
				return nav, fmt.Errorf("navigation recipe occurrence is missing")
			}
			entry := m.Content.Entries[ref.Entry]
			if entry.ID != ref.RecipeID || entry.SourceKey != ref.SourceKey {
				return nav, fmt.Errorf("navigation recipe occurrence changed")
			}
			slot = fmt.Sprintf("selected-recipe-%d", ref.Number)
		}
		nav.Targets = append(nav.Targets, navigationTarget{ID: navigationRecipeID(doc.Book, ref), Slot: slot, Kind: "recipe"})
	}
	seen := map[string]bool{}
	for _, target := range nav.Targets {
		if seen[target.ID] {
			return nav, fmt.Errorf("duplicate navigation destination")
		}
		seen[target.ID] = true
	}
	return nav, nil
}

func (n navigationDocument) digest() string {
	data, _ := json.Marshal(n)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
