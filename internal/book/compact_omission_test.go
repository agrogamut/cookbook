package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestCompactNativeWhitespaceFields(t *testing.T) {
	section := Section{TemplateID: "B1-NUTRITION-01", Rows: []Row{{Label: "ZERO", Reference: " \t", Note: "0"}, {Label: "EXACT", Note: " 0.005 g "}}}
	before, _ := json.Marshal(section)
	blocks := nativeSectionRows(section)
	if len(blocks) != 1 || blocks[0].Table == nil || !blocks[0].Table.KeyValue || len(blocks[0].Table.DisplayRows()) != 3 {
		t.Fatal("whitespace reference displaced the two-column fields")
	}
	if got := blocks[0].Table.Rows; got[1][1] != "0" || got[2][1] != " 0.005 g " {
		t.Fatal("recorded value bytes changed")
	}
	after, _ := json.Marshal(section)
	if !bytes.Equal(before, after) {
		t.Fatal("source rows changed")
	}
	section = Section{BlockID: "SYNTHETIC", Title: "SYNTHETIC", Safety: &SafetyCard{Confirmed: []string{" ", "\t"}, Suspected: []string{"\n"}}, Refs: []EvidenceSource{{SourceID: "REFERENCE-ID", Topic: " \n", HowUsed: "\t"}}}
	before, _ = json.Marshal(section)
	var output strings.Builder
	readerBlocks(&output, nativeSection(section), "B1-57", readerTestLocale(t, "en"))
	if strings.Contains(output.String(), "Confirmed:") || strings.Contains(output.String(), "Suspected:") || strings.Count(output.String(), "REFERENCE-ID") != 1 {
		t.Fatal("empty field left an orphaned label")
	}
	after, _ = json.Marshal(section)
	if !bytes.Equal(before, after) {
		t.Fatal("blank allergy declarations changed")
	}
	section.Safety = &SafetyCard{
		Confirmed: []string{"\t", " CONFIRMEDVALUE ", " \n", "<0.005 & CONFIRMED>", "\r\n"},
		Suspected: []string{"\n", " SUSPECTEDVALUE ", "\t", "<0 & SUSPECTED>", " "},
	}
	before, _ = json.Marshal(section)
	output.Reset()
	readerBlocks(&output, nativeSection(section), "B1-57", readerTestLocale(t, "en"))
	for _, expected := range []string{"Confirmed:  CONFIRMEDVALUE , <0.005 & CONFIRMED>", "Suspected:  SUSPECTEDVALUE , <0 & SUSPECTED>"} {
		label, _, _ := strings.Cut(expected, ":")
		paragraphs := compactHTMLNodes(t, output.String(), func(n *html.Node) bool {
			return n.Data == "p" && strings.HasPrefix(compactNodeText(n), label+":")
		})
		if len(paragraphs) != 1 || compactNodeText(paragraphs[0]) != expected {
			t.Fatalf("native %s list lost exact values or retained blank separators: %s", label, output.String())
		}
	}
	after, _ = json.Marshal(section)
	if !bytes.Equal(before, after) || strings.Contains(output.String(), "<0.005 & CONFIRMED>") || strings.Contains(output.String(), "<0 & SUSPECTED>") {
		t.Fatal("mixed allergy declarations or escaping changed")
	}
	for _, populated := range []bool{false, true} {
		card := compactLegacyRecipe(populated)
		before, _ := json.Marshal(card)
		output.Reset()
		readerBlocks(&output, nativeRecipe(card, "SYNTHETIC MEAL", 47), "B2-47", readerTestLocale(t, "en"))
		for _, value := range []string{"Chosen because", "Source recipe information", "REASONVALUE", "TAGVALUE"} {
			if strings.Contains(output.String(), value) != populated {
				t.Fatalf("wrong native recipe field visibility: %s", value)
			}
		}
		after, _ := json.Marshal(card)
		if !bytes.Equal(before, after) || !strings.Contains(compactNodeText(parseParentHTML(t, output.String())), book1SafetyScope) {
			t.Fatal("source recipe or caution changed")
		}
	}
}

func TestCompactLegacyWhitespaceFields(t *testing.T) {
	for _, kind := range []Kind{Kind1, Kind2} {
		for _, populated := range []bool{false, true} {
			meta, model := compactLegacyFixture(kind, populated)
			before, _ := json.Marshal(model)
			var output bytes.Buffer
			if err := RenderHTML(&output, kind, meta, model); err != nil {
				t.Fatal(err)
			}
			checkCompactLegacyHTML(t, output.String(), kind, populated)
			after, _ := json.Marshal(model)
			if !bytes.Equal(before, after) {
				t.Fatal("display changed the input model")
			}
			if kind == Kind1 && !populated {
				for _, title := range []string{"SYNTHETIC ILLNESS SECTION", "SYNTHETIC STAGE SECTION"} {
					section := compactNamedSection(t, output.String(), title)
					if len(compactDescendants(section, "table")) != 0 || !strings.Contains(compactNodeText(section), book1SafetyScope) {
						t.Fatal("empty guidance table retained or caution lost")
					}
				}
			}
		}
	}
}

