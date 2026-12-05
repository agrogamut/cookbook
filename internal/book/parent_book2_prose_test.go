package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
)

func TestParentBook2ProseActualNativeOutput(t *testing.T) {
	s, set := pairReferenceFixture(t)
	card := &set.Book2.MealSections[0].Recipes[0]
	set.Book2.SignoffCredits = []CreditRow{{Role: "Clinical reviewer", Name: "Recorded reviewer"}}
	card.Ingredients = []IngredientLine{{Name: "Recorded ingredient", Quantity: "0.30 g"}}
	card.Safety = "Recorded warning: suspected concerns need review."
	card.ReviewStatus = "Recorded review status"
	card.Nutrition = &RecipeNutrition{EnergyKcal: "252", ProteinG: "13.9", IronMg: "6.7", CalciumMg: "166", BasisG: "205 g", Coverage: 1, CoveragePct: 100, Formula: "sum(quantity_g / 100 * ingredient value per 100 g) over ingredient_nutrition_corrected"}
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatal(err)
	}
	beforeSet, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	pair := native.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 {
		t.Fatalf("selected pair unavailable: %+v", pair)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	beforeDoc, _ := json.Marshal(doc)
	for code, rules := range parentBook2ModuleText {
		for _, rule := range rules {
			if !bytes.Contains(beforeDoc, []byte(rule.Source)) {
				t.Fatalf("native source control missing at %s", code)
			}
		}
	}
	var rendered bytes.Buffer
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
		t.Fatal(err)
	}
	if err := RenderReaderHTML(&rendered, doc, options); err != nil {
		t.Fatal(err)
	}
	visible := compactNodeText(parseParentHTML(t, rendered.String()))
	for _, forbidden := range []string{"crosswalk", "occurrence IDs", "occurrence ordinals", "Immutable revision", "raw source IDs", "numeric ingredient suffix", "codes cross-validated", "FAQ framework", "The final personalized edition", "sum(", "Derived formula", "Keep every generated entry", "400-beverage", "Evidence and version", "Sources and version", "B2-56", "Version, date and evidence identifiers present", "Final release date and version"} {
		if strings.Contains(visible, forbidden) {
			t.Errorf("technical prose printed: %s", forbidden)
		}
	}
	if module := native.Books[1].Modules["B2-20"]; !module.Suppressed || !strings.Contains(module.Gap, "egg") {
		t.Fatal("unavailable egg collection lost its audit gap")
	}
	if strings.Contains(visible, "The selected ingredients have not been verified as belonging to the egg group.") {
		t.Fatal("suppressed egg collection retained an empty guidance section")
	}
	for _, want := range []string{card.Title, card.MethodSteps[0], card.Safety, card.ReviewStatus, "0.30 g", "252", "13.9", "6.7", "166", "205 g", "100%", "Ingredient substitutions have not been verified.", "Required assessments and other prerequisites still apply.", "Book 1 and Book 2 references checked", "Clinical reviewer", "Recorded reviewer", "Signature", "Date", "Final release date"} {
		if !strings.Contains(visible, want) {
			t.Errorf("lost recorded content or meaningful gap: %s", want)
		}
	}
	if strings.Count(rendered.String(), `class="write-line"`) < 2 || !bytes.Contains(beforeDoc, []byte("Immutable revision and source locator: B2-56")) {
		t.Fatal("signature fields or raw source locator missing")
	}
	original := claimParagraphs(doc)
	questions := 0
	for slot, text := range original {
		if strings.HasPrefix(slot, "master/book2/en/v1/t11/r") && strings.Contains(slot, "/c2/") && text != "FAQ topic" {
			questions++
			if text == parentBook2MasterText["t11/r2/c2/p1"].Source {
				text = parentBook2MasterText["t11/r2/c2/p1"].Display
			}
			if strings.Count(visible, text) != 1 {
				t.Errorf("FAQ topic not preserved once at %s", slot)
			}
		}
	}
	if questions != 14 {
		t.Fatalf("checked %d FAQ questions", questions)
	}
	afterDoc, _ := json.Marshal(doc)
	afterSet, _ := json.Marshal(set)
	if !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeSet, afterSet) {
		t.Fatal("parent presentation changed source document, provenance or recipe data")
	}
}

