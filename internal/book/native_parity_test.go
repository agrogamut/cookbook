package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func parityStrings(v reflect.Value, prefix string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(prefix)
	case reflect.Pointer:
		if !v.IsNil() {
			parityStrings(v.Elem(), prefix)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				parityStrings(v.Field(i), prefix+"_"+v.Type().Field(i).Name)
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			parityStrings(v.Index(i), fmt.Sprintf("%s_%d", prefix, i))
		}
	}
}

func parityTracker() TrackerSpec {
	return TrackerSpec{Columns: []string{"", "", ""}, Rows: 3, Prefilled: [][]string{{"", ""}, {"", ""}}}
}

func paritySet(t *testing.T, language string) Set {
	t.Helper()
	set := Set{Book1: Book1{Metadata: Metadata{Language: language}}, Book2: Book2{Metadata: Metadata{Language: language}}}
	set.Book1.SignoffCredits = []CreditRow{{Role: "PARITY_B1_Credit_Role", Name: "PARITY_B1_Credit_Name"}, {Role: "PARITY_B1_Clinical_Role"}}
	ids := make([]string, 0, len(blockTemplate))
	for id := range blockTemplate {
		ids = append(ids, id)
	}
	for _, id := range []string{"B1-CONNECT-01", "B1-FOODGROUPS-01", "B1-NUTRITION-01", "B1-DATAQUALITY-01", "B1-WHYFIT-01", "B1-RECIPEINDEX-01"} {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		templateID := blockTemplate[id]
		if templateID == "" {
			templateID = id
		}
		s := Section{Covers: []string{""}}
		switch templateID {
		case "B1-PROFILE-01", "B1-DEV-01", "B1-VAX-01", "B1-NUTRITION-01", "B1-FOODGROUPS-01", "B1-DATAQUALITY-01":
			s.Rows = []Row{{}}
		case "B1-GROWTH-01":
			s.Growth = []GrowthRow{{}}
		case "B1-DAILY-01":
			tracker := parityTracker()
			s.Domains = []DailyDomain{{Tracker: &tracker}}
		case "B1-ILLNESS-01":
			s.Illness = []IllnessBlock{{}}
			s.Trackers = []TrackerSpec{parityTracker()}
		case "B1-TRACKER-01":
			s.Prose = []string{""}
			s.Trackers = []TrackerSpec{parityTracker()}
		case "B1-STAGE-01":
			s.Stage = &StagePage{Current: &AgeStage{}, Prev: &AgeStage{}, Next: &AgeStage{}}
			s.WeeklyMealPlan = []MealPlanCategory{{Rows: []MealPlanRow{{}}}}
		case "B1-SAFETY-01":
			tracker := parityTracker()
			s.Safety = &SafetyCard{Confirmed: []string{""}, Suspected: []string{""}, Rules: []Row{{}}, Choking: []ChokingRule{{}}, ReactionLog: &tracker}
		case "B1-REFS-01":
			s.Refs = []EvidenceSource{{}}
		case "B1-CONNECT-01", "B1-WHYFIT-01":
			s.Prose = []string{""}
		case "B1-RECIPEINDEX-01":
			s.RecipeLinkIndex = []ChapterRange{{ChapterNumber: 1, RecipeCount: 1, FirstRecipeNumber: 1, LastRecipeNumber: 1, RecipeIDs: []string{""}}}
		case "B1-RED-01":
			s.Callout = &Callout{Severity: "warning"}
		}
		parityStrings(reflect.ValueOf(&s).Elem(), "PARITY_"+strings.ReplaceAll(id, "-", "_"))
		s.BlockID, s.TemplateID = id, templateID
		if s.Stage != nil {
			s.Stage.Facet = stageFacet[id]
		}
		if s.Callout != nil {
			s.Callout.Severity = "warning"
		}
		if doctorApproachEligible[id] {
			if err := json.Unmarshal([]byte(`{"doctor_approach_note":{"text":"PARITY_`+strings.ReplaceAll(id, "-", "_")+`_DoctorNote"}}`), &s); err != nil {
				t.Fatal(err)
			}
		}
		set.Book1.Sections = append(set.Book1.Sections, s)
	}
	return set
}

var parityMarker = regexp.MustCompile(`PARITY_[A-Za-z0-9_]+`)