func TestCompactLegacyReferenceFields(t *testing.T) {
	meta, model := compactLegacyFixture(Kind1, false)
	book := model.(Book1)
	book.Sections = append(book.Sections,
		Section{BlockID: "LAYOUT-REFS", TemplateID: "B1-REFS-01", Title: "SYNTHETIC REFERENCES", Refs: []EvidenceSource{{Authority: "<SOURCE & AUTHORITY>", Topic: "0", Limitation: book1SafetyScope}, {Authority: "SOURCE TWO", HowUsed: "0.005 g"}}},
		Section{BlockID: "LAYOUT-NO-REFS", TemplateID: "B1-REFS-01", Title: "SYNTHETIC EMPTY REFERENCES", Purpose: book1SafetyScope})
	var output bytes.Buffer
	if err := RenderHTML(&output, Kind1, meta, book); err != nil {
		t.Fatal(err)
	}
	section := compactNamedSection(t, output.String(), "SYNTHETIC REFERENCES")
	text := compactNodeText(section)
	for _, value := range []string{"<SOURCE & AUTHORITY>", "0.005 g", book1SafetyScope, "How it is used", "Stated limitation"} {
		if !strings.Contains(text, value) {
			t.Fatalf("reference text lost: %s", value)
		}
	}
	if strings.Contains(text, "not stated") || strings.Contains(output.String(), "<SOURCE & AUTHORITY>") || len(compactDescendants(compactNamedSection(t, output.String(), "SYNTHETIC EMPTY REFERENCES"), "table")) != 0 {
		t.Fatal("reference fallback, escaping or empty table changed")
	}
	headingOnly := book
	headingOnly.Sections = append([]Section(nil), book.Sections...)
	headingOnly.Sections[len(headingOnly.Sections)-1].Purpose = ""
	output.Reset()
	if err := RenderHTML(&output, Kind1, meta, headingOnly); err == nil || err.Error() != "legacy contents purpose has no retained source: "+headingOnly.Sections[len(headingOnly.Sections)-1].NavigationTarget() || output.Len() != 0 {
		t.Fatal("heading-only reference fixture bypassed retained-source rejection")
	}
}

func TestCompactLegacyOptionalProfileAndSafety(t *testing.T) {
	for _, populated := range []bool{false, true} {
		meta, model := compactLegacyFixture(Kind2, false)
		book := model.(Book2)
		book.Child.AgeLabel, book.Child.AllergyStatus = " \n", "\t"
		if populated {
			book.Child.AgeLabel, book.Child.AllergyStatus = "PROFILEVALUE", "ALLERGYVALUE"
			book.SafetySOP = []SafetyGuideline{{Area: "Dairy", Rule: "KITCHENVALUE", EvidenceTitle: "<SOURCE & VALUE>"}, {Area: "Storage", Rule: "HYGIENEVALUE"}}
		}
		before, _ := json.Marshal(book)
		var output bytes.Buffer
		if err := RenderHTML(&output, Kind2, meta, book); err != nil {
			t.Fatal(err)
		}
		text := compactNodeText(parseParentHTML(t, output.String()))
		for _, value := range []string{"Age at generation", "Allergy status", "Kitchen & ingredient safety", "Hygiene, storage & handling", "KITCHENVALUE", "HYGIENEVALUE", "<SOURCE & VALUE>"} {
			if strings.Contains(text, value) != populated {
				t.Fatalf("wrong optional field visibility: %s", value)
			}
		}
		if strings.Contains(output.String(), "<SOURCE & VALUE>") {
			t.Fatal("source value not escaped")
		}
		if !strings.Contains(strings.Join(strings.Fields(text), " "), "This does not establish the absence of unrecorded allergens.") {
			t.Fatal("selection caution changed")
		}
		compactLegacyWritingRow(t, output.String(), "Food practice", true)
		after, _ := json.Marshal(book)
		if !bytes.Equal(before, after) {
			t.Fatal("optional display changed the input model")
		}
	}
	meta, model := compactLegacyFixture(Kind1, false)
	book := model.(Book1)
	book.Sections = append(book.Sections, Section{BlockID: "LAYOUT-PROFILE", TemplateID: "B1-PROFILE-01", Title: "SYNTHETIC PROFILE", Rows: []Row{{Label: "PROFILEFIELD", Note: " \n\t"}}})
	var output bytes.Buffer
	if err := RenderHTML(&output, Kind1, meta, book); err != nil {
		t.Fatal(err)
	}
	section := compactNamedSection(t, output.String(), "SYNTHETIC PROFILE")
	lines := 0
	for _, span := range compactDescendants(section, "span") {
		if compactClass(span, "write-line") {
			lines++
		}
	}
	if lines != 1 || !strings.Contains(compactNodeText(section), "PROFILEFIELD") {
		t.Fatal("profile writing destination lost")
	}
	for _, populated := range []bool{false, true} {
		safety := SafetyCard{Confirmed: []string{"\t"}, Suspected: []string{" "}}
		if populated {
			safety.Confirmed = append(safety.Confirmed, "CONFIRMEDVALUE")
			safety.Suspected = append(safety.Suspected, "SUSPECTEDVALUE")
		}
		book.Sections = []Section{{BlockID: "LAYOUT-ALLERGY", TemplateID: "B1-SAFETY-01", Title: "SYNTHETIC ALLERGY", Purpose: book1SafetyScope, Safety: &safety}}
		output.Reset()
		if err := RenderHTML(&output, Kind1, meta, book); err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(compactNodeText(compactNamedSection(t, output.String(), "SYNTHETIC ALLERGY"))), " ")
		for _, value := range []string{"Recorded allergy information", "Confirmed:", "CONFIRMEDVALUE", "SUSPECTEDVALUE", "These need a clinician's assessment to confirm or clear."} {
			if strings.Contains(text, value) != populated {
				t.Fatalf("wrong recorded allergy field visibility: %s", value)
			}
		}
	}
}

