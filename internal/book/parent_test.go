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

func parentDocument(blocks []bookdocx.Block, card RecipeCard) (bookdocx.ReaderDocument, ReaderOptions) {
	b := Book2{Metadata: Metadata{Language: "en"}, MealSections: []MealSection{{Title: "School Tiffin", Recipes: []RecipeCard{card}}}}
	d := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2, Language: "en"}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-12", Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "School Tiffin"}}}}}, Content: bookdocx.Module{Entries: []bookdocx.Entry{{ID: card.RecipeID, Blocks: blocks}}}}}}}
	return d, ReaderOptions{Book2: &b}
}

func TestParentActualCardSourceAndIngredientLocatorsStayInternal(t *testing.T) {
	card := parentSourceCard(t)
	card.RecipeVersion = card.SourceRevision.ArchiveSHA256
	card.SourceCandidateID = casesource.CandidateID(card.RecipeVersion, card.RecipeID)
	blocks := nativeRecipe(card, "School Tiffin", 43)
	for _, module := range []int{44, 45, 48} {
		blocks = append(blocks, nativeRecipe(card, "School Tiffin", module)[1:]...)
	}
	blocks = append(blocks, nativeText(card.Safety))
	d, options := parentDocument(blocks, card)
	asOf := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	stored := profile.Stored{ChildID: "synthetic-card-child", DisplayName: "Synthetic card child", DateOfBirth: time.Date(2023, 1, 15, 0, 0, 0, 0, time.UTC), LanguageID: "en"}
	child := ChildSummary{DisplayName: stored.DisplayName, DateOfBirth: stored.DateOfBirth.Format("2006-01-02"), AgeMonths: 36, AgeLabel: "3 years", Language: "en"}
	options.Book2.Metadata.GenerationDate = asOf
	options.Book2.Child = child
	options.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	book1 := Book1{Metadata: options.Book2.Metadata, Child: child}
	set := Set{ChildID: stored.ChildID, AsOf: asOf, Book1: book1, Book2: *options.Book2}
	cp, _, err := stored.ToChildProfile(asOf)
	if err != nil || cp.AgeMonths != 36 || set.Book1.Child != set.Book2.Child || set.Book1.Child.DisplayName != stored.DisplayName || set.Book1.Child.DateOfBirth != stored.DateOfBirth.Format("2006-01-02") {
		t.Fatalf("incoherent selected profile: age=%d err=%v", cp.AgeMonths, err)
	}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("source reference unavailable: %v", omissions)
	}
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid selected fixture: %v", err)
	}
	n := NativeBindings(stored, set)
	pair := n.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 {
		t.Fatalf("source pair unavailable: %+v", pair)
	}
	d.RecipeReferences = append([]bookdocx.RecipeReference(nil), n.Books[1].RecipeReferences...)
	d.Nodes[0].Module.Content.Entries[0].SourceKey = pair.References[0].SourceKey
	options = ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(d.RecipeReferences, options); err != nil {
		t.Fatalf("source pair differs from binding snapshot: %v", err)
	}
	before, _ := json.Marshal(d)
	modelBefore, _ := json.Marshal([]any{stored, options.Book1, options.Book2, pair})
	clean, err := PrepareParentReader(d, options)
	if err != nil {
		t.Fatal(err)
	}
	if clean.Nodes[0].Module.Code != "B2-12" || clean.Nodes[0].Module.Content.Entries[0].ID != card.RecipeID {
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
	modelAfter, _ := json.Marshal([]any{stored, options.Book1, options.Book2, pair})
	if !bytes.Equal(before, after) || !bytes.Equal(modelBefore, modelAfter) {
		t.Fatal("source or crosswalk changed")
	}
}

