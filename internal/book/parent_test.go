package book

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func parseParentHTML(t *testing.T, text string) *html.Node {
	t.Helper()
	n, err := html.Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestParentLabelsMatchWorkbookCells(t *testing.T) {
	var labels []parentLabel
	if err := json.Unmarshal(parentLabelsJSON, &labels); err != nil {
		t.Fatal(err)
	}
	files := map[string]*excelize.File{}
	for _, label := range labels {
		if label.BodyChild != 0 {
			continue
		}
		f := files[label.File]
		if f == nil {
			path := filepath.Join("../../data/provider", label.File)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprintf("%x", sha256.Sum256(data)) != label.SHA256 {
				t.Fatalf("label source changed: %s", label.File)
			}
			f, err = excelize.OpenReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
			files[label.File] = f
		}
		for column, want := range map[int]string{label.CodeColumn: label.Code, label.LabelColumn: label.Label} {
			cell, _ := excelize.CoordinatesToCellName(column, label.Row)
			got, err := f.GetCellValue(label.Sheet, cell)
			if err != nil || got != want {
				t.Fatalf("source label differs at %s/%s/%s: %q, %v", label.File, label.Sheet, cell, got, err)
			}
		}
	}
}

func TestParentWordLabelMatchesOriginalSource(t *testing.T) {
	path := os.Getenv("PARENT_WORD_SOURCE_ZIP")
	if path == "" {
		t.Skip("private original Word archive not supplied")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var labels []parentLabel
	if err := json.Unmarshal(parentLabelsJSON, &labels); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, label := range labels {
		if label.BodyChild == 0 {
			continue
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != label.ArchiveSHA256 {
			t.Fatal("Word archive changed")
		}
		member, err := z.Open(label.File)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(member)
		_ = member.Close()
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(body)) != label.SHA256 {
			t.Fatal("Word member changed")
		}
		doc, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		part, err := doc.Open(label.Part)
		if err != nil {
			t.Fatal(err)
		}
		var source struct {
			Body struct {
				Nodes []struct {
					Runs []struct {
						Text []string `xml:"t"`
					} `xml:"r"`
				} `xml:",any"`
			} `xml:"body"`
		}
		err = xml.NewDecoder(part).Decode(&source)
		_ = part.Close()
		if err != nil {
			t.Fatal(err)
		}
		if label.BodyChild > len(source.Body.Nodes) {
			t.Fatal("Word body locator missing")
		}
		var text strings.Builder
		for _, run := range source.Body.Nodes[label.BodyChild-1].Runs {
			for _, value := range run.Text {
				text.WriteString(value)
			}
		}
		if !strings.Contains(text.String(), "Input tag: "+label.Code) || !strings.HasSuffix(text.String(), "Condition: "+label.Label) {
			t.Fatalf("Word label differs at %s/D%d: %q", label.File, label.BodyChild, text.String())
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no Word label verified")
	}
}

func TestParentTokensPreserveNumbersUnitsAndClinicalQualifiers(t *testing.T) {
	labels, err := newParentLabels(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"0.005 g / 0007", "12.50 mL; 0.3 mg; 90 g", "Vitamin B12; IDDSI 4; WHO 2006", "6-8 months; 2026-11-24; z-score -2.1", "No home challenge; suspected, not confirmed.", "জিরা (0.1 g); पानी 42 g"} {
		got, err := labels.clean(value, "test")
		if err != nil || got != value {
			t.Fatalf("changed readable value %q to %q: %v", value, got, err)
		}
	}
	got, err := labels.clean("Suspected ALG-FISH; do not infer tolerance.", "test")
	if err != nil || got != "Suspected Fish; do not infer tolerance." {
		t.Fatalf("verified allergen name: %q, %v", got, err)
	}
	got, err = labels.clean("Dysphagia_Suspected: Yes. Signs do not establish a diagnosis.", "clinical/history")
	if err != nil || got != "Suspected swallowing difficulty: Yes. Signs do not establish a diagnosis." {
		t.Fatalf("verified clinical concern: %q, %v", got, err)
	}
	for code, want := range map[string]string{"parent_reported": "Parent reported", "clinician_documented": "Clinician documented"} {
		form, err := os.ReadFile("../../web/src/components/allergen-details.tsx")
		if err != nil || !bytes.Contains(form, []byte(fmt.Sprintf(`value: %q, label: %q`, code, want))) {
			t.Fatalf("report source label missing from input form: %s (%v)", code, err)
		}
		got, err := labels.clean("Fish; confirmed; "+code, "allergen/history")
		if err != nil || got != "Fish; confirmed; "+want {
			t.Fatalf("report source/status changed: %q, %v", got, err)
		}
	}
	for _, text := range []string{"Unknown CLD-01 qualifier", "Dish #186", "WBING0999", "Recipe_ID", "case_source"} {
		if _, err := labels.clean(text, "test"); err == nil {
			t.Fatalf("unresolved code accepted: %q", text)
		}
	}
}

func TestParentHTMLBlocksCodesAcrossRunsAndCaptions(t *testing.T) {
	labels, _ := newParentLabels(ReaderOptions{})
	for _, body := range []string{`<h2>MG-<b>WB-C12-010</b></h2>`, `<img alt="WBING0011">`, `<table><caption>CLR-001</caption></table>`, `<p title="B1-99">Readable</p>`} {
		var out bytes.Buffer
		if err := writeParentHTML(&out, []byte(body), labels); err == nil || out.Len() != 0 {
			t.Fatalf("coded output escaped: %s (%v)", body, err)
		}
	}
	if err := validateParentHTML([]byte(`<p id="B1-01" data-recipe="MG-WB-C12-010">0.3 mg</p>`), labels); err != nil {
		t.Fatal("internal anchor rejected", err)
	}
}

func parentSourceCard(t *testing.T) RecipeCard {
	t.Helper()
	const archive = "3ae4477c943f672c4912ae532c1096dfc7da351d9aea9414bf03e523799797e2"
	z, err := zip.OpenReader("../../data/case-source/" + archive + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, member := range z.File {
		if !strings.HasSuffix(member.Name, "MadamGY_WB_Case_12_CLD_01_Acute_Diarrhoea_100_Recipes.xlsx") {
			continue
		}
		r, err := member.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := f.GetRows("Recipe_Master")
		if err != nil {
			t.Fatal(err)
		}
		fields := map[string]string{}
		for i, key := range rows[3] {
			if i < len(rows[13]) {
				fields[key] = rows[13][i]
			}
		}
		if fields["Recipe_ID"] != "MG-WB-C12-010" {
			t.Fatal("source row changed")
		}
		card := RecipeCard{RecipeID: fields["Recipe_ID"], Title: fields["Recipe_Name"], Number: 1, Source: "case_source", SourceFields: fields, Safety: fields["Safety_Rule"], StorageRule: fields["Storage_Rule"], MethodSteps: splitMethodSteps(fields["Preparation_Method_FULL"]), Serving: fields["Serving_Size_g"] + " g", ReviewStatus: fields["Review_Status"], SourceRevision: &casesource.Citation{ArchiveSHA256: archive, MemberSHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Workbook: member.Name, Sheet: "Recipe_Master", Row: 14, Case: 12, RecipeID: fields["Recipe_ID"]}}
		names, ids, quantities := strings.Split(fields["Ingredient_Names"], ";"), strings.Split(fields["Ingredient_IDs"], ";"), strings.Split(fields["Ingredient_Quantities_g"], ";")
		for i, name := range names {
			card.Ingredients = append(card.Ingredients, IngredientLine{Name: strings.TrimSpace(name), SourceID: strings.TrimSpace(ids[i]), Quantity: strings.TrimSpace(quantities[i]) + " g", SourceOrdinal: i + 1})
		}
		return card
	}
	t.Fatal("source workbook missing")
	return RecipeCard{}
}

func parentCurrentDocument(t *testing.T, number int, language string, meals []MealSection) (bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	asOf := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	stored := profile.Stored{ChildID: "synthetic-parent-child", DisplayName: "Synthetic parent child", DateOfBirth: time.Date(2023, 1, 15, 0, 0, 0, 0, time.UTC), LanguageID: language}
	child := ChildSummary{DisplayName: stored.DisplayName, DateOfBirth: stored.DateOfBirth.Format("2006-01-02"), AgeMonths: 36, AgeLabel: "3 years", Language: language}
	meta := Metadata{Language: language, GenerationDate: asOf}
	credits := []CreditRow{{Role: "Consulting clinician", Name: "Synthetic clinician"}}
	set := Set{ChildID: stored.ChildID, AsOf: asOf, Book1: Book1{Metadata: meta, Child: child, SignoffCredits: credits}, Book2: Book2{Metadata: meta, Child: child, SignoffCredits: credits, MealSections: meals}}
	cp, _, err := stored.ToChildProfile(asOf)
	if err != nil || cp.AgeMonths != child.AgeMonths {
		t.Fatalf("incoherent parent fixture profile: age=%d err=%v", cp.AgeMonths, err)
	}
	var selected []models.RankedRecipe
	for _, meal := range meals {
		for _, card := range meal.Recipes {
			selected = append(selected, models.RankedRecipe{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source})
		}
	}
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	if len(selected) > 0 {
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: selected}}}
	}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != len(selected) {
		t.Fatalf("fixture reference unavailable: %v", omissions)
	}
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid parent fixture: %v", err)
	}
	native := NativeBindings(stored, set)
	if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
		t.Fatalf("parent fixture localization: %v", err)
	}
	pair := native.PairedReferenceExpectation()
	want := "none_selected"
	if len(selected) > 0 {
		want = "available"
		if language != "en" {
			want = "unavailable"
		}
	}
	if pair.State != want || want == "available" && len(pair.References) != len(selected) || want != "available" && len(pair.References) != 0 || pair.Reason == "" && want != "available" {
		t.Fatalf("unexpected parent fixture pair: %+v", pair)
	}
	signoff, err := native.Book2SignoffExpectation(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[number-1])
	if err != nil {
		t.Fatal(err)
	}
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: number, ExpectedLanguage: language, PairedReferences: &pair, Book2Signoff: signoff}
	if want != "unavailable" {
		if err := validatePairedReferences(doc.RecipeReferences, options); err != nil {
			t.Fatal(err)
		}
	}
	return doc, options
}

