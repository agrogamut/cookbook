package book

import (
	"bytes"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func navigationTestElement(t *testing.T, document []byte, attribute, value string) *html.Node {
	t.Helper()
	nodes := compactHTMLNodes(t, string(document), func(n *html.Node) bool {
		return n.Type == html.ElementNode && navigationAttr(n, attribute) == value
	})
	if len(nodes) != 1 {
		t.Fatalf("expected one element with %s=%q, got %d", attribute, value, len(nodes))
	}
	return nodes[0]
}

func TestNavigationLegacyManifestUsesRenderedInventory(t *testing.T) {
	_, set := pairReferenceFixture(t)
	set.Book1.Sections = []Section{recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections))}
	refs := []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}
	for _, book := range []int{1, 2} {
		kind, metadata, model := Kind1, set.Book1.Metadata, any(set.Book1)
		if book == 2 {
			kind, metadata, model = Kind2, set.Book2.Metadata, set.Book2
		}
		var rendered bytes.Buffer
		if err := RenderHTML(&rendered, kind, metadata, model); err != nil {
			t.Fatal(err)
		}
		body, nav, err := applyLegacyNavigation(rendered.Bytes(), book, refs)
		if err != nil {
			t.Fatal(err)
		}
		if len(nav.Contents) == 0 || len(nav.Targets) < len(nav.Contents) || len(nav.References) != 1 {
			t.Fatal("legacy inventory lost contents or paired references")
		}
		for _, entry := range nav.Contents {
			if entry.Title == "" || entry.Purpose == "" || len(entry.PurposeSlots) == 0 {
				t.Fatalf("legacy contents lack source text: %+v", entry)
			}
			if book == 2 && entry.Target == set.Book2.MealSections[0].NavigationTarget() && (strings.Contains(entry.Purpose, refs[0].Title) || !strings.Contains(entry.Purpose, "selected for this meal")) {
				t.Fatal("chapter purpose duplicated an unlinked recipe instead of its rendered summary")
			}
		}
		if book == 2 && !strings.Contains(string(body), navigationReadingGuideID()) {
			t.Fatal("reciprocal reference does not bind the Book 1 occurrence")
		}
		standalone, local, err := standaloneLegacyNavigation(body)
		if err != nil || local == nil || local.CrossBookPages {
			t.Fatalf("standalone compatibility: %v", err)
		}
		if book == 1 {
			guide := navigationTestElement(t, standalone, "id", navigationReadingGuideID())
			if navigationNodeText(guide) != "How to use both books" || strings.Contains(readerVisibleText(t, string(standalone)), refs[0].Title) {
				t.Fatal("standalone guide lost its heading or retained the recipe list")
			}

			before := navigationTestElement(t, body, "data-navigation-fixed", "B1-LETTER-01")
			after := navigationTestElement(t, standalone, "data-navigation-fixed", "B1-LETTER-01")
			if navigationNodeText(before) == "" || navigationNodeText(before) != navigationNodeText(after) {
				t.Fatal("standalone navigation changed the unrelated letter gap")
			}
		} else {
			back := navigationTestElement(t, standalone, "class", "recipe-return")
			if navigationNodeText(back) != "" || navigationAttr(back, "data-navigation-remote") != "" {
				t.Fatal("standalone Book 2 retained an already-added reciprocal page suffix")
			}
			card := navigationTestElement(t, standalone, "id", navigationRecipeID(2, refs[0]))
			if !strings.Contains(navigationNodeText(card), refs[0].Title) {
				t.Fatal("standalone Book 2 lost its recipe text")
			}
		}
		if err := validateSingleNavigation(standalone, *local); err != nil {
			t.Fatal(err)
		}
		changed := refs[0]
		changed.SourceKey += "changed"
		if _, _, err := applyLegacyNavigation(rendered.Bytes(), book, []bookdocx.RecipeReference{changed}); err == nil {
			t.Fatal("a different source acquired the same rendered destination")
		}
		if _, _, err := applyLegacyNavigation(rendered.Bytes(), book, append(refs, refs[0])); err == nil {
			t.Fatal("duplicate recipe occurrence accepted")
		}
	}
}
