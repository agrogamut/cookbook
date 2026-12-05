package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
)

func feedingSafetySourceFixture(t *testing.T) []AgeStage {
	t.Helper()
	path := "../../data/provider/MadamGY_Age_Feeding_Stage_Master_V1.xlsx"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "28628e08b5e74c5d2ef9c0824f914459c23e81d7fb8e84e6ad946fb1bdea1e30" {
		t.Fatal("feeding safety source revision changed")
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workbook.Close() })
	cell := func(column string, row int) string {
		text, err := workbook.GetCellValue("Age-Feeding Stage Master", fmt.Sprintf("%s%d", column, row))
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	var stages []AgeStage
	for row := 5; row <= 14; row++ {
		from, err := strconv.Atoi(cell("C", row))
		if err != nil {
			t.Fatal(err)
		}
		to, err := strconv.Atoi(cell("D", row))
		if err != nil {
			t.Fatal(err)
		}
		stages = append(stages, AgeStage{StageCode: cell("A", row), StageName: cell("B", row), AgeFrom: from, AgeTo: to, DisplayAge: cell("E", row), ChokingRisk: cell("Z", row), ChokingControl: cell("AA", row), HardExclusion: cell("AB", row), EvidenceBasis: cell("AM", row), ReviewStatus: cell("AQ", row)})
	}
	return stages
}

func feedingSafetySet(t *testing.T, age int, held bool) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	set.Book1.Metadata.GenerationDate = set.AsOf
	set.Book2.Metadata.GenerationDate = set.AsOf
	s.DateOfBirth = set.AsOf.AddDate(0, -age, 0)
	for _, child := range []*ChildSummary{&set.Book1.Child, &set.Book2.Child} {
		child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
		child.AgeMonths = age
		child.AgeLabel = ageLabel(age)
	}
	card := set.Book2.MealSections[0].Recipes[0]
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	if held {
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
		set = parentFixtureHeldSet(s, set)
	}
	child, _, err := s.ToChildProfile(set.AsOf)
	if err != nil || child.AgeMonths != age || child.AgeMonths != set.Book1.Child.AgeMonths || child.AgeMonths != set.Book2.Child.AgeMonths {
		t.Fatalf("inconsistent feeding safety fixture ages: derived=%d book1=%d book2=%d want=%d error=%v", child.AgeMonths, set.Book1.Child.AgeMonths, set.Book2.Child.AgeMonths, age, err)
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid feeding safety fixture: %v", err)
	}
	return s, set
}

func TestFeedingSafetyUsesExactAgeBoundsAndSourceRows(t *testing.T) {
	sources := feedingSafetySourceFixture(t)
	before, _ := json.Marshal(sources)
	for _, tc := range []struct {
		age int
		id  string
	}{{-1, ""}, {0, "AF00"}, {5, "AF00"}, {6, "AF01"}, {35, "AF04"}, {36, "AF05"}, {59, "AF05"}, {60, "AF06"}, {216, "AF09"}, {217, ""}} {
		t.Run(fmt.Sprint(tc.age), func(t *testing.T) {
			selected := selectFeedingSafetyStages(tc.age, sources)
			if tc.id == "" {
				if len(selected) != 0 {
					t.Fatal("unmapped age borrowed another source range")
				}
				return
			}
			if len(selected) != 1 || selected[0].StageCode != tc.id {
				t.Fatalf("selected %+v for age %d", selected, tc.age)
			}
			for _, source := range sources {
				if source.StageCode == tc.id && !reflect.DeepEqual(selected[0], source) {
					t.Fatal("source range, wording or qualifier changed")
				}
			}
			if !reflect.DeepEqual(feedingChokingControls(selected), []string{selected[0].ChokingControl}) {
				t.Fatal("source control changed")
			}
		})
	}
	after, _ := json.Marshal(sources)
	if !bytes.Equal(before, after) {
		t.Fatal("selection changed raw source rows")
	}
}

func TestFeedingSafetyNativeAndLegacyKeepAgeScopeAndHold(t *testing.T) {
	sources := feedingSafetySourceFixture(t)
	const honey = "No honey before 12 months of age."
	for _, age := range []int{0, 5, 6, 36, 217} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("age=%d/held=%t", age, held), func(t *testing.T) {
				s, set := feedingSafetySet(t, age, held)
				set.Book2.HoneyRule = honey
				set.Book2.FeedingSafetySources = sources
				selected := set.Book2.FeedingSafetyGuidance()
				selectedID := ""
				if len(selected) > 0 {
					selectedID = selected[0].StageCode
				}
				set.Book2.ChokingHazards = feedingChokingControls(selected)
				before, _ := json.Marshal([]any{s, set, sources})
				bindings := NativeBindings(s, set)
				doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
				if err != nil {
					t.Fatal(err)
				}
				beforeDoc, _ := json.Marshal(doc)
				var native, legacy bytes.Buffer
				options := parentFixtureOptions(t, s, set, bindings, 2)
				if err := RenderReaderHTML(&native, doc, options); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
					t.Fatal(err)
				}
				for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
					text := compactNodeText(parseParentHTML(t, output))
					for _, source := range sources {
						if strings.Contains(text, source.ChokingControl) != (source.StageCode == selectedID) {
							t.Fatalf("%s wrong source control visibility: %s", route, source.StageCode)
						}
					}
					want := []string{honey}
					if len(selected) > 0 {
						want = append(want, selected[0].DisplayAge, selected[0].ReviewStatus)
					}
					if strings.Contains(text, missingFeedingSafetyGuidance) {
						t.Fatalf("%s retained an absent feeding-guidance placeholder", route)
					}
					for _, exact := range want {
						if !strings.Contains(text, exact) {
							t.Fatalf("%s lost source scope or status: %q", route, exact)
						}
					}
					if age <= 5 && !strings.Contains(text, selected[0].HardExclusion) {
						t.Fatalf("%s lost clinician-direction qualifier", route)
					}
					if strings.Contains(text, "Across the age ranges this book covers") || strings.Contains(text, "these are worth avoiding or modifying regardless") || strings.Contains(text, "These rules apply to every recipe in this book") {
						t.Fatalf("%s generalized source applicability", route)
					}
					if strings.Contains(text, models.SwallowingReviewMessage) != held || strings.Contains(text, "Synthetic reference dish") == held {
						t.Fatalf("%s changed hold or selected recipe visibility", route)
					}
				}
				after, _ := json.Marshal([]any{s, set, sources})
				afterDoc, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) || !bytes.Equal(beforeDoc, afterDoc) {
					t.Fatal("rendering changed source rows, IDs, recipe selection or hold")
				}
			})
		}
	}
}