func parentRecipeEntry(t *testing.T, doc bookdocx.ReaderDocument, code, recipeID string) *bookdocx.Entry {
	t.Helper()
	for _, node := range doc.Nodes {
		if node.Module == nil || node.Module.Code != code {
			continue
		}
		for i := range node.Module.Content.Entries {
			entry := &node.Module.Content.Entries[i]
			if entry.ID == recipeID {
				return entry
			}
		}
	}
	t.Fatalf("missing recipe entry %s/%s", code, recipeID)
	return nil
}

func TestParentActualCardSourceAndIngredientLocatorsStayInternal(t *testing.T) {
	card := parentSourceCard(t)
	card.RecipeVersion = card.SourceRevision.ArchiveSHA256
	card.SourceCandidateID = casesource.CandidateID(card.RecipeVersion, card.RecipeID)
	blocks := nativeRecipeAt(card, "School Tiffin", 43, "B2-12")
	for _, module := range []int{44, 45, 48} {
		blocks = append(blocks, nativeRecipeAt(card, "School Tiffin", module, "B2-12")[1:]...)
	}
	blocks = append(blocks, nativeText(card.Safety))
	d, options := parentCurrentDocument(t, 2, "en", []MealSection{{Title: "School Tiffin", Recipes: []RecipeCard{card}}})
	parentRecipeEntry(t, d, "B2-12", card.RecipeID).Blocks = blocks
	before, _ := json.Marshal(d)
	modelBefore, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	clean, err := PrepareParentReader(d, options)
	if err != nil {
		t.Fatal(err)
	}
	if entry := parentRecipeEntry(t, clean, "B2-12", card.RecipeID); entry.SourceKey != options.PairedReferences.References[0].SourceKey {
		t.Fatal("internal identity changed")
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, d, options); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, out.String()))
	for _, want := range []string{card.Title, card.Safety, card.StorageRule, card.ReviewStatus, "Source serving: " + card.Serving} {
		if !strings.Contains(text, want) {
			t.Fatalf("lost source text %q", want)
		}
	}
	for _, ingredient := range card.Ingredients {
		want := fmt.Sprintf("%d. %s: %s", ingredient.SourceOrdinal, ingredient.Name, ingredient.Quantity)
		if !strings.Contains(text, want) {
			t.Fatalf("ingredient name, amount or order changed: %q", want)
		}
	}
	for _, code := range []string{card.RecipeID, "WBING0011", "case_source", "B2-56"} {
		if strings.Contains(text, code) {
			t.Fatalf("visible code %s", code)
		}
	}
	after, _ := json.Marshal(d)
	modelAfter, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	if !bytes.Equal(before, after) || !bytes.Equal(modelBefore, modelAfter) {
		t.Fatal("source or crosswalk changed")
	}
}

