package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
)

func TestParentTargetMarkerLabelsMatchFormsAndSource(t *testing.T) {
	var keys []string
	for key, label := range parentTargetMarkers {
		keys = append(keys, key)
		if label != strings.ReplaceAll(key, "_", " ") {
			t.Fatalf("marker label differs from existing forms: %s", key)
		}
	}
	sort.Strings(keys)
	if !reflect.DeepEqual(keys, engine.NutritionMarkerKeys()) {
		t.Fatal("marker vocabulary differs from engine")
	}
	for _, name := range []string{"child-input-form.tsx", "profile-form.tsx"} {
		form, err := os.ReadFile("../../web/src/components/" + name)
		if err != nil || !bytes.Contains(form, []byte(`references.nutritionMarkers.map((value) => ({ value, label: value.replaceAll("_", " ") }))`)) {
			t.Fatalf("marker display source changed: %s: %v", name, err)
		}
	}
	f, err := excelize.OpenFile("../../data/provider/MadamGY_Nutrition_Target_Master_V1.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{
		"A11": "NT06", "B11": "Iron-rich / anemia-risk nutrition", "G11": "Clinical history/lab/diet risk",
		"H11": "Clinician selects anemia/iron-risk target; food engine does not diagnose anemia",
	} {
		if got, err := f.GetCellValue("Nutrition Target Master", cell); err != nil || got != want {
			t.Fatalf("target source differs at %s: %q, %v", cell, got, err)
		}
	}
}

func targetParentBooks(reason string) (Book1, Book2) {
	b1, b2 := recordedParentBooks()
	const target = "Iron-rich / anemia-risk nutrition"
	b1.Sections = append(b1.Sections,
		nutritionTargetSection("NT06", reason, nutritionTargetRow{TargetName: target}),
		whyTheseRecipesFitSection(models.ChildProfile{}, target, reason, nil))
	b2.Child.NutritionTargetReason = reason
	b2.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{RecipeID: "MG-R-00285", Title: "Recorded recipe",
		SelectionReasons: selectionReasons(models.EngineResult{ActiveTarget: "NT06", TargetReason: reason}, models.ChildProfile{}, models.RankedRecipe{}),
	}}}}
	return b1, b2
}

func targetParentDocument(number int, b1 Book1, b2 Book2) bookdocx.ReaderDocument {
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: number, Language: "en"}}
	add := func(code string, blocks []bookdocx.Block) {
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: blocks}}})
	}
	if number == 1 {
		bindings := NativeBindings(profile.Stored{}, Set{Book1: b1, Book2: b2})
		var codes []string
		for code, module := range bindings.Books[0].Modules {
			for _, block := range module.Blocks {
				if block.Paragraph == nil {
					continue
				}
				var text strings.Builder
				for _, run := range block.Paragraph.Runs {
					text.WriteString(run.Text)
				}
				if strings.Contains(text.String(), "operator-selected marker") {
					codes = append(codes, code)
					break
				}
			}
		}
		sort.Strings(codes)
		for _, code := range codes {
			add(code, bindings.Books[0].Modules[code].Blocks)
		}
	} else {
		add("B2-02", []bookdocx.Block{nativeText(b2.Child.NutritionTargetReason)})
		card := b2.MealSections[0].Recipes[0]
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B2-09", Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: card.RecipeID, Blocks: nativeRecipe(card, "Breakfast", 47)}}}}})
		add("B2-56", nativeSignoff(b2.Child, b2.Metadata, b2.SignoffCredits))
	}
	return doc
}