func TestFeedingSafetyUnknownSelectedSourceBlocksParentOutput(t *testing.T) {
	sources := feedingSafetySourceFixture(t)
	s, set := feedingSafetySet(t, 36, false)
	set.Book2.FeedingSafetySources = sources
	set.Book2.ChokingHazards = feedingChokingControls(set.Book2.FeedingSafetyGuidance())
	bindings := NativeBindings(s, set)
	options := parentFixtureOptions(t, s, set, bindings, 2)
	doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	var validNative, validLegacy bytes.Buffer
	if err := RenderReaderHTML(&validNative, doc, options); err != nil || validNative.Len() == 0 {
		t.Fatalf("valid native safety source rejected: %v", err)
	}
	if err := RenderHTML(&validLegacy, Kind2, set.Book2.Metadata, set.Book2); err != nil || validLegacy.Len() == 0 {
		t.Fatalf("valid legacy safety source rejected: %v", err)
	}

	set.Book2.FeedingSafetySources = append([]AgeStage(nil), sources...)
	set.Book2.FeedingSafetySources[5].ChokingControl = "Unresolved_Source_Rule"
	set.Book2.ChokingHazards = feedingChokingControls(set.Book2.FeedingSafetyGuidance())
	bindings = NativeBindings(s, set)
	options = parentFixtureOptions(t, s, set, bindings, 2)
	doc, err = bookdocx.ReadContent(context.Background(), bindings.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	labels, err := newParentLabels(options)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "Unresolved_Source_Rule"
	directNative := labels.check(marker, "B2-08/block/1/row/1/column/1")
	directLegacy := labels.check(marker, "legacy/td")
	if directNative == nil || directLegacy == nil {
		t.Fatal("unresolved feeding rule was accepted by the source label guard")
	}
	if _, err := PrepareParentReader(doc, options); err == nil || err.Error() != directNative.Error() {
		t.Fatalf("native preparation did not reach feeding source guard: %v", err)
	}
	var native, legacy bytes.Buffer
	if err := RenderReaderHTML(&native, doc, options); err == nil || err.Error() != directNative.Error() || native.Len() != 0 {
		t.Fatalf("native emitted unresolved source or reached another guard: %v", err)
	}
	if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err == nil || err.Error() != directLegacy.Error() || legacy.Len() != 0 {
		t.Fatalf("legacy emitted unresolved source or reached another guard: %v", err)
	}
}

func TestFeedingSafetyMissingSourceTableIsNotAnUnscopedFallback(t *testing.T) {
	s, set := feedingSafetySet(t, 36, false)
	bindings := NativeBindings(s, set)
	options := parentFixtureOptions(t, s, set, bindings, 2)
	doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := validateParentFeedingSafety(options); err != nil {
		t.Fatalf("empty source and empty control rejected: %v", err)
	}
	var native, legacy bytes.Buffer
	nativeErr := RenderReaderHTML(&native, doc, options)
	legacyErr := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2)
	if nativeErr != nil || legacyErr != nil {
		t.Fatalf("empty source table could not render: %v %v", nativeErr, legacyErr)
	}
	for _, output := range []string{native.String(), legacy.String()} {
		if strings.Contains(compactNodeText(parseParentHTML(t, output)), missingFeedingSafetyGuidance) {
			t.Fatal("absent source table printed a placeholder")
		}
	}
	if set.Book2.FeedingSafetyGap() != missingFeedingSafetyGuidance {
		t.Fatal("raw feeding-source gap changed")
	}

	set.Book2.ChokingHazards = []string{"Complementary-food recipes must be blocked."}
	bindings = NativeBindings(s, set)
	options = parentFixtureOptions(t, s, set, bindings, 2)
	doc, err = bookdocx.ReadContent(context.Background(), bindings.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	const want = "parent feeding safety source age scope is unavailable"
	if err := validateParentFeedingSafety(options); err == nil || err.Error() != want {
		t.Fatalf("unscoped old control missed feeding safety guard: %v", err)
	}
	native.Reset()
	legacy.Reset()
	if err := RenderReaderHTML(&native, doc, options); err == nil || err.Error() != want || native.Len() != 0 {
		t.Fatalf("native emitted unscoped old control or reached another guard: %v", err)
	}
	if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err == nil || err.Error() != want || legacy.Len() != 0 {
		t.Fatalf("legacy emitted unscoped old control or reached another guard: %v", err)
	}
}
