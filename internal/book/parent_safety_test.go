package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
)

func parentSafetySourceFixture(t *testing.T) []SafetyGuideline {
	t.Helper()
	var source parentSafetySource
	if err := json.Unmarshal(parentSafetyJSON, &source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../data/provider/" + source.File)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != source.SHA256 {
		t.Fatal("safety source revision changed")
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workbook.Close() })
	cell := func(column string, row int) string {
		text, err := workbook.GetCellValue(source.Sheet, fmt.Sprintf("%s%d", column, row))
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if len(source.Rows) != 3 {
		t.Fatal("unexpected omission scope")
	}
	for _, row := range source.Rows {
		for column, want := range map[string]string{
			"A": row.SOPID, "B": row.Area, "C": row.Rule, "D": row.EngineCheck,
			"E": row.RecipeOutputRequirement, "F": row.FailureAction, "H": row.Status,
		} {
			if got := cell(column, row.Row); got != want {
				t.Fatalf("%s!%s%d: got %q, want %q", source.Sheet, column, row.Row, got, want)
			}
		}
	}
	var rows []SafetyGuideline
	for row := 4; row <= 11; row++ {
		rows = append(rows, SafetyGuideline{SOPID: cell("A", row), Area: cell("B", row), Rule: cell("C", row), Status: cell("H", row)})
	}
	return rows
}

func TestParentSafetyExactSourceRequirementsOmittedBothBooksAndHoldStates(t *testing.T) {
	sources := parentSafetySourceFixture(t)
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			set.Book2.SafetySOP = sources
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			}
			set = parentFixtureHeldSet(s, set)
			before, _ := json.Marshal(set)
			bindings := NativeBindings(s, set)
			beforeBindings, _ := json.Marshal(bindings)
			check := func(route, output string) {
				t.Helper()
				text := compactNodeText(parseParentHTML(t, output))
				for _, source := range sources {
					omit := source.SOPID == "FS-004" || source.SOPID == "FS-006" || source.SOPID == "FS-008"
					if strings.Contains(text, source.Rule) == omit {
						t.Fatalf("%s wrong source rule visibility: %s", route, source.SOPID)
					}
					if strings.Contains(text, source.SOPID) {
						t.Fatalf("%s exposed source identity %s", route, source.SOPID)
					}
				}
				if strings.Contains(text, models.SwallowingReviewMessage) != held {
					t.Fatalf("%s changed the review hold", route)
				}
			}
			for _, request := range bindings.Books {
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				beforeDoc, _ := json.Marshal(doc)
				var output bytes.Buffer
				if err := RenderReaderHTML(&output, doc, parentFixtureOptions(t, s, set, bindings, request.Book)); err != nil {
					t.Fatal(err)
				}
				check(fmt.Sprintf("native book %d", request.Book), output.String())
				if request.Book == 2 && strings.Contains(output.String(), "Synthetic reference dish") == held {
					t.Fatal("SOP omission changed recipe visibility")
				}
				afterDoc, _ := json.Marshal(doc)
				if !bytes.Equal(beforeDoc, afterDoc) {
					t.Fatal("parent projection changed original document")
				}
			}
			var legacy bytes.Buffer
			if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
				t.Fatal(err)
			}
			check("legacy", legacy.String())
			after, _ := json.Marshal(set)
			afterBindings, _ := json.Marshal(bindings)
			if !bytes.Equal(before, after) || !bytes.Equal(beforeBindings, afterBindings) {
				t.Fatal("parent omission changed source records, selection or hold")
			}
		})
	}
}