func TestParentActualClinicalCodesBlockWithoutDroppingQualifiers(t *testing.T) {
	card := parentSourceCard(t)
	card.RecipeVersion = card.SourceRevision.ArchiveSHA256
	card.SourceCandidateID = casesource.CandidateID(card.RecipeVersion, card.RecipeID)
	d, options := parentCurrentDocument(t, 2, "en", []MealSection{{Title: "School Tiffin", Recipes: []RecipeCard{card}}})
	before, _ := json.Marshal(d)
	modelBefore, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	_, directErr := PrepareParentReader(d, options)
	prefix := "parent page blocked at B2-12/entry/" + card.RecipeID + "/block/"
	suffix := `: unresolved code "CLD-01"`
	if directErr == nil || !strings.HasPrefix(directErr.Error(), prefix) || !strings.HasSuffix(directErr.Error(), suffix) {
		t.Fatalf("expected located clinical source guard, got %v", directErr)
	}
	block := strings.TrimSuffix(strings.TrimPrefix(directErr.Error(), prefix), suffix)
	if index, parseErr := strconv.Atoi(block); parseErr != nil || index < 0 {
		t.Fatalf("clinical source guard lacks a block index: %v", directErr)
	}
	var out bytes.Buffer
	err := RenderReaderHTML(&out, d, options)
	if err == nil || err.Error() != directErr.Error() || out.Len() != 0 {
		t.Fatalf("expected located clinical block, got %v, bytes %d", err, out.Len())
	}
	after, _ := json.Marshal(d)
	modelAfter, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
	if !bytes.Equal(before, after) || !bytes.Equal(modelBefore, modelAfter) {
		t.Fatal("blocking changed the clinical source")
	}
}