func compactLegacyRecipe(populated bool) RecipeCard {
	card := RecipeCard{RecipeID: "LAYOUT-RECIPE", Number: 1, Title: "SYNTHETIC RECIPE", Meta: []RecipeMeta{{Label: "ABSENTMETA", Value: " \t"}}, MethodSteps: []string{" \t"}, SelectionReasons: []string{"\n"}, NutritionTags: []string{" "}, Nutrition: &RecipeNutrition{EnergyKcal: "\t", ProteinG: " ", IronMg: "\n", BasisG: "\t"}, Safety: book1SafetyScope}
	if populated {
		card.Meta = append(card.Meta, RecipeMeta{Label: "ZEROMETA", Value: "0"}, RecipeMeta{Label: "EXACTMETA", Value: "<0.005 g & VALUE>"})
		card.Ingredients = []IngredientLine{{Name: "INGREDIENTVALUE", Quantity: "0.005 g"}}
		card.MethodSteps = append(card.MethodSteps, "METHODVALUE")
		card.SelectionReasons = append(card.SelectionReasons, "REASONVALUE")
		card.NutritionTags = append(card.NutritionTags, "TAGVALUE")
		card.Nutrition.EnergyKcal, card.Nutrition.IronMg, card.Nutrition.BasisG = "0", "0.005", "1.005 g"
	}
	return card
}

func checkCompactRecipeFields(t *testing.T, doc string, populated bool) {
	t.Helper()
	recipes := compactHTMLNodes(t, doc, func(n *html.Node) bool { return compactClass(n, "recipe") })
	if len(recipes) != 1 {
		t.Fatalf("recipe count %d, want one", len(recipes))
	}
	text := compactNodeText(recipes[0])
	for _, value := range []string{"ABSENTMETA", "Protein", "Calcium"} {
		if strings.Contains(text, value) {
			t.Fatalf("empty recipe field printed: %s", value)
		}
	}
	for _, value := range []string{"Ingredients", "Method", "Chosen because", "Source recipe information", "Energy", "Totals for the", "ZEROMETA", "<0.005 g & VALUE>"} {
		if strings.Contains(text, value) != populated {
			t.Fatalf("wrong recipe field visibility: %s", value)
		}
	}
	if !strings.Contains(text, book1SafetyScope) || !strings.Contains(text, "IFCT-verified by mass") || !strings.Contains(text, "When you cooked this") || strings.Contains(doc, "<0.005 g & VALUE>") {
		t.Fatal("recipe caution, zero coverage, writing form or escaping changed")
	}
}

func compactNamedSection(t *testing.T, doc, title string) *html.Node {
	t.Helper()
	nodes := compactHTMLNodes(t, doc, func(n *html.Node) bool {
		if n.Data != "section" {
			return false
		}
		for _, heading := range compactDescendants(n, "h2") {
			if compactNodeText(heading) == title {
				return true
			}
		}
		return false
	})
	if len(nodes) != 1 {
		t.Fatalf("section %s count %d", title, len(nodes))
	}
	return nodes[0]
}

func compactDescendants(root *html.Node, tag string) []*html.Node {
	var result []*html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == tag {
			result = append(result, n)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	return result
}
