package book

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestNavigationLegacyPurposeUsesRenderedFields(t *testing.T) {
	root := parseParentHTML(t, `<html><body><table><tr><td data-navigation-purpose="source-section"></td></tr></table><section id="source-section"><h2>Record</h2><table><tr><th>Date</th><th>Observation</th></tr><tr><td></td><td></td></tr></table></section></body></html>`)
	var section, cell *html.Node
	_ = navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "id") == "source-section" {
			section = n
		}
		if navigationAttr(n, "data-navigation-purpose") != "" {
			cell = n
		}
		return nil
	})
	var before, after bytes.Buffer
	if err := html.Render(&before, section); err != nil {
		t.Fatal(err)
	}
	if err := completeLegacyContentsPurposes(root); err != nil {
		t.Fatal(err)
	}
	if navigationNodeText(cell) != "Date; Observation" || !strings.Contains(navigationAttr(cell, "data-navigation-purpose-sources"), "source-section/table[0]/tbody[0]/tr[0]/th[1]") {
		t.Fatal("contents did not preserve exact field text and provenance")
	}
	if err := html.Render(&after, section); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Bytes(), after.Bytes()) {
		t.Fatal("contents changed the source section")
	}
}

func TestNavigationLegacyPurposeRejectsSourceFailures(t *testing.T) {
	for _, tc := range []struct{ name, source, purpose, attr string }{
		{"missing", "", "", ""},
		{"ambiguous", `<section id="target"><h3>Field</h3></section><section id="target"><h3>Field</h3></section>`, "", ""},
		{"title-only", `<section id="target"><h2>Title</h2></section>`, "", ""},
		{"altered-purpose", `<section id="target"><p class="block-purpose">Source purpose</p></section>`, "Changed purpose", `data-navigation-purpose-source="section.purpose"`},
		{"unbound-purpose", `<section id="target"><p>Source purpose</p></section>`, "Source purpose", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := parseParentHTML(t, `<html><body><table><tr><td data-navigation-purpose="target" `+tc.attr+`>`+tc.purpose+`</td></tr></table>`+tc.source+`</body></html>`)
			if err := completeLegacyContentsPurposes(root); err == nil {
				t.Fatal("accepted unavailable or changed purpose source")
			}
		})
	}
}

func TestNavigationLegacyFixedTitleAndPrescriptionPurpose(t *testing.T) {
	for _, purpose := range []string{"Attached as provided.", "To be completed by the examining doctor."} {
		target := navigationID(1, "fixed", "B1-PRESCRIPTION-01")
		root := parseParentHTML(t, fmt.Sprintf(`<html><body><table><tr><td data-navigation-title="%s"></td><td data-navigation-purpose="%s"></td></tr></table><section data-navigation-fixed="B1-PRESCRIPTION-01"><div class="page-head"><p class="kicker">Clinical</p><h2>Prescription &amp; Recommendation</h2><p class="block-purpose">%s</p></div></section></body></html>`, target, target, purpose))
		if err := completeLegacyContentsPurposes(root); err != nil {
			t.Fatal(err)
		}
		_ = navigationWalk(root, func(n *html.Node) error {
			if navigationAttr(n, "data-navigation-purpose") != "" && navigationNodeText(n) != purpose {
				t.Error("prescription purpose was inferred instead of copied")
			}
			if navigationAttr(n, "data-navigation-title") != "" && navigationNodeText(n) != "Prescription & Recommendation" {
				t.Error("fixed title lost its template source")
			}
			return nil
		})
	}
}

func TestNavigationLegacyContentsInventoryAndHold(t *testing.T) {
	b1 := Book1{Sections: []Section{{BlockID: "B1-003", Title: "Growth record"}}}
	entries, err := b1.NavigationContents()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, entry := range entries {
		keys = append(keys, entry.BlockID)
	}
	if strings.Join(keys, ",") != "B1-LETTER-01,B1-003,B1-SIGNOFF-01,B1-PRESCRIPTION-01,B1-END-01" {
		t.Fatalf("legacy Book 1 contents order: %v", keys)
	}
	b1.Sections = append(b1.Sections, b1.Sections[0])
	if _, err := b1.NavigationContents(); err == nil {
		t.Fatal("duplicate source sections shared a target")
	}
	_, set := pairReferenceFixture(t)
	entries, err = set.Book2.NavigationContents()
	if err != nil || len(entries) != 6 || !entries[2].Chapter || entries[3].Target != set.Book2.MealSections[0].Recipes[0].NavigationTarget() {
		t.Fatalf("legacy Book 2 contents lost exact occurrences: %v %v", entries, err)
	}
	set.Book2.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	entries, err = set.Book2.NavigationContents()
	if err != nil || len(entries) != 4 {
		t.Fatalf("held Book 2 contents include absent recipes: %v %v", entries, err)
	}
	for _, entry := range entries {
		if !entry.Fixed {
			t.Fatal("held Book 2 retained a recipe destination")
		}
	}
}

func TestNavigationLegacyChapterPurposeUsesRenderedSummary(t *testing.T) {
	root := parseParentHTML(t, `<html><body><table><tr><td data-navigation-purpose="chapter"></td></tr></table><section id="chapter"><h2>Lunch</h2><p data-navigation-description="chapter-summary">2 recipes selected for this meal.</p><ul><li><span>17</span><span>Recorded dish A</span><span>page pending</span></li><li><span>18</span><span>Recorded dish B</span></li></ul></section></body></html>`)
	if err := completeLegacyContentsPurposes(root); err != nil {
		t.Fatal(err)
	}
	_ = navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "data-navigation-purpose") != "" && navigationNodeText(n) != "2 recipes selected for this meal." {
			t.Error("chapter purpose lost its source summary or copied unlinked recipe names")
		}
		return nil
	})
}
