package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestNavigationLegacyDentalPurposeUsesVisibleSource(t *testing.T) {
	for _, state := range []string{"ordinary", "held"} {
		t.Run(state, func(t *testing.T) {
			meta, model := compactLegacyFixture(Kind1, false)
			book := model.(Book1)
			book.Sections = []Section{dentalSection("B1-42"), dentalSection("B1-45")}
			if state == "held" {
				book.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			}
			before, _ := json.Marshal(book)
			entries, err := book.NavigationContents()
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if dentalTitle(entry.BlockID) != "" && (entry.Purpose != "" || entry.PurposeSource != "") {
					t.Fatal("dental contents retained the omitted record-gap notice")
				}
			}
			var output bytes.Buffer
			if err := RenderHTML(&output, Kind1, meta, book); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				code     string
				headings []string
			}{
				{"B1-42", []string{"1. Understanding Tooth Eruption", "2. Primary Teeth Eruption Sequence", "3. Permanent Teeth Eruption Sequence", "4. Tooth Eruption Observations", "5. Personalised Tooth Eruption Record", "6. When to Seek Dental Review"}},
				{"B1-45", []string{"1. Importance of Regular Dental Visits", "2. Dental Visit History", "3. Dental Examination Record", "4. Treatment and Preventive Care", "5. Dentist's Advice", "6. Follow-up Plan", "7. Parent's Questions and Observations"}},
			} {
				target := dentalSection(tc.code).NavigationTarget()
				sections := compactHTMLNodes(t, output.String(), func(n *html.Node) bool { return navigationAttr(n, "id") == target })
				cells := compactHTMLNodes(t, output.String(), func(n *html.Node) bool { return navigationAttr(n, "data-navigation-purpose") == target })
				if len(sections) != 1 || len(cells) != 1 || navigationNodeText(cells[0]) != strings.Join(tc.headings, "; ") {
					t.Fatalf("%s contents did not use the exact visible source headings", tc.code)
				}
				if strings.Contains(output.String(), dentalRecordGap(tc.code)) || strings.Contains(output.String(), dentalOriginalGap(tc.code)) {
					t.Fatalf("%s restored an omitted absence notice", tc.code)
				}
				var sources []string
				if err := json.Unmarshal([]byte(navigationAttr(cells[0], "data-navigation-purpose-sources")), &sources); err != nil || len(sources) != len(tc.headings) {
					t.Fatalf("%s contents lost source paths: %v", tc.code, err)
				}
				for i, source := range sources {
					matches := 0
					_ = navigationWalk(sections[0], func(n *html.Node) error {
						if n.Type == html.ElementNode && navigationNodePath(sections[0], n) == source && navigationNodeText(n) == tc.headings[i] && strings.HasPrefix(navigationAttr(n, "data-source"), dentalSourcePrefix) {
							matches++
						}
						return nil
					})
					if matches != 1 {
						t.Fatalf("%s purpose source is missing or ambiguous: %s", tc.code, source)
					}
				}
				var body bytes.Buffer
				if err := html.Render(&body, sections[0]); err != nil {
					t.Fatal(err)
				}
				cell := fmt.Sprintf(`<table><tr><td data-navigation-purpose="%s"></td></tr></table>`, target)
				if err := completeLegacyContentsPurposes(parseParentHTML(t, cell+body.String())); err != nil {
					t.Fatalf("%s retained-source control rejected: %v", tc.code, err)
				}
				for _, bad := range []struct{ name, content, errorText string }{
					{"missing", cell, "legacy contents destination is missing: "},
					{"duplicate", cell + body.String() + body.String(), "legacy contents destination is ambiguous: "},
					{"title-only", cell + fmt.Sprintf(`<section id="%s"><h2>%s</h2></section>`, target, dentalTitle(tc.code)), "legacy contents purpose has no retained source: "},
					{"restored-gap", fmt.Sprintf(`<table><tr><td data-navigation-purpose="%s" data-navigation-purpose-source="%s.purpose">%s</td></tr></table>`, target, tc.code, dentalRecordGap(tc.code)) + body.String(), "legacy contents purpose has no matching source: "},
				} {
					if err := completeLegacyContentsPurposes(parseParentHTML(t, bad.content)); err == nil || err.Error() != bad.errorText+target {
						t.Fatalf("%s %s source guard: %v", tc.code, bad.name, err)
					}
				}
			}
			after, _ := json.Marshal(book)
			if !bytes.Equal(before, after) || !exactDentalSection(book.Sections[0]) || !exactDentalSection(book.Sections[1]) {
				t.Fatal("contents projection changed raw dental source or audit notices")
			}
		})
	}
}

func TestNavigationLegacyDentalPurposeRejectsChangedSections(t *testing.T) {
	for _, code := range []string{"B1-42", "B1-45"} {
		t.Run(code, func(t *testing.T) {
			for _, change := range []struct {
				name   string
				mutate func(*Section)
			}{
				{"purpose", func(s *Section) { s.Purpose += " changed" }},
				{"source", func(s *Section) { s.BlockID = "LAYOUT-DENTAL-WRONG-OWNER" }},
				{"title", func(s *Section) { s.Title += " changed" }},
				{"covers", func(s *Section) { s.Covers = []string{"Changed source"} }},
				{"page-policy", func(s *Section) { s.StartsPart = false }},
			} {
				section := dentalSection(code)
				change.mutate(&section)
				book := Book1{Sections: []Section{section}}
				if _, err := book.NavigationContents(); err == nil || err.Error() != "legacy dental source section identity changed" {
					t.Fatalf("%s %s changed dental source accepted: %v", code, change.name, err)
				}
			}
			book := Book1{Sections: []Section{dentalSection(code), dentalSection(code)}}
			if _, err := book.NavigationContents(); err == nil {
				t.Fatal("duplicate dental owner accepted")
			}
		})
	}
}

func TestNavigationLegacyRejectsIncompleteFixtureIdentities(t *testing.T) {
	for _, section := range []Section{{Title: "Synthetic section"}, {BlockID: "LAYOUT-SECTION"}} {
		if _, err := (Book1{Sections: []Section{section}}).NavigationContents(); err == nil {
			t.Fatal("missing section identity or title accepted")
		}
	}
	for _, recipe := range []RecipeCard{{Number: 1, Title: "Synthetic recipe"}, {RecipeID: "LAYOUT-RECIPE", Number: 1}} {
		book := Book2{MealSections: []MealSection{{Title: "Synthetic meal", Recipes: []RecipeCard{recipe}}}}
		if _, err := book.NavigationContents(); err == nil {
			t.Fatal("missing recipe identity or title accepted")
		}
	}
}