func TestParentTargetReasonsPreserveMarkerSelectionAndRejection(t *testing.T) {
	for _, reason := range []string{
		`operator-selected marker "iron_deficiency", in target age band`,
		`operator-selected marker "iron_deficiency" was NOT applied: its target NT06 covers 6-216 months and this child is 5; fell back to the routine age-appropriate default`,
		`operator-selected marker "overweight_5to19" was NOT applied: its target NT05 covers 60-228 months and this child is 8; fell back to age 6-23 months, complementary-feeding target auto-activated`,
	} {
		b1, b2 := targetParentBooks(reason)
		options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
		before, _ := json.Marshal(options)
		labels, err := newParentLabels(options)
		if err != nil {
			t.Fatal(err)
		}
		want, err := labels.clean(parentTargetMarkerText(reason), "expected")
		if err != nil {
			t.Fatal(err)
		}
		for _, number := range []int{1, 2} {
			var native, legacy bytes.Buffer
			doc := targetParentDocument(number, b1, b2)
			if number == 1 {
				var codes []string
				for _, node := range doc.Nodes {
					codes = append(codes, node.Module.Code)
				}
				if !reflect.DeepEqual(codes, []string{"B1-06", "B1-14", "B1-15", "B1-51"}) {
					t.Fatalf("actual target placements changed: %v", codes)
				}
			}
			if err := RenderReaderHTML(&native, doc, options); err != nil {
				t.Fatal(err)
			}
			kind, metadata, model := Kind1, b1.Metadata, any(&b1)
			if number == 2 {
				kind, metadata, model = Kind2, b2.Metadata, &b2
			}
			if err := RenderHTMLWithBook1SourceContract(&legacy, kind, metadata, model, Book1SourceLegacyUnbound); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{native.String(), legacy.String()} {
				text := compactNodeText(parseParentHTML(t, output))
				if !strings.Contains(text, want) || strings.Contains(text, "iron_deficiency") || strings.Contains(text, "overweight_5to19") {
					t.Fatalf("book%d lost complete target reason: %q", number, want)
				}
				if !strings.Contains(text, "Iron-rich / anemia-risk nutrition") {
					t.Fatal("lost distinct nutrition target label")
				}
			}
		}
		after, _ := json.Marshal(options)
		if !bytes.Equal(before, after) {
			t.Fatal("target source model changed")
		}
	}
}

func TestParentTargetUnknownAndUntypedMarkersStayBlocked(t *testing.T) {
	const known = `operator-selected marker "iron_deficiency", in target age band`
	for _, test := range []string{"unknown", "name", "note", "source warning"} {
		t.Run(test, func(t *testing.T) {
			reason := known
			if test == "unknown" {
				reason = `operator-selected marker "unknown_marker", in target age band`
			}
			b1, b2 := targetParentBooks(reason)
			switch test {
			case "name":
				b1.Child.DisplayName, b2.Child.DisplayName = "iron_deficiency", "iron_deficiency"
			case "note":
				b1.Sections[0].Rows[0].Note = known
			case "source warning":
				b2.Child.AllergenScreeningWarning = known
			}
			number := 1
			if test == "source warning" {
				number = 2
			}
			doc := targetParentDocument(number, b1, b2)
			if test == "source warning" {
				warning := nativeText(known)
				warning.Source = "exact supplied source"
				doc.Nodes[0].Module.Content.Blocks = append(doc.Nodes[0].Module.Content.Blocks, warning)
			}
			options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
			marker, nativeLocation, legacyLocation := "iron_deficiency", "", "legacy/"
			switch test {
			case "unknown":
				marker, nativeLocation = "unknown_marker", "B1-06/block/"
			case "name":
				nativeLocation, legacyLocation = "recorded/book1/child", "recorded/book1/child"
			case "note":
				nativeLocation, legacyLocation = "recorded/book1/section/0/row/0/note", "recorded/book1/section/0/row/0/note"
			case "source warning":
				nativeLocation = "B2-02/block/1"
			}
			_, targetErr := PrepareParentReader(doc, options)
			if targetErr == nil || !strings.Contains(targetErr.Error(), nativeLocation) || !strings.Contains(targetErr.Error(), marker) {
				t.Fatalf("target guard rejected a different location or marker: %v", targetErr)
			}
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, options); err == nil || err.Error() != targetErr.Error() || native.Len() != 0 {
				t.Fatalf("unsafe native marker accepted or rejected at another guard: %v", err)
			}
			kind, metadata, model := Kind1, b1.Metadata, any(b1)
			if number == 2 {
				kind, metadata, model = Kind2, b2.Metadata, b2
			}
			if err := RenderHTMLWithBook1SourceContract(&legacy, kind, metadata, model, Book1SourceLegacyUnbound); err == nil || !strings.Contains(err.Error(), legacyLocation) || !strings.Contains(err.Error(), marker) || legacy.Len() != 0 {
				t.Fatalf("unsafe legacy marker accepted: %v", err)
			}
		})
	}
	b1, b2 := targetParentBooks(known)
	for _, code := range []string{"B1-05", "B1-52", "B2-07"} {
		doc := targetParentDocument(1, b1, b2)
		doc.Nodes = []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText(b1.Sections[len(b1.Sections)-1].Prose[0])}}}}}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}); err == nil || !strings.Contains(err.Error(), code+"/block/0") || !strings.Contains(err.Error(), "iron_deficiency") || out.Len() != 0 {
			t.Fatal(fmt.Sprintf("untyped slot %s accepted marker: %v", code, err))
		}
	}
}
