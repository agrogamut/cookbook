package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestCompactFieldValues(t *testing.T) {
	for _, header := range []bool{false, true} {
		table := bookdocx.Table{KeyValue: true, Header: header, Rows: [][]string{
			{"Absent", " \n\t"}, {"Zero", "0"}, {"Exact", "0.005 g / 0007 <source> & text"}, {"", "Unlabelled recorded value"},
		}}
		if header {
			table.Rows = append([][]string{{"Recorded field", "Recorded value"}}, table.Rows...)
		}
		before, _ := json.Marshal(table)
		output := readerTable(table)
		tables := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Data == "table" })
		want := [][]string{{"Zero", "0"}, {"Exact", "0.005 g / 0007 <source> & text"}, {"", "Unlabelled recorded value"}}
		if len(tables) != 1 || !reflect.DeepEqual(compactRows(tables[0]), want) {
			t.Fatalf("header=%t: field/value associations changed: %s", header, output)
		}
		labels := compactHTMLNodes(t, output, func(n *html.Node) bool { return n.Data == "th" && compactAttr(n, "scope") == "row" })
		if len(labels) != 3 || strings.Contains(output, "Absent") || strings.Contains(output, "<source>") {
			t.Fatal("empty field, missing row label or unescaped value")
		}
		after, _ := json.Marshal(table)
		if !bytes.Equal(before, after) {
			t.Fatal("display changed recorded source")
		}
	}
	for _, header := range []bool{false, true} {
		table := bookdocx.Table{KeyValue: true, Header: header, Rows: [][]string{{"Label", ""}}}
		if header {
			table.Rows = append([][]string{{"Field", "Value"}}, table.Rows...)
		}
		if got := readerTable(table); got != "" {
			t.Fatalf("empty field table printed: %s", got)
		}
	}
}

func TestCompactFieldMetadataKeepsSourceIdentity(t *testing.T) {
	rows := [][]string{{"Source field", "Recorded value"}}
	plain, fields := nativeTable(rows...), nativeFields(rows...)
	if nativeContentHash([]bookdocx.Block{plain}) != nativeContentHash([]bookdocx.Block{fields}) {
		t.Fatal("field presentation changed localization ownership")
	}
	if !fields.Table.KeyValue {
		t.Fatal("hash normalization changed the source block")
	}
}

func TestCompactWideHeadersRemainAssociated(t *testing.T) {
	table := bookdocx.Table{Header: true, Rows: [][]string{
		{"Identity", "Reference", "Observation", "Caution"},
		{"Record one", "Exact reference", "", "Keep this clinical caution."},
		{"Record two", "", "0", "Do not infer clearance."},
	}}
	output := readerTable(table)
	for _, value := range []string{"Record one", "Exact reference", "Keep this clinical caution.", "Record two", "Do not infer clearance."} {
		if strings.Count(output, value) != 1 {
			t.Fatalf("record text missing or duplicated: %s", value)
		}
	}
	if strings.Contains(output, "reader-records") || strings.Count(output, `scope="row">Observation</th><td>0`) != 1 || strings.Count(output, `scope="row">Reference</th>`) != 1 {
		t.Fatal("column labels became body records or empty fields printed")
	}
}

func TestCompactFeedingStageKeepsSafety(t *testing.T) {
	section := Section{BlockID: "B1-008", Title: "Feeding and swallowing", Stage: &StagePage{Current: &AgeStage{
		StageCode: "STAGE", StageName: "Recorded stage", MilkContext: "", ComplementaryFood: "Recorded food text", TextureMinimum: "Recorded texture text",
		HardExclusion: "No swallowing clearance is established by this reference.", ReviewStatus: "Draft",
	}}}
	blocks := nativeSection(section)
	var out strings.Builder
	readerBlocks(&out, blocks, "B1-08", readerTestLocale(t, "en"))
	output := out.String()
	for _, value := range []string{"Recorded food text", "Recorded texture text", "No swallowing clearance is established by this reference.", "Draft"} {
		if !strings.Contains(output, value) {
			t.Fatalf("lost populated source field: %s", value)
		}
	}
	if strings.Contains(output, ">Milk<") || strings.Contains(output, ">Progression<") || strings.Contains(output, ">Self-feeding<") {
		t.Fatal("absent stage field printed")
	}
	if !strings.Contains(output, `<th scope="row">Safety</th>`) {
		t.Fatal("safety value lost its row label")
	}
}

