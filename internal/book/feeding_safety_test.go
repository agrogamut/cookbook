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
				s, set := pairReferenceFixture(t)
				set.Book2.Child.AgeMonths = age
				set.Book2.Child.AgeLabel = ageLabel(age)
				set.Book2.HoneyRule = honey
				set.Book2.FeedingSafetySources = sources
				selected := set.Book2.FeedingSafetyGuidance()
				selectedID := ""
				if len(selected) > 0 {
					selectedID = selected[0].StageCode
				}
				set.Book2.ChokingHazards = feedingChokingControls(selected)
				if held {
					s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
				}
				set = heldSet(s, set)
				before, _ := json.Marshal(set)
				bindings := NativeBindings(s, set)
				doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
				if err != nil {
					t.Fatal(err)
				}
				beforeDoc, _ := json.Marshal(doc)
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err != nil {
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
					} else {
						want = append(want, missingFeedingSafetyGuidance)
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
				after, _ := json.Marshal(set)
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
	sources[5].ChokingControl = "Unresolved_Source_Rule"
	b := Book2{Metadata: Metadata{Language: "en"}, Child: ChildSummary{AgeMonths: 36}, FeedingSafetySources: sources}
	b.ChokingHazards = feedingChokingControls(b.FeedingSafetyGuidance())
	doc := readerFixture(t, 2, "en")
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B2-08" {
			node.Module.Content = bookdocx.Module{Blocks: nativeFeedingSafety(b)}
		}
	}
	var native, legacy bytes.Buffer
	if err := RenderReaderHTML(&native, doc, ReaderOptions{Book2: &b}); err == nil || native.Len() != 0 {
		t.Fatalf("native emitted unresolved source: %v", err)
	}
	if err := RenderHTML(&legacy, Kind2, b.Metadata, b); err == nil || legacy.Len() != 0 {
		t.Fatalf("legacy emitted unresolved source: %v", err)
	}
}

func TestFeedingSafetyMissingSourceTableIsNotAnUnscopedFallback(t *testing.T) {
	for _, oldControl := range []string{"", "Complementary-food recipes must be blocked."} {
		b := Book2{Metadata: Metadata{Language: "en"}, Child: ChildSummary{AgeMonths: 36}}
		if oldControl != "" {
			b.ChokingHazards = []string{oldControl}
		}
		doc := readerFixture(t, 2, "en")
		for _, node := range doc.Nodes {
			if node.Module != nil && node.Module.Code == "B2-08" {
				node.Module.Content = bookdocx.Module{Blocks: nativeFeedingSafety(b)}
			}
		}
		var native, legacy bytes.Buffer
		nativeErr := RenderReaderHTML(&native, doc, ReaderOptions{Book2: &b})
		legacyErr := RenderHTML(&legacy, Kind2, b.Metadata, b)
		if oldControl != "" {
			if nativeErr == nil || legacyErr == nil || native.Len()+legacy.Len() != 0 {
				t.Fatal("old warning without source age scope produced parent output")
			}
			continue
		}
		if nativeErr != nil || legacyErr != nil {
			t.Fatalf("empty source table did not produce an honest gap: %v %v", nativeErr, legacyErr)
		}
		for _, output := range []string{native.String(), legacy.String()} {
			if !strings.Contains(compactNodeText(parseParentHTML(t, output)), missingFeedingSafetyGuidance) {
				t.Fatal("missing source table was silent")
			}
		}
	}
}