func TestParentSafetyChangedAuthoringSourceBlocksBothRoutes(t *testing.T) {
	sources := parentSafetySourceFixture(t)
	for _, index := range []int{3, 5, 7} {
		for _, field := range []string{"area", "rule", "status"} {
			t.Run(fmt.Sprintf("%s/%s", sources[index].SOPID, field), func(t *testing.T) {
				s, set := pairReferenceFixture(t)
				set.Book2.SafetySOP = append([]SafetyGuideline(nil), sources...)
				row := &set.Book2.SafetySOP[index]
				switch field {
				case "area":
					row.Area += " changed"
				case "rule":
					row.Rule += " changed"
				case "status":
					row.Status += " changed"
				}
				bindings := NativeBindings(s, set)
				for _, request := range bindings.Books {
					doc, err := bookdocx.ReadContent(context.Background(), request)
					if err != nil {
						t.Fatal(err)
					}
					var output bytes.Buffer
					if err := RenderReaderHTML(&output, doc, parentFixtureOptions(t, s, set, bindings, request.Book)); err == nil || !strings.Contains(err.Error(), "parent safety source changed") || output.Len() != 0 {
						t.Fatalf("native book %d omitted changed source: %v", request.Book, err)
					}
				}
				var output bytes.Buffer
				if err := RenderHTML(&output, Kind2, set.Book2.Metadata, set.Book2); err == nil || !strings.Contains(err.Error(), "parent safety source changed") || output.Len() != 0 {
					t.Fatalf("legacy omitted changed source: %v", err)
				}
			})
		}
	}
}

func TestParentSafetyOmissionRequiresExactOwnedBinding(t *testing.T) {
	sources := parentSafetySourceFixture(t)
	b := Book2{SafetySOP: sources}
	options := ReaderOptions{Book2: &b}
	var target bookdocx.Block
	for _, block := range nativeSafety(b) {
		if block.Table != nil && block.Table.Rows[0][0] == "FS-004" {
			target = block
		}
	}
	for _, slot := range []string{"B1-57", "B2-07"} {
		if omit, err := parentSafetyBlockOmission(target, options, slot); !omit || err != nil {
			t.Fatalf("matching binding rejected: %t %v", omit, err)
		}
	}
	if omit, err := parentSafetyBlockOmission(target, options, "B2-08"); omit || err != nil {
		t.Fatal("omitted unrelated module")
	}
	otherRole := target
	otherRole.Role = "warning"
	if omit, err := parentSafetyBlockOmission(otherRole, options, "B2-07"); omit || err != nil {
		t.Fatal("omitted unrelated role")
	}
	target.Table.Rows[1][0] = "changed citation"
	if _, err := parentSafetyBlockOmission(target, options, "B2-07"); err == nil {
		t.Fatal("omitted a binding with different provenance")
	}
	labels, err := newParentLabels(options)
	if err != nil {
		t.Fatal(err)
	}
	block := nativeText(sources[3].Rule)
	block.Source = "exact supplied source"
	got, err := parentBlocks([]bookdocx.Block{block}, labels, options, "B2-07", "", "en")
	if err != nil || !reflect.DeepEqual(got, []bookdocx.Block{block}) {
		t.Fatalf("rewrote source-tagged wording: %v", err)
	}
}

func TestParentSafetyUnknownWarningBlocksOutput(t *testing.T) {
	s, set := pairReferenceFixture(t)
	set.Book2.SafetySOP = parentSafetySourceFixture(t)
	set.Book2.SafetySOP[0].Rule += " Unresolved_Safety_Warning"
	bindings := NativeBindings(s, set)
	for _, request := range bindings.Books {
		doc, err := bookdocx.ReadContent(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := RenderReaderHTML(&output, doc, parentFixtureOptions(t, s, set, bindings, request.Book)); err == nil || !strings.Contains(err.Error(), "Unresolved_Safety_Warning") || output.Len() != 0 {
			t.Fatalf("native book %d emitted unresolved warning: %v", request.Book, err)
		}
	}
	var output bytes.Buffer
	if err := RenderHTML(&output, Kind2, set.Book2.Metadata, set.Book2); err == nil || !strings.Contains(err.Error(), "Unresolved_Safety_Warning") || output.Len() != 0 {
		t.Fatalf("legacy emitted unresolved warning: %v", err)
	}
}