func TestCompactAbsentModulesKeepUnknownGapsAndCautions(t *testing.T) {
	n := NativeSet{Books: [2]bookdocx.Request{{Modules: map[string]bookdocx.Module{}}, {Modules: map[string]bookdocx.Module{}}}}
	n.Books[0].Modules["B1-12"] = bookdocx.Module{Gap: absentModuleGaps["B1-12"]}
	n.Books[0].Modules["B1-08"] = bookdocx.Module{Gap: "No swallowing assessment, aspiration clearance or prescribed IDDSI level is recorded."}
	n.Books[0].Modules["B1-23"] = bookdocx.Module{Gap: "Unknown source or clinical prerequisite."}
	n.Books[1].Modules["B2-15"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Recorded content")}}
	n.suppressAbsentModules()
	if m := n.Books[0].Modules["B1-12"]; !m.Suppressed || m.Gap != absentModuleGaps["B1-12"] {
		t.Fatal("absence not omitted with its audit reason intact")
	}
	for _, code := range []string{"B1-08", "B1-23"} {
		if m := n.Books[0].Modules[code]; m.Suppressed || !readerModuleHasContent(m) {
			t.Fatalf("unknown gap or caution hidden: %s", code)
		}
	}
	if n.Books[1].Modules["B2-15"].Suppressed {
		t.Fatal("populated optional destination hidden")
	}
	if readerModuleHasContent(bookdocx.Module{Blocks: []bookdocx.Block{nativeText(" \t"), nativeFields([]string{"Absent", ""})}}) {
		t.Fatal("empty blocks created a section")
	}
	if !readerModuleHasContent(bookdocx.Module{Blocks: []bookdocx.Block{nativeWritingTable([]string{"Observation"}, nil, 2)}}) {
		t.Fatal("intentional writable form hidden")
	}
}

func TestCompactLegacySectionsAndContents(t *testing.T) {
	b := Book1{Sections: []Section{
		{BlockID: "B1-NUTRITION-01", TemplateID: "B1-NUTRITION-01", Title: "Empty target", Rows: []Row{{Label: "Absent", Note: " \n"}}},
		{BlockID: "B1-DATAQUALITY-01", TemplateID: "B1-DATAQUALITY-01", Title: "Recorded status", Rows: []Row{{Label: "Recorded", Note: "0"}, {Label: "Absent", Note: ""}}},
		{BlockID: "B1-019", TemplateID: "B1-TRACKER-01", Title: "Writable form"},
	}}
	before, _ := json.Marshal(b)
	clean := parentLegacyCompact(b).(Book1)
	if len(clean.Sections) != 2 || len(clean.Sections[0].Rows) != 1 || clean.Sections[0].Rows[0].Note != "0" {
		t.Fatal("legacy section omission lost a value or form")
	}
	for _, group := range clean.Contents() {
		if strings.Contains(group.Title, "Empty target") {
			t.Fatal("empty section retained in contents")
		}
	}
	if len(nativeSection(b.Sections[0])) != 0 {
		t.Fatal("native empty section retained")
	}
	after, _ := json.Marshal(b)
	if !bytes.Equal(before, after) {
		t.Fatal("legacy compact projection changed source model")
	}
	for _, held := range []bool{false, true} {
		fixed := []Section{oralSection("B1-43", held), oralSection("B1-44", held), oralSection("B1-46", held), dentalSection("B1-42"), dentalSection("B1-45")}
		for _, code := range book1FixedDailyCodes {
			fixed = append(fixed, book1FixedDailySection(code))
		}
		original := Book1{Sections: append([]Section{b.Sections[0], b.Sections[1]}, fixed...)}
		original.Sections = append(original.Sections, Section{BlockID: "LAYOUT-CONTINUE", Title: "Continued section"})
		before, _ := json.Marshal(original)
		compacted := parentLegacyCompact(original).(Book1)
		if len(compacted.Sections) != len(original.Sections)-1 || !compacted.Sections[0].StartsPart || !reflect.DeepEqual(compacted.Sections[1:], original.Sections[2:]) {
			t.Fatal("compaction changed retained section identity or page policy")
		}
		for _, section := range compacted.Sections[1:4] {
			if rendered, err := legacyOralCareForms(section); err != nil || rendered == "" {
				t.Fatalf("compaction invalidated canonical oral form: %v", err)
			}
			section.StartsPart = false
			if _, err := legacyOralCareForms(section); err == nil {
				t.Fatal("oral source guard accepted modified page policy")
			}
		}
		after, _ := json.Marshal(original)
		if !bytes.Equal(before, after) {
			t.Fatal("compaction changed original fixed-source sections")
		}
		if held {
			continue
		}
		meta, model := compactLegacyFixture(Kind1, false)
		book := model.(Book1)
		book.Sections = append(book.Sections, fixed...)
		before, _ = json.Marshal(book)
		var output bytes.Buffer
		if err := RenderHTML(&output, Kind1, meta, book); err != nil || output.Len() == 0 {
			t.Fatalf("public renderer rejected canonical fixed-source sections: %v", err)
		}
		guardErrors := map[string]string{
			oralTemplate:           "legacy oral source identity changed",
			dentalTemplate:         "legacy dental source section identity changed",
			book1FixedDailyTemplate: "legacy fixed daily source binding changed",
		}
		for i := len(book.Sections) - len(fixed); i < len(book.Sections); i++ {
			changed := book
			changed.Sections = append([]Section(nil), book.Sections...)
			changed.Sections[i].StartsPart = false
			output.Reset()
			if err := RenderHTML(&output, Kind1, meta, changed); err == nil || err.Error() != guardErrors[changed.Sections[i].TemplateID] || output.Len() != 0 {
				t.Fatalf("public renderer accepted changed fixed-source section %s", changed.Sections[i].BlockID)
			}
		}
		after, _ = json.Marshal(book)
		if !bytes.Equal(before, after) {
			t.Fatal("public renderer changed original fixed-source sections")
		}
	}
	b2 := Book2{MealSections: []MealSection{{Title: "Empty meal"}, {Title: "Recorded meal", Recipes: []RecipeCard{{Title: "Recorded recipe"}}}}}
	clean2 := parentLegacyCompact(b2).(Book2)
	if clean2.ChapterCount() != 1 || clean2.RecipeCount() != 1 || len(b2.MealSections) != 2 {
		t.Fatal("empty meal omission changed recorded recipes or source")
	}
}

func TestCompactReaderOptionalCoverFields(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			for i, practice := range []string{"", " \n\t", "<recorded & practice>"} {
				t.Run(fmt.Sprintf("%s/book%d/practice=%d", language, number, i), func(t *testing.T) {
					child := ChildSummary{FoodPractice: practice}
					options := ReaderOptions{Book1: &Book1{Child: child}, Book2: &Book2{Child: child}, Book1SourceContract: Book1SourceLegacyUnbound}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, readerFixture(t, number, language), options); err != nil {
						t.Fatal(err)
					}
					facts := compactHTMLNodes(t, out.String(), func(n *html.Node) bool { return compactClass(n, "cover-facts") })
					if len(facts) != 1 {
						t.Fatalf("cover facts count: %d", len(facts))
					}
					if number == 2 {
						copy := readerTestLocale(t, language)
						text := compactNodeText(facts[0])
						if strings.Contains(text, copy["food_practice"]) != (displayText(practice) != "") || strings.Contains(text, copy["not_recorded"]) {
							t.Fatal("optional cover field or absent-content placeholder changed")
						}
						if displayText(practice) != "" && (!strings.Contains(text, practice) || strings.Contains(out.String(), practice)) {
							t.Fatal("recorded cover value lost or not escaped")
						}
					}
				})
			}
		}
	}
}