func TestParentLegacySourceLabelsAndUnknownCodeBlock(t *testing.T) {
	card := parentSourceCard(t)
	b := Book2{Metadata: Metadata{Language: "en"}, MealSections: []MealSection{{Title: "School Tiffin", Recipes: []RecipeCard{card}}}}
	before, _ := json.Marshal(b)
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind2, b.Metadata, b); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, out.String()))
	if strings.Contains(text, card.RecipeID) || !strings.Contains(text, card.Safety) || !strings.Contains(text, "0.3 g") {
		t.Fatal("legacy source content changed or code exposed")
	}
	after, _ := json.Marshal(b)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("legacy rendering changed source data")
	}
	b.MealSections[0].Recipes[0].Title += " #186"
	out.Reset()
	if err := RenderHTML(&out, Kind2, b.Metadata, b); err == nil || out.Len() != 0 {
		t.Fatal("coded title was not blocked atomically")
	}
}

func TestParentRejectsBeforeStartingPDFRenderer(t *testing.T) {
	if result, err := PrintPDF(context.Background(), []byte("<h1>WBING9999</h1>"), Metadata{}); err == nil || len(result) != 0 || !strings.Contains(err.Error(), "parent page blocked") {
		t.Fatal("coded print reached renderer", err)
	}
}

