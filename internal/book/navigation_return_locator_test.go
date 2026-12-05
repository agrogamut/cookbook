package book

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestNavigationLegacyReturnLocatorKeepsLabelAndPage(t *testing.T) {
	_, set := navigationPreparationFixture(t, "available")
	before := nativeObjectHash(set)
	refs := []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}
	var rendered bytes.Buffer
	if err := RenderHTML(&rendered, Kind2, set.Book2.Metadata, set.Book2); err != nil {
		t.Fatal(err)
	}
	body, nav, err := applyLegacyNavigation(rendered.Bytes(), 2, refs)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(nav.References, refs) {
		t.Fatal("locator changed the selected occurrence inventory")
	}
	for _, rule := range []string{
		`.navigation-page{display:inline-block;min-width:4ch;white-space:nowrap;font-variant-numeric:tabular-nums;text-align:right}`,
		`.navigation-locator{display:inline-block;white-space:nowrap}`,
	} {
		if !strings.Contains(string(body), rule) {
			t.Fatalf("rendered locator lost its print rule: %s", rule)
		}
	}
	pages := [2]navigationPages{{Count: 999, Targets: map[string]int{}}, {Count: 1, Targets: map[string]int{}}}
	for _, target := range nav.Targets {
		pages[1].Targets[target.ID] = 1
	}
	for _, number := range []int{1, 10, 999} {
		t.Run(strconv.Itoa(number), func(t *testing.T) {
			pages[0].Targets[navigationReadingGuideID()] = number
			filled, err := fillNavigationPages(body, pages, false)
			if err != nil {
				t.Fatal(err)
			}
			locators := compactHTMLNodes(t, string(filled), func(n *html.Node) bool { return compactClass(n, "navigation-locator") })
			if len(locators) != 1 {
				t.Fatalf("got %d grouped return locators, want one", len(locators))
			}
			locator := locators[0]
			label, page := locator.FirstChild, locator.LastChild
			if label == nil || page == nil || label == page || label.Type != html.TextNode || label.Data != "p. " || label.NextSibling != page || page.NextSibling != nil || !compactClass(page, "navigation-page") {
				t.Fatal("page label and number are not the same indivisible group")
			}
			if navigationAttr(page, "data-navigation-book") != "1" || navigationAttr(page, "data-navigation-target") != navigationReadingGuideID() || navigationNodeText(page) != strconv.Itoa(number) {
				t.Fatal("grouped locator changed its measured page or destination")
			}
			ret := locator.Parent
			if !compactClass(ret, "recipe-return") || navigationAttr(ret, "data-navigation-remote") != "1" || navigationAttr(ret, "data-recipe-return") != navigationRecipeID(2, refs[0]) || navigationNodeText(ret) != fmt.Sprintf("Using this recipe with Book 1: see How to use both books, p. %d", number) {
				t.Fatal("grouping changed the return wording or occurrence identity")
			}
			standalone, single, err := standaloneLegacyNavigation(filled)
			if err != nil || single == nil {
				t.Fatalf("standalone cleanup: %v", err)
			}
			ret = navigationTestElement(t, standalone, "class", "recipe-return")
			if navigationNodeText(ret) != "" || navigationAttr(ret, "data-navigation-remote") != "" {
				t.Fatal("standalone output retained an incomplete remote locator")
			}
			if err := validateSingleNavigation(standalone, *single); err != nil {
				t.Fatal(err)
			}
		})
	}
	delete(pages[0].Targets, navigationReadingGuideID())
	if output, err := fillNavigationPages(body, pages, false); err == nil || err.Error() != "navigation reference has no measured destination: book 1 "+navigationReadingGuideID() || len(output) != 0 {
		t.Fatalf("unmeasured grouped destination reached output: %v", err)
	}
	if nativeObjectHash(set) != before {
		t.Fatal("locator rendering changed the assembled source")
	}
}
