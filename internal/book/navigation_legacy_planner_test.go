package book

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestNavigationLegacyPlannerSelectionVisibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rows    []string
		held    bool
		visible bool
		state   string
		gap     string
	}{
		{"none", nil, false, false, "not_selected", plannerMissing},
		{"empty", []string{}, false, false, "not_selected", plannerMissing},
		{"held-none", nil, true, false, "not_selected", plannerMissing},
		{"held-empty", []string{}, true, false, "not_selected", plannerMissing},
		{"selected", []string{plannerID(81, 2)}, false, true, "selected", ""},
		{"held-selected", []string{plannerID(81, 2)}, true, true, "selected", ""},
		{"held-withheld", []string{plannerID(81, 5)}, true, true, "all_selected_rows_withheld", plannerHeldEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta, model := compactLegacyFixture(Kind1, false)
			book := model.(Book1)
			book.PlannerRows = tc.rows
			if tc.held {
				book.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			}
			before, err := json.Marshal(book)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := plannerSelection(book)
			if err != nil || audit.State != tc.state || audit.Gap != tc.gap || audit.SourceSHA256 != plannerWordSHA {
				t.Fatalf("planner audit changed: %+v, %v", audit, err)
			}
			projected, err := parentLegacyPlanner(book)
			if err != nil {
				t.Fatal(err)
			}
			plannerCount := 0
			for _, section := range projected.(Book1).Sections {
				if section.BlockID == "B1-PLANNER-SOURCE-01" {
					plannerCount++
					if section.Planner == nil || section.Planner.gap != tc.gap || (len(section.Planner.blocks) > 0) != (len(audit.Effective) > 0) {
						t.Fatal("planner projection lost selected rows or the held-empty caution")
					}
				}
			}
			want := 0
			if tc.visible {
				want = 1
			}
			if plannerCount != want {
				t.Fatalf("planner sections = %d, want %d", plannerCount, want)
			}
			entries, err := projected.(Book1).NavigationContents()
			if err != nil {
				t.Fatal(err)
			}
			entryCount := 0
			for _, entry := range entries {
				if entry.BlockID == "B1-PLANNER-SOURCE-01" {
					entryCount++
				}
			}
			if entryCount != want {
				t.Fatalf("planner contents entries = %d, want %d", entryCount, want)
			}
			var output bytes.Buffer
			if err := RenderHTML(&output, Kind1, meta, book); err != nil {
				t.Fatal(err)
			}
			target := (Section{BlockID: "B1-PLANNER-SOURCE-01"}).NavigationTarget()
			sections := compactHTMLNodes(t, output.String(), func(n *html.Node) bool { return navigationAttr(n, "id") == target })
			purposes := compactHTMLNodes(t, output.String(), func(n *html.Node) bool { return navigationAttr(n, "data-navigation-purpose") == target })
			if len(sections) != want || len(purposes) != want || strings.Contains(output.String(), plannerMissing) {
				t.Fatal("planner body and contents visibility differ from validated selection")
			}
			if tc.visible {
				var sources []string
				if err := json.Unmarshal([]byte(navigationAttr(purposes[0], "data-navigation-purpose-sources")), &sources); err != nil || len(sources) == 0 || navigationNodeText(purposes[0]) == "" {
					t.Fatal("retained planner purpose has no visible source binding")
				}
				for _, source := range sources {
					matches := 0
					_ = navigationWalk(sections[0], func(n *html.Node) error {
						if n.Type == html.ElementNode && navigationNodePath(sections[0], n) == source && navigationNodeText(n) != "" {
							matches++
						}
						return nil
					})
					if matches != 1 {
						t.Fatal("planner purpose source is missing or ambiguous")
					}
				}
			}
			if strings.Contains(output.String(), plannerHeldEmpty) != (tc.gap == plannerHeldEmpty) {
				t.Fatal("held-empty caution visibility changed")
			}
			if len(audit.Effective) > 0 {
				text := navigationNodeText(sections[0])
				for _, d := range []int{plannerHeading(81), 1253, 1256, 1285} {
					if !strings.Contains(text, plannerText(d)) {
						t.Fatal("selected planner heading, instructions or caution is missing")
					}
				}
				tables := plannerHTMLTables(t, output.String())
				if len(tables) != 1 || len(tables[0]) != 3 || !reflect.DeepEqual(tables[0][1], PlannerRowChoices()[0].Header) || !reflect.DeepEqual(tables[0][2], PlannerRowChoices()[0].Rows[0].Cells) {
					t.Fatal("selected planner form changed its source cells or included unselected rows")
				}
			}
			after, err := json.Marshal(book)
			if err != nil {
				t.Fatal(err)
			}
			afterAudit, err := plannerSelection(book)
			if err != nil || !bytes.Equal(before, after) || !reflect.DeepEqual(audit, afterAudit) {
				t.Fatal("display projection changed raw planner selection or audit")
			}
		})
	}
}