func TestCompactBook2ProfileWritingField(t *testing.T) {
	for _, practice := range []string{"", "<recorded & practice>"} {
		t.Run(fmt.Sprintf("populated=%t", practice != ""), func(t *testing.T) {
			var out bytes.Buffer
			b := Book2{Child: ChildSummary{FoodPractice: practice}}
			if err := RenderHTML(&out, Kind2, Metadata{Language: "en"}, b); err != nil {
				t.Fatal(err)
			}
			labels := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
				return n.Data == "th" && compactAttr(n, "scope") == "row" && compactNodeText(n) == "Food practice"
			})
			if len(labels) != 1 {
				t.Fatalf("profile writing row count: %d", len(labels))
			}
			cell := labels[0].NextSibling
			for cell != nil && cell.Type != html.ElementNode {
				cell = cell.NextSibling
			}
			if cell == nil || cell.Data != "td" || compactNodeText(cell) != practice {
				t.Fatal("profile field value changed")
			}
			var value bytes.Buffer
			if err := html.Render(&value, cell); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(value.String(), `class="write-line"`) != (practice == "") {
				t.Fatal("intentional blank writing field lost or populated value replaced")
			}
			if practice != "" && strings.Contains(value.String(), practice) {
				t.Fatal("profile value not escaped")
			}
		})
	}
}