func TestParentActualClinicalCodesBlockWithoutDroppingQualifiers(t *testing.T) {
	card := parentSourceCard(t)
	card.RecipeVersion = card.SourceRevision.ArchiveSHA256
	card.SourceCandidateID = casesource.CandidateID(card.RecipeVersion, card.RecipeID)
	d, options := parentDocument(nativeRecipe(card, "School Tiffin", 47), card)
	asOf := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	stored := profile.Stored{ChildID: "synthetic-card-child", DisplayName: "Synthetic card child", DateOfBirth: time.Date(2023, 1, 15, 0, 0, 0, 0, time.UTC), LanguageID: "en"}
	child := ChildSummary{DisplayName: stored.DisplayName, DateOfBirth: stored.DateOfBirth.Format("2006-01-02"), AgeMonths: 36, AgeLabel: "3 years", Language: "en"}
	options.Book2.Metadata.GenerationDate = asOf
	options.Book2.Child = child
	options.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	book1 := Book1{Metadata: options.Book2.Metadata, Child: child}
	set := Set{ChildID: stored.ChildID, AsOf: asOf, Book1: book1, Book2: *options.Book2}
	cp, _, err := stored.ToChildProfile(asOf)
	if err != nil || cp.AgeMonths != 36 || set.Book1.Child != set.Book2.Child || set.Book1.Child.DisplayName != stored.DisplayName || set.Book1.Child.DateOfBirth != stored.DateOfBirth.Format("2006-01-02") {
		t.Fatalf("incoherent selected profile: age=%d err=%v", cp.AgeMonths, err)
	}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("source reference unavailable: %v", omissions)
	}
	if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid selected fixture: %v", err)
	}
	n := NativeBindings(stored, set)
	pair := n.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 1 {
		t.Fatalf("source pair unavailable: %+v", pair)
	}
	d.RecipeReferences = append([]bookdocx.RecipeReference(nil), n.Books[1].RecipeReferences...)
	d.Nodes[0].Module.Content.Entries[0].SourceKey = pair.References[0].SourceKey
	options = ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
	if err := validatePairedReferences(d.RecipeReferences, options); err != nil {
		t.Fatalf("source pair differs from binding snapshot: %v", err)
	}
	before, _ := json.Marshal(d)
	modelBefore, _ := json.Marshal([]any{stored, options.Book1, options.Book2, pair})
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
	err = RenderReaderHTML(&out, d, options)
	if err == nil || err.Error() != directErr.Error() || out.Len() != 0 {
		t.Fatalf("expected located clinical block, got %v, bytes %d", err, out.Len())
	}
	after, _ := json.Marshal(d)
	modelAfter, _ := json.Marshal([]any{stored, options.Book1, options.Book2, pair})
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
	card := RecipeCard{RecipeID: "MG-R-00001", Title: "Recorded dish"}
	block := nativeText("Do not force. 0.005 g, 12.50 mL; suspected, not confirmed.")
	block.Source, block.Role = "original-word/body/252", "warning-body"
	d, options := parentDocument([]bookdocx.Block{block}, card)
	got, err := PrepareParentReader(d, options)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Nodes[0].Module.Content.Entries[0].Blocks[0], block) {
		t.Fatal("source-tagged content or identity changed")
	}
	d.Nodes[0].Module.Content.Entries[0].Blocks[0].Paragraph.Runs[0].Text = "Suspected ALG-FISH; do not infer tolerance."
	if _, err := PrepareParentReader(d, options); err == nil {
		t.Fatal("source-tagged text was rewritten despite exact source requirement")
	}
}

func TestParentNamesAreNeverInferredFromCodes(t *testing.T) {
	for _, name := range []string{"ALG-FISH", "Recorded dish #186", "MG-R-00001"} {
		card := RecipeCard{RecipeID: "MG-R-00001", Title: name}
		d, options := parentDocument(nativeRecipe(card, "Lunch", 43), card)
		if _, err := PrepareParentReader(d, options); err == nil {
			t.Fatalf("coded recipe name accepted: %s", name)
		}
		card.Title = "Recorded dish"
		card.Ingredients = []IngredientLine{{Name: name, Quantity: "0.3 g"}}
		d, options = parentDocument(nativeRecipe(card, "Lunch", 44), card)
		if _, err := PrepareParentReader(d, options); err == nil {
			t.Fatalf("coded ingredient name accepted: %s", name)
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
	b := Book2{Metadata: Metadata{Language: "bn"}, MealSections: []MealSection{{Title: "Lunch", Recipes: []RecipeCard{card}}}}
	localized, _ := nativeSourceLanguage(b)
	d, options := parentDocument(nativeRecipe(localized.MealSections[0].Recipes[0], "Lunch", 44), card)
	d.Language = "bn"
	options.Book2 = &b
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
