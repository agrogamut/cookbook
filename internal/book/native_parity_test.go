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
	"github.com/madamgy/recipie/internal/models"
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

func paritySelectedSection(section *Section) {
	if section.BlockID != "B1-023" && section.BlockID != "B1-024" {
		return
	}
	for i := range section.Trackers {
		section.Trackers[i].Prefilled = nil
		section.Trackers[i].Columns = nil
	}
	for i := range section.Domains {
		if tracker := section.Domains[i].Tracker; tracker != nil {
			tracker.Prefilled = nil
			tracker.Columns = nil
		}
	}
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
			original, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			native := NativeBindings(profile.Stored{}, set)
			rawSafety, err := json.Marshal(native.Books[1].Modules["B2-07"])
			if err != nil {
				t.Fatal(err)
			}
			before, after := parityBookHTML(t, set, 2)
			markers := map[string]bool{}
			for _, marker := range printedParityMarkers(t, before) {
				markers[marker] = true
			}
			if len(markers) < 25 {
				t.Fatalf("positive control exercised only %d printed source fields", len(markers))
			}
			safety := set.Book2.SafetySOP[0]
			for _, value := range []string{safety.SOPID, safety.Area, safety.Rule, safety.Status} {
				if !strings.Contains(string(rawSafety), value) || !strings.Contains(after, value) {
					t.Fatalf("safety record field absent from raw source or reader: %s", value)
				}
			}
			omittedEvidence := map[string]bool{
				"PARITY_B2_SafetySOP_0_EvidenceTitle":     true,
				"PARITY_B2_SafetySOP_0_EvidenceAuthority": true,
				"PARITY_B2_SafetySOP_0_EvidenceYear":      true,
			}
			for marker := range omittedEvidence {
				if !markers[marker] || !strings.Contains(string(rawSafety), marker) || strings.Contains(after, marker) {
					t.Fatalf("evidence projection did not preserve raw-only field: %s", marker)
				}
			}
			const sourceURL = "PARITY_B2_SafetySOP_0_SourceURL"
			if !strings.Contains(string(rawSafety), sourceURL) || strings.Contains(after, sourceURL) {
				t.Fatal("safety source URL must remain in the raw record only")
			}
			for marker := range markers {
				if omittedEvidence[marker] {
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
			t.Logf("preserved %d main-printed fields; %d evidence fields retained only in raw source", len(markers)-len(omittedEvidence), len(omittedEvidence))
		})
	}
}