func TestParentSourceTaggedBlocksStayExact(t *testing.T) {
	card := RecipeCard{RecipeID: "MG-R-00001", Title: "Recorded dish", Source: "provider", RecipeVersion: "synthetic-fixture", Number: 1}
	block := nativeText("Do not force. 0.005 g, 12.50 mL; suspected, not confirmed.")
	block.Source, block.Role = "original-word/body/252", "warning-body"
	d, options := parentCurrentDocument(t, 2, "en", []MealSection{{Title: "School Tiffin", Recipes: []RecipeCard{card}}})
	entry := parentRecipeEntry(t, d, "B2-12", card.RecipeID)
	index := len(entry.Blocks)
	entry.Blocks = append(entry.Blocks, block)
	got, err := PrepareParentReader(d, options)
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, prepared := range parentRecipeEntry(t, got, "B2-12", card.RecipeID).Blocks {
		if reflect.DeepEqual(prepared, block) {
			matches++
		}
	}
	if matches != 1 {
		t.Fatal("source-tagged content or identity changed")
	}
	entry.Blocks[index].Paragraph.Runs[0].Text = "Suspected ALG-FISH; do not infer tolerance."
	want := fmt.Sprintf("parent page blocked at B2-12/entry/%s/block/%d: unresolved code %q", card.RecipeID, index, "ALG-FISH")
	if rejected, err := PrepareParentReader(d, options); err == nil || err.Error() != want || !reflect.DeepEqual(rejected, bookdocx.ReaderDocument{}) {
		t.Fatalf("source-tagged text was not rejected at its exact source block: %v", err)
	}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, d, options); err == nil || err.Error() != want || output.Len() != 0 {
		t.Fatalf("source-tagged text reached output or another guard: %v", err)
	}
}

func TestParentNamesAreNeverInferredFromCodes(t *testing.T) {
	for _, test := range []struct{ name, token string }{
		{"ALG-FISH", "ALG-FISH"}, {"Recorded dish #186", "#186"}, {"MG-R-00001", "MG-R-00001"},
	} {
		for _, field := range []string{"title", "ingredient/1/name"} {
			t.Run(test.token+"/"+field, func(t *testing.T) {
				card := RecipeCard{RecipeID: "MG-R-00001", Title: "Recorded dish", Source: "provider", RecipeVersion: "synthetic-fixture", Number: 1}
				d, options := parentCurrentDocument(t, 2, "en", []MealSection{{Title: "Lunch", Recipes: []RecipeCard{card}}})
				if prepared, err := PrepareParentReader(d, options); err != nil || len(prepared.Nodes) == 0 {
					t.Fatalf("unchanged positive control failed: %v", err)
				}
				var positive bytes.Buffer
				if err := RenderReaderHTML(&positive, d, options); err != nil || positive.Len() == 0 {
					t.Fatalf("unchanged positive control did not render: %v", err)
				}
				if field == "title" {
					options.Book2.MealSections[0].Recipes[0].Title = test.name
					before, _ := json.Marshal(d)
					const stale = "recipe list source changed at B2-03"
					if rejected, err := PrepareParentReader(d, options); err == nil || err.Error() != stale || !reflect.DeepEqual(rejected, bookdocx.ReaderDocument{}) {
						t.Fatalf("stale list did not reach its source guard: %v", err)
					}
					var output bytes.Buffer
					if err := RenderReaderHTML(&output, d, options); err == nil || err.Error() != stale || output.Len() != 0 {
						t.Fatalf("stale list reached output or another guard: %v", err)
					}
					after, _ := json.Marshal(d)
					if !bytes.Equal(before, after) {
						t.Fatal("stale-list rejection changed the request")
					}
					for _, node := range d.Nodes {
						if node.Module == nil {
							continue
						}
						switch node.Module.Code {
						case "B2-03":
							node.Module.Content.Blocks = nativeRecipeIndexAt(options.Book2.MealSections, nil, "B2-03")
						case "B2-05":
							node.Module.Content.Blocks = nativeServing(*options.Book2)
						}
					}
				} else {
					options.Book2.MealSections[0].Recipes[0].Ingredients = []IngredientLine{{Name: test.name, Quantity: "0.3 g"}}
				}
				if err := validateRecipeListSources(d, options); err != nil {
					t.Fatalf("coherent coded fixture failed the list-source guard: %v", err)
				}
				before, _ := json.Marshal([]any{d, options})
				want := fmt.Sprintf("parent page blocked at %s/%s: unresolved code %q", card.RecipeID, field, test.token)
				if rejected, err := PrepareParentReader(d, options); err == nil || err.Error() != want || !reflect.DeepEqual(rejected, bookdocx.ReaderDocument{}) {
					t.Fatalf("coded %s was not rejected at its recorded field: %v", field, err)
				}
				var output bytes.Buffer
				if err := RenderReaderHTML(&output, d, options); err == nil || err.Error() != want || output.Len() != 0 {
					t.Fatalf("coded %s reached output or another guard: %v", field, err)
				}
				after, _ := json.Marshal([]any{d, options})
				if !bytes.Equal(before, after) {
					t.Fatal("recorded-field rejection changed the source or request")
				}
			})
		}
	}
}