func printedParityMarkers(t *testing.T, content string) []string {
	t.Helper()
	nodes := compactHTMLNodes(t, content, func(n *html.Node) bool { return n.Type == html.TextNode })
	var markers []string
	for _, node := range nodes {
		markers = append(markers, parityMarker.FindAllString(node.Data, -1)...)
	}
	return markers
}

func parityHTML(t *testing.T, set Set) (string, string) {
	return parityBookHTML(t, set, 1)
}

func parityBookHTML(t *testing.T, set Set, number int) (string, string) {
	t.Helper()
	var before, after bytes.Buffer
	kind, meta, data := Kind1, set.Book1.Metadata, any(set.Book1)
	options := ReaderOptions{Book1: &set.Book1}
	if number == 2 {
		kind, meta, data = Kind2, set.Book2.Metadata, set.Book2
		options = ReaderOptions{Book2: &set.Book2}
	}
	// Sentinel fidelity is an internal contract, separate from parent acceptance.
	if err := renderBookHTML(&before, kind, meta, data); err != nil {
		t.Fatal(err)
	}
	native := NativeBindings(profile.Stored{}, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[number-1])
	if err != nil {
		t.Fatal(err)
	}
	if err := renderReaderDocument(&after, doc, options); err != nil {
		t.Fatal(err)
	}
	return before.String(), after.String()
}

func parityBook2(t *testing.T, language string) Set {
	t.Helper()
	set := Set{Book1: Book1{Metadata: Metadata{Language: language}}, Book2: Book2{
		SafetySOP: []SafetyGuideline{{}}, ChokingHazards: []string{""},
		SignoffCredits: []CreditRow{{}},
		MealSections: []MealSection{{Recipes: []RecipeCard{{
			Number: 1, Ingredients: []IngredientLine{{}}, MethodSteps: []string{""},
			SelectionReasons: []string{""}, NutritionTags: []string{""},
			Meta: []RecipeMeta{{}}, Nutrition: &RecipeNutrition{Coverage: 0.73, CoveragePct: 73},
		}}}},
	}}
	parityStrings(reflect.ValueOf(&set.Book2).Elem(), "PARITY_B2")
	set.Book2.Metadata.Language = language
	set.Book2.MealSections[0].Title = "Breakfast"
	if err := json.Unmarshal([]byte(`{"modification_note":{"text":"PARITY_B2_FeedingNote"}}`), &set.Book2.MealSections[0].Recipes[0]); err != nil {
		t.Fatal(err)
	}
	return set
}

func TestNativePreservesMainPrintedRecipeFields(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := parityBook2(t, language)
			before, after := parityBookHTML(t, set, 2)
			markers := map[string]bool{}
			for _, marker := range printedParityMarkers(t, before) {
				markers[marker] = true
			}
			if len(markers) < 25 {
				t.Fatalf("positive control exercised only %d printed source fields", len(markers))
			}
			for marker := range markers {
				if !strings.Contains(after, marker) {
					t.Errorf("main prints a field absent from the reader: %s", marker)
				}
			}
			t.Logf("compared %d distinct main-printed recipe and profile fields", len(markers))
		})
	}
}

func TestNativePreservesMainPrintedSectionFields(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := paritySet(t, language)
			original, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			before, after := parityHTML(t, set)
			markers := map[string]bool{}
			for _, marker := range printedParityMarkers(t, before) {
				markers[marker] = true
			}
			if len(markers) < 250 {
				t.Fatalf("positive control exercised only %d printed source fields", len(markers))
			}
			for marker := range markers {
				// Parent stage labels replace these internal IDs in PrepareParentReader.
				if strings.HasSuffix(marker, "Stage_Prev_StageName") || strings.HasSuffix(marker, "Stage_Next_StageName") {
					continue
				}
				if !strings.Contains(after, marker) {
					t.Errorf("main prints a field absent from the reader: %s", marker)
				}
			}
			current, err := json.Marshal(set)
			if err != nil || !bytes.Equal(original, current) {
				t.Fatal("rendering changed the assembled set")
			}
			if dir := os.Getenv("BOOK_PARITY_EVIDENCE"); dir != "" {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				for name, content := range map[string]string{"main": before, "reader": after} {
					if err := os.WriteFile(filepath.Join(dir, language+"-"+name+".html"), []byte(content), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Logf("compared %d distinct main-printed source fields", len(markers))
		})
	}
}
