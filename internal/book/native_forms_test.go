package book

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestNativeFormsSurviveReaderContentBoundary(t *testing.T) {
	set := paritySet(t, "en")
	native := NativeBindings(profile.Stored{}, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		before := writableTables(native.Books[0].Modules[node.Module.Code].Blocks)
		after := writableTables(node.Module.Content.Blocks)
		if len(before) != len(after) {
			t.Errorf("%s lost writable form semantics", node.Module.Code)
		}
		seen += len(after)
	}
	if seen < 10 {
		t.Fatalf("only %d forms exercised", seen)
	}
}

func writableTables(blocks []bookdocx.Block) []*bookdocx.Table {
	var tables []*bookdocx.Table
	for _, block := range blocks {
		if block.Table != nil && block.Table.Writable {
			tables = append(tables, block.Table)
		}
	}
	return tables
}

func TestNativeFormsRetainRecordedAndBlankCells(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		section               Section
		columns, rows, blanks int
	}{
		{"growth", Section{TemplateID: "B1-GROWTH-01", Growth: []GrowthRow{{MeasuredOn: "2026-01-01", WeightKg: "0", Interpretation: "source note"}}}, 7, 4, 25},
		{"development", Section{TemplateID: "B1-DEV-01", Rows: []Row{{Label: "domain", Reference: "source skill"}}}, 5, 1, 3},
		{"vaccination", Section{TemplateID: "B1-VAX-01", Rows: []Row{{Label: "source age", Reference: "source vaccine"}}}, 6, 1, 4},
		{"profile", Section{TemplateID: "B1-PROFILE-01", Rows: []Row{{Label: "recorded fact"}}}, 2, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tables := writableTables(nativeSectionRows(tc.section))
			if len(tables) != 1 || len(tables[0].Rows) != tc.rows+1 || len(tables[0].Rows[0]) != tc.columns {
				t.Fatalf("form dimensions changed: %+v", tables)
			}
			html := readerTable(*tables[0])
			if count := strings.Count(html, `class="write-line"`); count != tc.blanks {
				t.Fatalf("writing cells = %d, want %d", count, tc.blanks)
			}
			if tc.name == "growth" && !strings.Contains(html, ">0</td>") {
				t.Fatal("recorded zero became an empty measurement")
			}
		})
	}
}

func TestNativeTrackerRetainsRepeatedRowsAndWarnings(t *testing.T) {
	tracker := TrackerSpec{Title: "Source tracker", Parameter: "Source parameter", Alarm: "Source warning", Review: "Source reviewer", Columns: []string{"Area", "Reference", "Observation"}, Rows: 10, Prefilled: [][]string{{"repeated", "12.50 g"}, {"repeated", "12.50 g"}}}
	blocks := nativeTracker(tracker)
	data, _ := json.Marshal(blocks)
	for _, value := range []string{tracker.Title, tracker.Parameter, tracker.Alarm, tracker.Review} {
		if !strings.Contains(string(data), value) {
			t.Errorf("missing %q", value)
		}
	}
	tables := writableTables(blocks)
	if len(tables) != 1 || len(tables[0].Rows) != 3 || strings.Count(readerTable(*tables[0]), "12.50 g") != 2 {
		t.Fatal("prefilled records were collapsed or replaced by blank rows")
	}
	tracker.Prefilled = nil
	tables = writableTables(nativeTracker(tracker))
	if len(tables[0].Rows) != 11 || strings.Count(readerTable(*tables[0]), `class="write-line"`) != 30 {
		t.Fatal("blank tracker dimensions changed")
	}
}

func TestNativeWideWritingFormPreservesEveryRowAndField(t *testing.T) {
	columns := []string{"Date", "Reference", "Actual", "Bedtime", "Wake time", "Night waking", "Nap", "Screen exposure", "Parent note"}
	for _, rows := range [][][]string{nil, {{"2026-01-01", "source", "0"}, {"2026-01-01", "source", "0"}}} {
		table := nativeWritingTable(columns, rows, 5).Table
		wantRows, wantBlanks := 45, 45
		if rows != nil {
			wantRows, wantBlanks = 18, 12
		}
		if len(table.Rows) != wantRows+1 || len(table.Rows[0]) != 3 {
			t.Fatal("wide form dimensions lost source records")
		}
		for i, row := range table.Rows[1:] {
			if row[1] != columns[i%len(columns)] {
				t.Fatalf("source field moved at record %d", i)
			}
		}
		if got := strings.Count(readerTable(*table), `class="write-line"`); got != wantBlanks {
			t.Fatalf("blank fields %d, want %d", got, wantBlanks)
		}
	}
}

func TestNativeRecipeKeepsFeedingNoteAndWritingAreaWithRecipe(t *testing.T) {
	set := parityBook2(t, "en")
	native := NativeBindings(profile.Stored{}, set)
	entry := native.Books[1].Modules["B2-09"].Entries[0]
	data, _ := json.Marshal(entry)
	for _, field := range []string{"PARITY_B2_FeedingNote", "PARITY_B2_MealSections_0_Recipes_0_SelectionReasons_0", "PARITY_B2_MealSections_0_Recipes_0_Ingredients_0_Bengali"} {
		if !strings.Contains(string(data), field) {
			t.Errorf("field lost its recipe association: %s", field)
		}
	}
	tables := writableTables(entry.Blocks)
	if len(tables) != 1 || len(tables[0].Rows) != 3 || len(tables[0].Rows[0]) != 4 {
		t.Fatal("per-recipe two-row writing area changed")
	}
}

func TestNativePersonalizedNoteOwnershipChangesWithExactText(t *testing.T) {
	set := paritySet(t, "bn")
	before := NativeBindings(profile.Stored{}, set)
	for i := range set.Book1.Sections {
		if note := set.Book1.Sections[i].DoctorApproachNote; note != nil {
			note.Text = "Different recorded child-specific text 12.50 g"
		}
	}
	after := NativeBindings(profile.Stored{}, set)
	changed := 0
	for path, binding := range before.fallback.Bindings {
		if strings.HasPrefix(binding.Owner.Source, "provider-section/") && binding.Owner != after.fallback.Bindings[path].Owner {
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("personalized text retained shared source ownership")
	}
}

func TestReaderWritingTableLongRecordKeepsLabelsAndBlanks(t *testing.T) {
	long := strings.Repeat("বাংলা source value ", 120)
	table := nativeWritingTable([]string{"Record", "Source reference", "Observation"}, [][]string{{"SYN-001", long, ""}, {"SYN-001", long, ""}}, 0)
	html := readerTable(*table.Table)
	if strings.Count(html, long) != 2 || strings.Count(html, `class="write-line"`) != 2 || !strings.Contains(html, "reader-long-field") {
		t.Fatal("long records lost text, repetition, writing cells or overflow treatment")
	}
	if !strings.Contains(html, "1. SYN-001") || !strings.Contains(html, "2. SYN-001") || strings.Count(html, "Source reference") != 2 {
		t.Fatal("continuation fields lost their record and column labels")
	}
}