func TestParentBook2ProsePartialCoverageAndMissingNutrition(t *testing.T) {
	s, set := pairReferenceFixture(t)
	partial := set.Book2.MealSections[0].Recipes[0]
	partial.Title = "Synthetic partial coverage dish"
	recorded := widestBook2().MealSections[0].Recipes[0]
	partial.Nutrition, partial.Safety, partial.ReviewStatus = recorded.Nutrition, recorded.Safety, recorded.ReviewStatus
	missing := set.Book2.MealSections[0].Recipes[0]
	missing.Number, missing.RecipeID, missing.Title = 2, "SYNTHETIC-002", "Synthetic missing nutrition dish"
	sourceCase := missing
	sourceCase.Number, sourceCase.RecipeID, sourceCase.Title = 3, "SYNTHETIC-003", "Synthetic source case dish"
	sourceCase.Source = casesource.CandidateSource
	sourceCase.RecipeVersion = strings.Repeat("a", 64)
	sourceCase.SourceCandidateID = casesource.CandidateID(sourceCase.RecipeVersion, sourceCase.RecipeID)
	sourceCase.SourceRevision = &casesource.Citation{
		ArchiveSHA256: sourceCase.RecipeVersion, MemberSHA256: strings.Repeat("b", 64), Workbook: "synthetic.xlsx",
		Sheet: "Recipes", Row: 5, Case: 1, RecipeID: sourceCase.RecipeID,
	}
	sourceCase.SourceFields = map[string]string{"Nutrient_Gap": "Synthetic source-case ingredient matching gap."}
	set.Book2.MealSections[0].Recipes = []RecipeCard{partial, missing, sourceCase}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 3 {
		t.Fatalf("fixture references: %v", omissions)
	}
	var selected []models.RankedRecipe
	for _, card := range set.Book2.MealSections[0].Recipes {
		selected = append(selected, models.RankedRecipe{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source})
	}
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: selected}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatal(err)
	}
	beforeSet, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	pair := native.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 3 {
		t.Fatalf("selected pair unavailable: %+v", pair)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	beforeDoc, _ := json.Marshal(doc)
	if !bytes.Contains(beforeDoc, []byte(parentBook2ModuleText["B2-46"][0].Source)) {
		t.Fatal("actual nutrition summary source missing")
	}
	var rendered bytes.Buffer
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
		t.Fatal(err)
	}
	if err := RenderReaderHTML(&rendered, doc, options); err != nil {
		t.Fatal(err)
	}
	visible := compactNodeText(parseParentHTML(t, rendered.String()))
	for _, want := range []string{
		partial.Title, partial.Safety, partial.ReviewStatus, missing.Title, sourceCase.Title, "Energy kcal", "Protein g", "Iron mg", "Calcium mg",
		"296", "13.7", "6.0", "253", "175 g", "0.54", "54%", "Nutrition calculation (derived)", parentIngredientFormula,
		"Calculated nutrition values are shown where available, together with the ingredient weight and verified coverage.",
		"Nutrition estimates from the supplied cases lack verified ingredient matches and are not presented as verified nutrition.",
		"Nutrition information gap", sourceCase.SourceFields["Nutrient_Gap"],
	} {
		if !strings.Contains(visible, want) {
			t.Errorf("lost partial value, source-case scope or explicit gap: %q", want)
		}
	}
	if strings.Contains(visible, "Verified recipe nutrition is unavailable.") || strings.Count(visible, "Source estimates have no validated ingredient equivalence and are not presented as verified nutrition.") != 2 {
		t.Error("missing-nutrition placeholder printed or source qualification lost")
	}
	if strings.Count(visible, "Nutrition calculation (derived)") != 1 {
		t.Error("calculated nutrition must remain present for the partial-coverage recipe only")
	}
	if strings.Contains(visible, "Nutrition information remains unavailable where ingredient details have not been verified.") {
		t.Error("summary incorrectly equates partial verification with absent nutrition")
	}
	afterDoc, _ := json.Marshal(doc)
	afterSet, _ := json.Marshal(set)
	if !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeSet, afterSet) {
		t.Fatal("parent presentation changed raw nutrition, formula, coverage or source data")
	}
}