func TestNavigationLegacyPlannerRejectsInvalidSelection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*Book1)
		want  string
	}{
		{"unknown", func(b *Book1) { b.PlannerRows = []string{"not-a-source-row"} }, "unknown planner row"},
		{"duplicate", func(b *Book1) { b.PlannerRows = []string{plannerID(81, 2), plannerID(81, 2)} }, "duplicate planner row"},
		{"injected", func(b *Book1) {
			b.Sections = append(b.Sections, Section{BlockID: "B1-PLANNER-SOURCE-01", TemplateID: "B1-PLANNER-SOURCE-01", Title: "Complete Daily Planner", Planner: &plannerView{}})
		}, "book: injected planner source section"},
		{"unscoped-held", func(b *Book1) {
			b.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			b.Sections = append(b.Sections, Section{BlockID: "B1-032", Title: "Recorded planner"})
		}, "unscoped daily planner content requires review during the feeding hold"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta, model := compactLegacyFixture(Kind1, false)
			book := model.(Book1)
			tc.alter(&book)
			before, err := json.Marshal(book)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := RenderHTML(&output, Kind1, meta, book); err == nil || !strings.Contains(err.Error(), tc.want) || output.Len() != 0 {
				t.Fatalf("invalid planner input did not reject before output: %v", err)
			}
			if tc.name == "unscoped-held" {
				if _, err := parentLegacyPlanner(book); err == nil || err.Error() != tc.want {
					t.Fatalf("empty selection bypassed the direct held-source guard: %v", err)
				}
			}
			after, err := json.Marshal(book)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("rejection changed raw planner input")
			}
		})
	}
}

func TestDentalPagePolicySurvivesHoldProjection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		codes []string
	}{
		{"eruption-first", []string{"B1-42", "B1-45"}},
		{"visits-first", []string{"B1-45", "B1-42"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta, model := compactLegacyFixture(Kind1, false)
			book := model.(Book1)
			book.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			book.Sections = []Section{dentalSection(tc.codes[0]), dentalSection(tc.codes[1])}
			before, err := json.Marshal(book)
			if err != nil {
				t.Fatal(err)
			}
			display := book
			applyBook1RecipeHold(&display, book.RecipeHold)
			for _, section := range display.Sections {
				if !exactDentalSection(section) || !section.StartsPart || section.RecipeHold != book.RecipeHold {
					t.Fatal("hold projection changed canonical dental source or page policy")
				}
			}
			var output bytes.Buffer
			if err := RenderHTML(&output, Kind1, meta, book); err != nil {
				t.Fatal(err)
			}
			for _, code := range tc.codes {
				target := dentalSection(code).NavigationTarget()
				sections := compactHTMLNodes(t, output.String(), func(n *html.Node) bool { return navigationAttr(n, "id") == target })
				if len(sections) != 1 || !strings.Contains(navigationNodeText(sections[0]), dentalTitle(code)) {
					t.Fatal("held dental source is missing or ambiguous")
				}
			}
			after, err := json.Marshal(book)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("hold projection changed raw dental source")
			}
		})
	}
}

func TestDentalNormalizationRejectsTamperedSource(t *testing.T) {
	for _, code := range []string{"B1-42", "B1-45"} {
		for _, change := range []struct {
			name   string
			mutate func(*Section)
		}{
			{"page-flag", func(s *Section) { s.StartsPart = false }},
			{"meal-plan", func(s *Section) { s.WeeklyMealPlan = []MealPlanCategory{{}} }},
			{"recipe-index", func(s *Section) { s.RecipeLinkIndex = []ChapterRange{{}} }},
		} {
			t.Run(code+"-"+change.name, func(t *testing.T) {
				for _, held := range []bool{false, true} {
					meta, model := compactLegacyFixture(Kind1, false)
					book := model.(Book1)
					if held {
						book.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
					}
					book.Sections = []Section{dentalSection("B1-42"), dentalSection("B1-45")}
					for i := range book.Sections {
						if book.Sections[i].BlockID == code {
							change.mutate(&book.Sections[i])
						}
					}
					before, err := json.Marshal(book)
					if err != nil {
						t.Fatal(err)
					}
					var output bytes.Buffer
					if err := RenderHTML(&output, Kind1, meta, book); err == nil || err.Error() != "legacy dental source section identity changed" || output.Len() != 0 {
						t.Fatalf("dental normalization accepted changed source (held=%v): %v", held, err)
					}
					after, err := json.Marshal(book)
					if err != nil || !bytes.Equal(before, after) {
						t.Fatal("rejection changed raw dental source")
					}
				}
			})
		}
	}
}