func TestParentStageComparisonUsesSuppliedNames(t *testing.T) {
	stage := &AgeStage{StageCode: "AF99", StageName: "Recorded feeding stage", DisplayAge: "9-11 months", HardExclusion: "Do not force feeding."}
	section := Section{BlockID: "B1-008", TemplateID: "B1-STAGE-01", Title: "Feeding stages", Stage: &StagePage{Facet: "comparison", Current: stage}}
	b := Book1{Metadata: Metadata{Language: "en"}, Sections: []Section{section}}
	d := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-08", Content: bookdocx.Module{Blocks: nativeSection(section)}}}}}
	for _, native := range []bool{false, true} {
		var out bytes.Buffer
		var err error
		if native {
			err = RenderReaderHTML(&out, d, ReaderOptions{Book1: &b, Book1SourceContract: Book1SourceLegacyUnbound})
		} else {
			err = RenderHTMLWithBook1SourceContract(&out, Kind1, b.Metadata, b, Book1SourceLegacyUnbound)
		}
		if err != nil {
			t.Fatal(err)
		}
		text := compactNodeText(parseParentHTML(t, out.String()))
		if strings.Contains(text, "AF99") || !strings.Contains(text, stage.StageName) || !strings.Contains(text, stage.DisplayAge) {
			t.Fatal("stage label missing or code exposed")
		}
	}
	if stage.StageCode != "AF99" {
		t.Fatal("internal stage code changed")
	}
}

func TestParentSuppliedBengaliNamesKeepExactQuantities(t *testing.T) {
	card := finalLocaleCard()
	card.Source = casesource.CandidateSource
	card.RecipeVersion = card.SourceRevision.ArchiveSHA256
	card.SourceRevision.MemberSHA256 = strings.Repeat("b", 64)
	card.SourceRevision.Workbook = "synthetic-locale.xlsx"
	card.SourceLocale.Source = *card.SourceRevision
	d, options := parentCurrentDocument(t, 2, "bn", []MealSection{{Title: "Lunch", Recipes: []RecipeCard{card}}})
	var public bytes.Buffer
	want := "paired recipe reference outcome is unavailable: " + options.PairedReferences.Reason
	if err := RenderReaderHTML(&public, d, options); err == nil || err.Error() != want || public.Len() != 0 {
		t.Fatalf("unavailable localized pair reached public output: %v", err)
	}
	prepared, err := PrepareParentReader(d, options)
	if err != nil {
		t.Fatal(err)
	}
	text := string(readerBody(prepared, readerTestLocale(t, "bn")))
	for _, want := range []string{"জিরা", "পানীয় জল", "0.1 g", "42 g"} {
		if !strings.Contains(text, want) {
			t.Fatalf("source locale lost %q", want)
		}
	}
}