func TestNativePreservesMainPrintedSectionFields(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := paritySet(t, language)
			set.Book1.Child.AgeMonths = 36
			set.Book1.ConstipationSelected, set.Book1.FoodRefusalSelected = true, true
			set.Book1.ToiletTrainingSelected, set.Book1.BedWettingSelected = true, true
			for i := range set.Book1.Sections {
				switch set.Book1.Sections[i].BlockID {
				case "B1-017", "B1-019", "B1-023", "B1-024":
					paritySelectedSection(&set.Book1.Sections[i])
				}
			}
			original, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			before, after := parityHTML(t, set)
			markers := map[string]bool{}
			for _, marker := range printedParityMarkers(t, before) {
				markers[marker] = true
			}
			for _, marker := range []string{
				"PARITY_B1_017_Trackers_0_Alarm", "PARITY_B1_017_Trackers_0_Prefilled_0_0",
				"PARITY_B1_019_Trackers_0_Alarm", "PARITY_B1_019_Trackers_0_Prefilled_0_0",
				"PARITY_B1_023_Domains_0_RedFlag", "PARITY_B1_023_Domains_0_Referral", "PARITY_B1_023_Domains_0_Tracker_Alarm",
				"PARITY_B1_024_Domains_0_RedFlag", "PARITY_B1_024_Domains_0_Referral", "PARITY_B1_024_Domains_0_Tracker_Alarm",
			} {
				if !markers[marker] || !strings.Contains(after, marker) {
					t.Errorf("selected source marker missing from parity comparison: %s", marker)
				}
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

func paritySourceSection(t *testing.T, id string) Section {
	t.Helper()
	set := paritySet(t, "en")
	for _, section := range set.Book1.Sections {
		if section.BlockID == id {
			parityReadableMarkers(t, reflect.ValueOf(&section).Elem())
			paritySelectedSection(&section)
			return section
		}
	}
	t.Fatalf("source section %s missing", id)
	return Section{}
}

func parityReadableMarkers(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		if strings.HasPrefix(v.String(), "PARITY_") {
			marker := "Sample " + strings.ReplaceAll(strings.TrimPrefix(v.String(), "PARITY_"), "_", " ")
			if parentCode.MatchString(marker) {
				t.Fatalf("public fixture marker matches identifier guard: %q", marker)
			}
			v.SetString(marker)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			parityReadableMarkers(t, v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				parityReadableMarkers(t, v.Field(i))
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			parityReadableMarkers(t, v.Index(i))
		}
	}
}

func TestNativeParitySelectedPublicMarkers(t *testing.T) {
	for _, id := range []string{"B1-017", "B1-019", "B1-023", "B1-024"} {
		for _, held := range []bool{false, true} {
			for _, selected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/held=%t/selected=%t", id, held, selected), func(t *testing.T) {
					stored, set := fixedDailyFixture(t, 36, held)
					section := paritySourceSection(t, id)
					var markers []string
					if len(section.Trackers) != 0 {
						tracker := section.Trackers[0]
						markers = []string{tracker.Title, tracker.Alarm, tracker.Review, tracker.Columns[0], tracker.Prefilled[0][0]}
					} else {
						domain := section.Domains[0]
						markers = []string{domain.Domain, domain.Reference, domain.Goal, domain.RedFlag, domain.Referral, domain.Tracker.Title, domain.Tracker.Alarm, domain.Tracker.Review}
					}
					if (id == "B1-017" || id == "B1-019") && !selected {
						section.Trackers[0].Prefilled = nil
					}
					set.Book1.Sections = []Section{section}
					switch id {
					case "B1-017":
						set.Book1.ConstipationSelected = selected
					case "B1-019":
						set.Book1.FoodRefusalSelected = selected
					case "B1-023":
						set.Book1.ToiletTrainingSelected = selected
					case "B1-024":
						set.Book1.BedWettingSelected = selected
					}
					if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
						t.Fatalf("fixture telemetry: %v", err)
					}
					before, _ := json.Marshal(set)
					native := NativeBindings(stored, set)
					options := fixedDailyOptions(set, native)
					wantPair := "none_selected"
					if held {
						wantPair = "held"
					}
					if options.PairedReferences.State != wantPair || options.PairedReferences.Reason == "" || len(options.PairedReferences.References) != 0 {
						t.Fatalf("paired outcome: %+v", options.PairedReferences)
					}
					doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					var reader, legacy bytes.Buffer
					if err := RenderReaderHTML(&reader, doc, options); err != nil {
						t.Fatalf("reader: %v", err)
					}
					if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
						t.Fatalf("legacy: %v", err)
					}
					if held && (!native.Books[0].Modules["B1-17"].Suppressed || len(native.Books[0].RecipeReferences) != 0 || !strings.Contains(reader.String(), models.SwallowingReviewMessage)) {
						t.Fatal("held notice or recipe suppression changed")
					}
					for name, output := range map[string]string{"reader": reader.String(), "legacy": legacy.String()} {
						text := readerVisibleText(t, output)
						for _, marker := range markers {
							if !strings.HasPrefix(marker, "Sample ") || parentCode.MatchString(marker) || strings.Contains(text, marker) != selected {
								t.Errorf("%s source marker %q differs from selection %t", name, marker, selected)
							}
						}
					}
					after, _ := json.Marshal(set)
					if !bytes.Equal(before, after) {
						t.Fatal("rendering changed source records")
					}
				})
			}
		}
	}
}

func TestNativeParityUnmappedTrackerFailsClosed(t *testing.T) {
	for _, id := range []string{"B1-017", "B1-023", "B1-024"} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/held=%t", id, held), func(t *testing.T) {
				stored, set := fixedDailyFixture(t, 36, held)
				section := paritySourceSection(t, id)
				if id == "B1-017" {
					section.Trackers[0].Prefilled = [][]string{{"Sample recorded observation without mapping"}}
				} else {
					section.Domains[0].Tracker.Prefilled = [][]string{{"Sample recorded observation without mapping"}}
					set.Book1.ToiletTrainingSelected = id == "B1-023"
					set.Book1.BedWettingSelected = id == "B1-024"
				}
				set.Book1.Sections = []Section{section}
				if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
					t.Fatalf("fixture telemetry: %v", err)
				}
				before, _ := json.Marshal(set)
				native := NativeBindings(stored, set)
				options := fixedDailyOptions(set, native)
				doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var reader, legacy bytes.Buffer
				if err := RenderReaderHTML(&reader, doc, options); err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || reader.Len() != 0 {
					t.Fatalf("reader: %v", err)
				}
				result, err := RenderReader(context.Background(), native.Books[0], options)
				if err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || !reflect.DeepEqual(result, ReaderResult{}) {
					t.Fatalf("reader result: %v", err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") || legacy.Len() != 0 {
					t.Fatalf("legacy: %v", err)
				}
				after, _ := json.Marshal(set)
				if !bytes.Equal(before, after) {
					t.Fatal("unmapped input changed")
				}
			})
		}
	}
}
