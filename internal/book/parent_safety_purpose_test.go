package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func TestParentSafetyAuthoringPurposeExactSource(t *testing.T) {
	data, err := os.ReadFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "9a7c5d3dd0acda9819ccdf1297c8dee18be97f920641c555f1430e9e36405740" {
		t.Fatal("source workbook changed")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheet := f.GetSheetList()[0]
	values := map[string]string{}
	for _, cell := range []string{"A22", "C22", "D22", "H22"} {
		values[cell], err = f.GetCellValue(sheet, cell)
		if err != nil {
			t.Fatal(err)
		}
	}
	s, set := pairReferenceFixture(t)
	card := set.Book2.MealSections[0].Recipes[0]
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	section := Section{BlockID: values["A22"], Title: values["C22"], Subtitle: values["D22"], Purpose: values["H22"], Prose: []string{"Recorded safety content remains unchanged."}}
	set.Book1.Sections = append(set.Book1.Sections, section)
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}
	if !parentSafetyAuthoringPurpose(nativeText(section.Purpose), options, "B2-06") {
		t.Fatalf("exact source purpose not recognized on %s", sheet)
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture hold state: %v", err)
	}
	before, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	options = parentFixtureOptions(t, s, set, native, 2)
	options.Book1, options.Book2 = &set.Book1, &set.Book2
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	if !bytes.Contains(raw, []byte(section.Purpose)) {
		t.Fatal("raw purpose missing")
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	modules := compactHTMLNodes(t, out.String(), func(n *html.Node) bool { return compactAttr(n, "data-module") == "B2-06" })
	if len(modules) != 1 {
		t.Fatal("safety module missing")
	}
	text := compactNodeText(modules[0])
	if strings.Contains(text, section.Purpose) || !strings.Contains(text, section.Prose[0]) {
		t.Fatal("purpose survived or safety content lost")
	}
	after, _ := json.Marshal(set)
	afterDoc, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
		t.Fatal("source data changed")
	}
	for _, slot := range []string{"B1-08", "B2-08"} {
		if parentSafetyAuthoringPurpose(nativeText(section.Purpose), options, slot) {
			t.Fatal("unrelated module changed")
		}
	}
	block := nativeText(section.Purpose)
	block.Source = "protected-source"
	if parentSafetyAuthoringPurpose(block, options, "B2-06") || parentSafetyAuthoringPurpose(nativeText(section.Purpose+" changed"), options, "B2-06") || parentSafetyAuthoringPurpose(nativeText(section.Purpose), ReaderOptions{}, "B2-06") {
		t.Fatal("unmatched source omitted")
	}
}

func TestParentBook1SafetyMetadataAndRecordedGroups(t *testing.T) {
	data, err := os.ReadFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "9a7c5d3dd0acda9819ccdf1297c8dee18be97f920641c555f1430e9e36405740" {
		t.Fatal("source workbook changed")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	values := map[string]string{}
	for _, cell := range []string{"A22", "C22", "D22", "H22", "I22"} {
		values[cell], err = f.GetCellValue("Book 1 Content Master", cell)
		if err != nil {
			t.Fatal(err)
		}
	}
	if values["I22"] != safetyAuthoringTopics {
		t.Fatal("source topics changed")
	}
	for _, tc := range []struct {
		name                 string
		confirmed, suspected []string
	}{
		{"absent", nil, nil},
		{"confirmed", []string{"Recorded confirmed food"}, nil},
		{"suspected", nil, []string{"Recorded suspected food"}},
		{"both", []string{"Recorded confirmed food"}, []string{"Recorded suspected food"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			section := Section{BlockID: values["A22"], Title: values["C22"], Subtitle: values["D22"], Purpose: values["H22"], Covers: splitDeclared(values["I22"]), TemplateID: "B1-SAFETY-01",
				Safety: &SafetyCard{Confirmed: tc.confirmed, Suspected: tc.suspected,
					Rules:   []Row{{Label: "Recorded hazard", Reference: "Recorded safety reference", Note: "Recorded caveat"}},
					Choking: []ChokingRule{{Food: "Recorded texture", Risk: "Recorded risk", Rule: "Recorded source rule", AgeFor: "Recorded age scope"}},
				},
			}
			set.Book1.Sections = []Section{section}
			before, _ := json.Marshal(set)
			native := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range doc.Nodes {
				if node.Module == nil {
					continue
				}
				for i := range node.Module.Content.Blocks {
					block := &node.Module.Content.Blocks[i]
					if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == section.Purpose {
						block.Role = "intro-body"
					}
				}
			}
			raw, _ := json.Marshal(doc)
			var reader, legacy bytes.Buffer
			if err := RenderReaderHTML(&reader, doc, parentFixtureOptions(t, s, set, native, 1)); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			modules := compactHTMLNodes(t, reader.String(), func(n *html.Node) bool { return compactAttr(n, "data-module") == "B1-07" })
			if len(modules) != 1 {
				t.Fatal("Book1 safety module missing")
			}
			legacyText := compactNodeText(parseParentHTML(t, legacy.String()))
			for _, omitted := range append([]string{section.Purpose, "none recorded on this child's profile"}, section.Covers...) {
				if strings.Contains(legacyText, omitted) {
					t.Fatalf("legacy: authoring metadata or negative assertion printed: %q", omitted)
				}
			}
			for route, text := range map[string]string{"native": compactNodeText(modules[0]), "legacy": parentFixtureLegacySafetySection(t, legacy.String())} {
				for _, omitted := range append([]string{section.Purpose, "none recorded on this child's profile"}, section.Covers...) {
					if strings.Contains(text, omitted) {
						t.Fatalf("%s: authoring metadata or negative assertion printed: %q", route, omitted)
					}
				}
				for _, want := range []string{"Recorded hazard", "Recorded safety reference", "Recorded caveat", "Recorded texture", "Recorded risk", "Recorded source rule", "Recorded age scope"} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s: safety value lost: %q", route, want)
					}
				}
				if (len(tc.confirmed) > 0) != strings.Contains(text, "Confirmed:") || (len(tc.suspected) > 0) != strings.Contains(text, "Suspected") {
					t.Fatalf("%s: absent/populated groups misrepresented", route)
				}
				for _, want := range append(append([]string(nil), tc.confirmed...), tc.suspected...) {
					if !strings.Contains(text, want) {
						t.Fatalf("%s: recorded allergy lost", route)
					}
				}
			}
			after, _ := json.Marshal(set)
			afterDoc, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
				t.Fatal("source fields or recorded safety data changed")
			}
			options := ReaderOptions{Book1: &set.Book1}
			for _, slot := range []string{"B1-07", "B1-54", "B1-58"} {
				for _, topic := range section.Covers {
					if !parentSafetyAuthoringPurpose(nativeText(topic), options, slot) {
						t.Fatalf("exact source topic not recognized in %s", slot)
					}
				}
			}
			changed := section
			changed.Covers = append(append([]string(nil), section.Covers...), "Changed source topic")
			unknownBook := set.Book1
			unknownBook.Sections = []Section{changed}
			if parentSafetyAuthoringPurpose(nativeText(section.Covers[0]), ReaderOptions{Book1: &unknownBook}, "B1-07") {
				t.Fatal("changed source topic set omitted")
			}
			copy := parentLegacySafetyMetadata(unknownBook)
			if len(copy.Sections[0].Covers) != len(changed.Covers) {
				t.Fatal("changed legacy source topics omitted")
			}
		})
	}
}