func TestParentBook2ProseMasterIdentityAndDrift(t *testing.T) {
	for key, rule := range parentBook2MasterText {
		t.Run(key, func(t *testing.T) {
			doc := readerFixture(t, 2, "en")
			slot := "master/book2/en/v1/" + key
			if claimParagraphs(doc)[slot] != rule.Source || doc.TemplateSHA256 != parentBook2MasterSHA {
				t.Fatal("pinned master locator differs from supplied source")
			}
		})
	}
	for _, kind := range []string{"hash", "paragraph", "table-question"} {
		t.Run(kind, func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			card := set.Book2.MealSections[0].Recipes[0]
			set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatal(err)
			}
			native := NativeBindings(s, set)
			pair := native.PairedReferenceExpectation()
			if pair.State != "available" || len(pair.References) != 1 {
				t.Fatalf("expected one paired recipe reference, got %+v", pair)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
				t.Fatal(err)
			}
			var positive bytes.Buffer
			if err := RenderReaderHTML(&positive, doc, options); err != nil || positive.Len() == 0 {
				t.Fatalf("valid source produced no parent output: %v", err)
			}
			mutate := func(doc *bookdocx.ReaderDocument) int {
				if kind == "hash" {
					doc.TemplateSHA256 = "changed"
					return 1
				}
				changed := 0
				for _, node := range doc.Nodes {
					if kind == "paragraph" && node.Paragraph != nil && node.Paragraph.SourceSlot == "master/book2/en/v1/p58" {
						node.Paragraph.Runs[0].Text += " changed"
						changed++
					}
					if kind == "table-question" && node.Table != nil {
						for ri := range node.Table.Rows {
							for ci := range node.Table.Rows[ri].Cells {
								for pi := range node.Table.Rows[ri].Cells[ci] {
									p := &node.Table.Rows[ri].Cells[ci][pi]
									if p.SourceSlot == "master/book2/en/v1/t11/r2/c2/p1" {
										p.Runs[0].Text += " changed"
										changed++
									}
								}
							}
						}
					}
				}
				return changed
			}
			direct, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			if mutate(&direct) != 1 || mutate(&doc) != 1 {
				t.Fatalf("expected one %s source mutation", kind)
			}
			directErr := prepareParentBook2Prose(&direct)
			wantDirect := "parent Book 2 source changed at master/book2/en/v1/"
			if directErr == nil || !strings.HasPrefix(directErr.Error(), wantDirect) {
				t.Fatalf("changed %s bypassed source guard: %v", kind, directErr)
			}
			if kind == "paragraph" && directErr.Error() != wantDirect+"p58" || kind == "table-question" && directErr.Error() != wantDirect+"t11/r2/c2/p1" {
				t.Fatalf("changed %s reached an unexpected source guard: %v", kind, directErr)
			}
			wantPublic := directErr.Error()
			if kind == "hash" {
				wantPublic = "parent claim source changed at master/book2/en/v1/p18"
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err == nil || err.Error() != wantPublic || out.Len() != 0 {
				t.Fatalf("changed %s produced parent output: %v", kind, err)
			}
		})
	}
}

func TestParentBook2ProseKeepsUnrelatedAndSourceTaggedContent(t *testing.T) {
	text := parentBook2ModuleText["B2-44"][0].Source
	for _, tc := range []struct {
		name, code, role, source string
		book                     int
		language                 string
	}{
		{"other module", "B2-08", "", "", 2, "en"},
		{"source tagged", "B2-44", "", "exact-source", 2, "en"},
		{"warning", "B2-44", "warning-body", "", 2, "en"},
		{"other book", "B2-44", "", "", 1, "en"},
		{"unsupported language", "B2-44", "", "", 2, "fr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			block := nativeText(text)
			block.Role, block.Source = tc.role, tc.source
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: tc.book, Language: tc.language}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: tc.code, Content: bookdocx.Module{Blocks: []bookdocx.Block{block}}}}}}
			before, _ := json.Marshal(doc)
			if err := prepareParentBook2Prose(&doc); err != nil {
				t.Fatal(err)
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("unrelated or source content changed")
			}
		})
	}
	for i := 16; i <= 22; i++ {
		code := fmt.Sprintf("B2-%02d", i)
		text := "Source case ingredients have no verified food-group crosswalk and are not assigned to these groups by numeric ingredient suffix."
		if parentBook2ModuleProse(code, text) != "Ingredients without verified food-group information are not assigned to these groups." {
			t.Fatalf("mixed source collection gap lost at %s", code)
		}
	}
	if parentBook2ModuleProse("B2-44", text+" Recorded warning: 0.30 g.") != text+" Recorded warning: 0.30 g." {
		t.Fatal("changed native text was partially rewritten")
	}
}

func TestParentBook2ProseKnownLanguagesProjectOnlyExactNativeText(t *testing.T) {
	const source = "Ingredient occurrence ordinals, raw source IDs, names and decimal gram quantities are printed once in each complete meal entry. B2-54 indexes those ingredients by the same recipe IDs. No household measures or cooked yields are inferred."
	const display = "Ingredient names and quantities in grams are shown with each recipe. Household measures and cooked yields have not been estimated."
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			document := func(first string) bookdocx.ReaderDocument {
				tagged, warning := nativeText(source), nativeText(source)
				tagged.Source, warning.Role = "exact-source", "warning-body"
				return bookdocx.ReaderDocument{
					Document: bookdocx.Document{Book: 2, Language: language},
					Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{
						Code: "B2-44",
						Content: bookdocx.Module{Blocks: []bookdocx.Block{
							nativeText(first), tagged, warning, nativeText(source + " Recorded warning: 0.30 g."),
						}},
					}}},
				}
			}
			doc := document(source)
			if err := prepareParentBook2Prose(&doc); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(document(display))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatal("projection changed more than the exact untagged native paragraph")
			}
		})
	}
}