func TestCompactFieldPagination(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, header := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/header=%t", language, header), func(t *testing.T) {
				table := bookdocx.Table{KeyValue: true, Header: header}
				if header {
					table.Rows = append(table.Rows, []string{"Field", "Recorded value"})
				}
				for i := range 24 {
					table.Rows = append(table.Rows, []string{fmt.Sprintf("LABEL%02d", i), fmt.Sprintf("VALUE%02d 0.005 g", i)})
				}
				table.Rows = append(table.Rows, []string{"LONG-LABEL", strings.Repeat("LONGWORD ", 1000) + "ENDVALUE"})
				pdf, pages := readerNativePDF(t, language, `<div style="height:225mm">PRECEDING</div>`+readerTable(table))
				all := strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
				if len(pages) < 2 || strings.Count(all, "LONGWORD") != 1000 || strings.Count(all, "ENDVALUE") != 1 || strings.Count(all, "0.005 g") != 24 {
					t.Fatal("field continuation lost or repeated source values")
				}
				longPages := 0
				for _, page := range pages {
					if strings.Contains(page, "LONGWORD") || strings.Contains(page, "ENDVALUE") {
						longPages++
						if !strings.Contains(page, "LONG-LABEL") {
							t.Fatal("continued value lost its field label")
						}
					}
				}
				if longPages < 2 {
					t.Fatal("fixture did not exercise an overheight field")
				}
				for i := range 24 {
					label, value := fmt.Sprintf("LABEL%02d", i), fmt.Sprintf("VALUE%02d", i)
					found := false
					for _, page := range pages {
						if strings.Contains(page, label) {
							found = true
							if !strings.Contains(page, value) {
								t.Fatalf("label %s orphaned from its value", label)
							}
						}
					}
					if !found {
						t.Fatalf("field label missing: %s", label)
					}
				}
				for _, page := range pageBoxes(t, pdf) {
					for _, word := range page.Words {
						if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
							t.Fatalf("field text outside body margins: %+v", word)
						}
					}
				}
			})
		}
	}
}
