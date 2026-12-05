package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func toiletMedicalFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := responsiveFixture(t)
	_, pair := pairReferenceFixture(t)
	set.Book2.MealSections = pair.Book2.MealSections
	set.RecipeReferences = pair.RecipeReferences
	return s, set
}

func toiletMedicalHold(t *testing.T, s *profile.Stored, set *Set) {
	t.Helper()
	s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	*set = heldSet(*s, *set)
	hold := set.Book1.RecipeHold
	set.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.", Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}}}}}
}

func toiletMedicalLanguage(set *Set, language string) {
	set.Book2.Metadata.Language = language
	set.Book2.MealSections = nil
	set.RecipeReferences = nil
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
}

func toiletMedicalBindings(t *testing.T, s profile.Stored, set Set) NativeSet {
	t.Helper()
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture hold telemetry: %v", err)
	}
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	want := "available"
	if set.Book1.RecipeHold != nil {
		want = "held"
	} else if set.Book1.Metadata.Language != "en" {
		want = "none_selected"
	}
	if pair.State != want || want == "available" && len(pair.References) == 0 {
		t.Fatalf("fixture paired outcome = %+v, want %s", pair, want)
	}
	options := toiletMedicalReaderOptions(set, n)
	if err := validatePairedReferences(n.Books[0].RecipeReferences, options); err != nil {
		t.Fatalf("fixture paired reference mismatch: %v", err)
	}
	return n
}

func toiletMedicalReaderOptions(set Set, n NativeSet) ReaderOptions {
	pair := n.PairedReferenceExpectation()
	return ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language, PairedReferences: &pair}
}

func TestToiletMedicalOriginalSource(t *testing.T) {
	path := os.Getenv("BOOK_TOILET_MEDICAL_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("source archive not supplied")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != toiletMedicalArchiveSHA {
		t.Fatal("archive identity changed")
	}
	word := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(word)) != toiletMedicalWordSHA {
		t.Fatal("Word identity changed")
	}
	var envelope struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(growthLogZipMember(t, word, "word/document.xml"), &envelope); err != nil {
		t.Fatal(err)
	}
	for _, source := range toiletMedicalSource {
		e := envelope.Body.Elements[source.D-1]
		if e.XMLName.Local != source.Kind || growthLogXMLText(t, e.XML) != source.Text {
			t.Fatalf("source D%d differs", source.D)
		}
		if source.Kind != "tbl" {
			continue
		}
		tableIndex := 0
		for _, prior := range envelope.Body.Elements[:source.D] {
			if prior.XMLName.Local == "tbl" {
				tableIndex++
			}
		}
		if source.Table != tableIndex {
			t.Fatalf("source D%d table position changed", source.D)
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+e.XML+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, r := range table.Rows {
			var cells []string
			for _, c := range r.Cells {
				cells = append(cells, growthLogXMLText(t, c.XML))
			}
			rows = append(rows, cells)
		}
		if !reflect.DeepEqual(rows, source.Rows) {
			t.Fatalf("source table D%d differs", source.D)
		}
	}
	master, err := os.ReadFile("../bookmasters/masters/v1/book1-en.docx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(master)) != toiletMedicalMasterSHA {
		t.Fatal("master identity changed")
	}
	envelope.Body.Elements = nil
	if err := xml.Unmarshal(growthLogZipMember(t, master, "word/document.xml"), &envelope); err != nil {
		t.Fatal(err)
	}
	var table struct {
		Rows []struct {
			Cells []struct {
				XML string `xml:",innerxml"`
			} `xml:"tc"`
		} `xml:"tr"`
	}
	if err := xml.Unmarshal([]byte("<tbl>"+envelope.Body.Elements[58].XML+"</tbl>"), &table); err != nil {
		t.Fatal(err)
	}
	if got := growthLogXMLText(t, table.Rows[5].Cells[2].XML); got != "Dates, successes, accidents, barriers and next action." {
		t.Fatalf("master descriptor changed: %q", got)
	}
}

func TestToiletMedicalFormsAndBranches(t *testing.T) {
	tests := []struct {
		name      string
		selection toiletMedicalSelection
	}{
		{"off", toiletMedicalSelection{}}, {"training", toiletMedicalSelection{Training: true}},
		{"constipation", toiletMedicalSelection{Constipation: true}}, {"bedwetting", toiletMedicalSelection{BedWetting: true}},
		{"both", toiletMedicalSelection{Training: true, Constipation: true, BedWetting: true}},
	}
	for _, tc := range tests {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/held=%t", tc.name, held), func(t *testing.T) {
				s, set := toiletMedicalFixture(t)
				set.Book1.ToiletTrainingSelected, set.Book1.ConstipationSelected, set.Book1.BedWettingSelected = tc.selection.Training, tc.selection.Constipation, tc.selection.BedWetting
				set.Book1.Sections = []Section{
					{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Domains: []DailyDomain{{ID: "DL-TOIL-01", Domain: "Readiness", RedFlag: "TRAINING WARNING"}}, Trackers: []TrackerSpec{{Title: "Existing tracker", Columns: []string{"duplicate tracker"}, Alarm: "TRACKER WARNING", Review: "TRACKER REVIEW", Rows: 1}}},
					{BlockID: "B1-024", TemplateID: "B1-DAILY-01", Title: "Night dryness", Domains: []DailyDomain{{ID: "DL-TOIL-03", Domain: "Night dryness", RedFlag: "NIGHT WARNING"}}},
					{BlockID: "B1-017", TemplateID: "B1-TRACKER-01", Title: "Bowel record"},
				}
				if held {
					toiletMedicalHold(t, &s, &set)
				}
				before, _ := json.Marshal(set)
				n := toiletMedicalBindings(t, s, set)
				for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
					m := n.Books[0].Modules[code]
					if m.Suppressed == tc.selection.includes(code) {
						t.Fatalf("%s suppression=%t", code, m.Suppressed)
					}
					if !m.Suppressed && !hasToiletSource(m.Blocks, toiletMedicalSourcePrefix) {
						t.Fatalf("%s source missing", code)
					}
				}
				for _, code := range []string{"B1-37", "B1-38", "B1-41"} {
					data, _ := json.Marshal(n.Books[0].Modules[code])
					if strings.Contains(string(data), "duplicate tracker") {
						t.Fatalf("%s repeats old tracker", code)
					}
				}
				if tc.selection.Training {
					for _, spec := range []struct {
						code, locator string
						count         int
					}{{"B1-37", "D731/T40", 10}, {"B1-37", "D733/T41", 6}, {"B1-38", "D781/T42", 5}} {
						var found *bookdocx.Table
						for _, b := range toiletMedicalBlocks(spec.code, tc.selection) {
							if b.Source == toiletMedicalSourcePrefix+spec.locator {
								found = b.Table
							}
						}
						if found == nil || len(found.Rows) != spec.count+1 {
							t.Fatalf("form %s missing or changed", spec.locator)
						}
						for _, row := range found.Rows[1:] {
							if len(row) != 2 || row[1] != "" {
								t.Fatalf("form %s contains a recorded value", spec.locator)
							}
						}
					}
					for _, code := range []string{"B1-37", "B1-38", "B1-41"} {
						data, _ := json.Marshal(n.Books[0].Modules[code])
						if !strings.Contains(string(data), "TRACKER WARNING") || !strings.Contains(string(data), "TRACKER REVIEW") {
							t.Fatalf("%s lost provider warning", code)
						}
					}
					blocks := toiletMedicalBlocks("B1-41", tc.selection)
					if len(blocks) != 3 || blocks[1].Table == nil || len(blocks[1].Table.Rows) != 5 || len(blocks[1].Table.Rows[0]) != 6 {
						t.Fatal("original tracker shape changed")
					}
					for _, row := range blocks[1].Table.Rows[1:] {
						for _, cell := range row {
							if cell != "" {
								t.Fatal("tracker populated")
							}
						}
					}
					if !reflect.DeepEqual(blocks[2].Table.Rows, [][]string{{"Successes", "Barriers", "Next action"}, {"", "", ""}}) {
						t.Fatal("master fields changed")
					}
				}
				if tc.selection.includes("B1-40") {
					blocks := toiletMedicalBlocks("B1-40", tc.selection)
					table := blocks[1].Table
					for _, row := range table.Rows[1:] {
						isBowel := row[0] == "Persistent constipation" || row[0] == "Pain or bleeding" || row[0] == "Severe abdominal symptoms" || row[0] == "Other concerning symptoms"
						if isBowel && !tc.selection.Constipation || !isBowel && !tc.selection.BedWetting {
							t.Fatalf("unselected warning row %q", row[0])
						}
					}
					form := blocks[len(blocks)-1].Table
					if len(form.Rows) != 9 {
						t.Fatal("medical form fields changed")
					}
					for _, row := range form.Rows[1:] {
						if len(row) != 2 || row[1] != "" {
							t.Fatal("medical record populated")
						}
					}
				}
				if held && !n.Books[0].Modules["B1-17"].Suppressed {
					t.Fatal("hold lost")
				}
				after, _ := json.Marshal(set)
				if !bytes.Equal(before, after) {
					t.Fatal("assembled input mutated")
				}
			})
		}
	}
}

func hasToiletSource(blocks []bookdocx.Block, prefix string) bool {
	for _, b := range blocks {
		if strings.HasPrefix(b.Source, prefix) {
			return true
		}
	}
	return false
}

func toiletMedicalTestOptions(s toiletMedicalSelection) ReaderOptions {
	return ReaderOptions{Book1: &Book1{Child: ChildSummary{AgeMonths: 36}, ToiletTrainingSelected: s.Training, ConstipationSelected: s.Constipation, BedWettingSelected: s.BedWetting}, ExpectedBook: 1, ExpectedLanguage: "en"}
}

func toiletMedicalPreparedAudit(t *testing.T, doc bookdocx.ReaderDocument, options ReaderOptions) (ToiletSelectionAudit, error) {
	t.Helper()
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		return ToiletSelectionAudit{}, err
	}
	return PreparedToiletSelection(prepared, options)
}

func TestToiletMedicalUntranslatedAndSelectionGuard(t *testing.T) {
	var missingSelection bytes.Buffer
	if err := RenderReaderHTML(&missingSelection, bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}, ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"}); err == nil || missingSelection.Len() != 0 {
		t.Fatal("current Book 1 accepted a missing selection context")
	}
	s, set := toiletMedicalFixture(t)
	result, err := RenderReader(context.Background(), NativeBindings(s, set).Books[0], ReaderOptions{ExpectedBook: 1, ExpectedLanguage: "en"})
	if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" {
		t.Fatal("current Book 1 reader accepted a missing selection context")
	}
	for _, language := range []string{"bn", "hi"} {
		s, set := toiletMedicalFixture(t)
		set.Book1.Metadata.Language, s.LanguageID = language, language
		toiletMedicalLanguage(&set, language)
		set.Book1.ToiletTrainingSelected, set.Book1.BedWettingSelected = true, true
		n := toiletMedicalBindings(t, s, set)
		for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
			if hasToiletSource(n.Books[0].Modules[code].Blocks, toiletMedicalSourceFamily) {
				t.Fatalf("%s inserted English source in %s", code, language)
			}
		}
		if len(n.Omissions[0]) == 0 {
			t.Fatalf("%s lacks an omission", language)
		}
		set.Book1.ToiletTrainingSelected, set.Book1.BedWettingSelected = false, false
		set.Book1.Sections = []Section{{BlockID: "B1-023", Title: "training"}, {BlockID: "B1-024", Title: "night"}}
		result, err := parentLegacyToiletMedicalForms(set.Book1, true)
		if err != nil {
			t.Fatal(err)
		}
		projected := result.(Book1)
		if len(projected.Sections) != 0 {
			t.Fatalf("%s retained unselected legacy sections", language)
		}
	}
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1", TemplateSHA256: toiletMedicalMasterSHA}}
	options := toiletMedicalTestOptions(toiletMedicalSelection{Training: true})
	expected, err := toiletMedicalExpectedDocument(options, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"B1-37", "B1-38", "B1-41"} {
		module := expected[code]
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &module})
	}
	if err := validateToiletMedicalSource(doc, options); err != nil {
		t.Fatal(err)
	}
	if err := validateToiletMedicalSource(doc, toiletMedicalTestOptions(toiletMedicalSelection{})); err == nil {
		t.Fatal("unselected training source accepted")
	}
	for i := range doc.Nodes[0].Module.Content.Blocks {
		if doc.Nodes[0].Module.Content.Blocks[i].Table != nil {
			doc.Nodes[0].Module.Content.Blocks[i].Table.Rows[1][1] = "not recorded"
			break
		}
	}
	if err := validateToiletMedicalSource(doc, toiletMedicalTestOptions(toiletMedicalSelection{Training: true})); err == nil {
		t.Fatal("filled readiness observation accepted")
	}
	legacy := toiletMedicalTestOptions(toiletMedicalSelection{Training: true})
	legacy.Book1SourceContract = Book1SourceLegacyUnbound
	if err := validateToiletMedicalSource(bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}, legacy); err != nil {
		t.Fatalf("explicit unbound legacy rejected: %v", err)
	}
	legacy.Book1SourceContract = Book1SourceContract(255)
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}, legacy); err == nil || out.Len() != 0 {
		t.Fatal("unknown source contract accepted")
	}
}

func TestToiletMedicalSelectedHeading(t *testing.T) {
	for _, tc := range []struct {
		name      string
		selection toiletMedicalSelection
		want      string
	}{
		{"constipation", toiletMedicalSelection{Constipation: true}, "Constipation"},
		{"bedwetting", toiletMedicalSelection{BedWetting: true}, "Bed-wetting"},
		{"both", toiletMedicalSelection{Constipation: true, BedWetting: true}, "Constipation and bed-wetting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", TemplateSHA256: toiletMedicalMasterSHA}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-40", Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Constipation and bed-wetting"}}}}}, Content: bookdocx.Module{Blocks: toiletMedicalBlocks("B1-40", tc.selection)}}}}}
			if err := prepareToiletMedicalTitle(&doc, tc.selection); err != nil {
				t.Fatal(err)
			}
			if got := parentBook2Runs(doc.Nodes[0].Module.Title[0].Runs); got != tc.want {
				t.Fatalf("heading %q, want %q", got, tc.want)
			}
		})
	}
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", TemplateSHA256: toiletMedicalMasterSHA}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-40", Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "changed"}}}}}, Content: bookdocx.Module{Blocks: toiletMedicalBlocks("B1-40", toiletMedicalSelection{Constipation: true})}}}}}
	if err := prepareToiletMedicalTitle(&doc, toiletMedicalSelection{Constipation: true}); err == nil {
		t.Fatal("changed source heading accepted")
	}
}

func TestToiletMedicalLegacyRejectsInjectedSections(t *testing.T) {
	_, set := responsiveFixture(t)
	set.Book1.ToiletTrainingSelected = true
	for _, template := range []string{toiletMedicalTemplate, toiletMedicalGapTemplate, "B1-TOILET-PROVIDER-01"} {
		for _, n := range []int{1, 2} {
			set.Book1.Sections = nil
			for range n {
				set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "B1-37", TemplateID: template, Title: "unexpected"})
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || out.Len() != 0 {
				t.Fatal("injected legacy section accepted")
			}
			if _, err := parentLegacyToiletMedicalForms(set.Book1, false); err == nil {
				t.Fatal("explicit legacy mode accepted an injected source section")
			}
		}
	}
}

func TestToiletMedicalLegacyContractAndLanguage(t *testing.T) {
	_, set := responsiveFixture(t)
	set.Book1.ToiletTrainingSelected = true
	set.Book1.Sections = []Section{{BlockID: "B1-023", Title: "Original tracker"}}
	before, err := json.Marshal(set.Book1)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := parentLegacyToiletMedicalForms(set.Book1, false)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(legacy)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("explicit legacy mode changed the original book: %v", err)
	}
	meta := set.Book1.Metadata
	meta.Language = "hi"
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, meta, set.Book1); err == nil || out.Len() != 0 {
		t.Fatal("selected source accepted mismatched output language")
	}
	if err := validateLegacyToiletMedicalLanguage(set.Book1, meta, false); err != nil {
		t.Fatalf("explicit legacy mode rejected older metadata: %v", err)
	}
}

func TestToiletMedicalConstipationProviderEligibility(t *testing.T) {
	for _, age := range []int{11, 12, 216, 217} {
		for _, active := range []bool{false, true} {
			for _, held := range []bool{false, true} {
				t.Run(fmt.Sprintf("age=%d/active=%t/held=%t", age, active, held), func(t *testing.T) {
					s, set := toiletMedicalFixture(t)
					s.DateOfBirth = set.AsOf.AddDate(0, -age, 0)
					set.Book1.Child.AgeMonths = age
					set.Book1.Child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
					set.Book2.Child = set.Book1.Child
					set.Book1.ConstipationSelected = active
					set.Book1.BedWettingSelected = true
					set.Book1.Sections = []Section{{BlockID: "B1-017", TemplateID: "B1-TRACKER-01", Title: "Constipation provider detail", Purpose: "Synthetic constipation reference for a test only."}}
					if held {
						toiletMedicalHold(t, &s, &set)
					}
					want := active && age >= 12 && age <= 216
					n := toiletMedicalBindings(t, s, set)
					module, err := json.Marshal(n.Books[0].Modules["B1-40"])
					if err != nil || strings.Contains(string(module), "Constipation provider detail") != want {
						t.Fatalf("native provider eligibility differs: %s %v", module, err)
					}
					legacy, err := parentLegacyToiletMedicalForms(set.Book1, true)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, section := range legacy.(Book1).Sections {
						found = found || section.BlockID == "B1-017"
					}
					if found != want {
						t.Fatalf("legacy provider eligibility = %t, want %t", found, want)
					}
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					audit, err := toiletMedicalPreparedAudit(t, doc, toiletMedicalReaderOptions(set, n))
					if err != nil || audit.ConstipationSelected != active || audit.ConstipationEffective != want || !audit.BedWettingEffective || !audit.MedicalReviewPrinted {
						t.Fatalf("medical selection audit differs: %+v %v", audit, err)
					}
					hasAgeGap := strings.Contains(strings.Join(audit.Gaps, " "), toiletMedicalConstipationAgeGap)
					if hasAgeGap != (active && !want) {
						t.Fatalf("source age gap = %t", hasAgeGap)
					}
					var native, renderedLegacy bytes.Buffer
					if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err != nil {
						t.Fatal(err)
					}
					if err := RenderHTML(&renderedLegacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
						t.Fatal(err)
					}
					for surface, output := range map[string]string{"native": native.String(), "legacy": renderedLegacy.String()} {
						if strings.Contains(output, "Constipation provider detail") != want {
							t.Errorf("%s provider eligibility differs", surface)
						}
						if strings.Contains(output, toiletMedicalConstipationAgeGap) != (active && !want) {
							t.Errorf("%s source age gap differs", surface)
						}
					}
				})
			}
		}
	}
}

func TestToiletMedicalOutOfAgeConstipationDoesNotSelectReview(t *testing.T) {
	for _, bed := range []bool{false, true} {
		s, set := toiletMedicalFixture(t)
		s.DateOfBirth = set.AsOf.AddDate(0, -11, 0)
		set.Book1.Child.AgeMonths = 11
		set.Book1.Child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
		set.Book2.Child = set.Book1.Child
		set.Book1.ConstipationSelected, set.Book1.BedWettingSelected = true, bed
		n := toiletMedicalBindings(t, s, set)
		if !strings.Contains(strings.Join(n.Omissions[0], " "), toiletMedicalConstipationAgeGap) {
			t.Fatal("out-of-range concern lacks a named source gap")
		}
		module := n.Books[0].Modules["B1-40"]
		if module.Suppressed || hasToiletSource(module.Blocks, toiletMedicalSourcePrefix) != bed {
			t.Fatal("independent bed-wetting source or visible gap differs")
		}
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		audit, err := toiletMedicalPreparedAudit(t, doc, toiletMedicalReaderOptions(set, n))
		if err != nil || audit.ConstipationEffective || audit.MedicalReviewPrinted != bed || !strings.Contains(strings.Join(audit.Gaps, " "), toiletMedicalConstipationAgeGap) {
			t.Fatalf("out-of-range audit differs: %+v %v", audit, err)
		}
		var native, legacy bytes.Buffer
		if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err != nil || !strings.Contains(native.String(), toiletMedicalConstipationAgeGap) {
			t.Fatalf("native age gap missing: %v", err)
		}
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil || !strings.Contains(legacy.String(), toiletMedicalConstipationAgeGap) {
			t.Fatalf("legacy age gap missing: %v", err)
		}
		for _, node := range doc.Nodes {
			if node.Module != nil && node.Module.Code == "B1-40" {
				for i, block := range node.Module.Content.Blocks {
					if reflect.DeepEqual(block, nativeText(toiletMedicalConstipationAgeGap)) {
						node.Module.Content.Blocks = append(node.Module.Content.Blocks[:i], node.Module.Content.Blocks[i+1:]...)
						break
					}
				}
			}
		}
		native.Reset()
		if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err == nil || native.Len() != 0 {
			t.Fatal("missing age gap accepted")
		}
	}
}

func TestToiletMedicalOutOfAgeLanguageUnavailable(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		s, set := toiletMedicalFixture(t)
		set.Book1.Metadata.Language, s.LanguageID = language, language
		toiletMedicalLanguage(&set, language)
		s.DateOfBirth = set.AsOf.AddDate(0, -11, 0)
		set.Book1.Child.AgeMonths = 11
		set.Book1.Child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
		set.Book2.Child = set.Book1.Child
		set.Book1.ConstipationSelected = true
		n := toiletMedicalBindings(t, s, set)
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		options := toiletMedicalReaderOptions(set, n)
		if err := validateToiletMedicalSource(doc, options); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" {
			t.Fatalf("toilet age source language guard: %v", err)
		}
		var native, legacy bytes.Buffer
		if err := RenderReaderHTML(&native, doc, options); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" || native.Len() != 0 {
			t.Fatalf("native did not report unavailable language: %v", err)
		}
		result, err := RenderReader(context.Background(), n.Books[0], options)
		if err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" {
			t.Fatalf("reader did not report unavailable toilet source: %v", err)
		}
		if _, err := parentLegacyToiletMedicalForms(set.Book1, true); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" {
			t.Fatalf("legacy toilet age language guard: %v", err)
		}
		if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || err.Error() != fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language) || legacy.Len() != 0 {
			t.Fatalf("legacy did not reject unavailable language: %v", err)
		}
	}
}

func TestToiletMedicalMedicalProjectionRejectsExtraText(t *testing.T) {
	s, set := toiletMedicalFixture(t)
	set.Book1.ConstipationSelected = true
	n := toiletMedicalBindings(t, s, set)
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-40" {
			node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("unverified extra text"))
		}
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, toiletMedicalReaderOptions(set, n)); err == nil || out.Len() != 0 {
		t.Fatal("medical module accepted extra source-free text")
	}
}

func TestToiletMedicalTrainingProjectionRejectsDrift(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-37", "B1-38", "B1-41"} {
			for _, mutation := range []string{"extra", "changed", "duplicate", "missing"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, mutation), func(t *testing.T) {
					s, set := toiletMedicalFixture(t)
					set.Book1.ToiletTrainingSelected = true
					set.Book1.Sections = []Section{{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Purpose: "Provider context", Trackers: []TrackerSpec{{Title: "Tracker", Columns: []string{"Date"}, Alarm: "Provider warning", Review: "Review"}}}}
					if held {
						toiletMedicalHold(t, &s, &set)
					}
					n := toiletMedicalBindings(t, s, set)
					options := toiletMedicalReaderOptions(set, n)
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					prepared, err := PrepareParentReader(doc, options)
					if err != nil {
						t.Fatal(err)
					}
					mutate := func(blocks []bookdocx.Block) []bookdocx.Block {
						switch mutation {
						case "extra":
							return append(blocks, nativeText("unverified extra text"))
						case "changed":
							blocks[0] = nativeText("changed provider context")
						case "duplicate":
							return append(blocks, blocks[0])
						case "missing":
							return blocks[1:]
						}
						return blocks
					}
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == code {
							node.Module.Content.Blocks = mutate(node.Module.Content.Blocks)
						}
					}
					for _, node := range prepared.Nodes {
						if node.Module != nil && node.Module.Code == code {
							node.Module.Content.Blocks = mutate(node.Module.Content.Blocks)
						}
					}
					if err := validateToiletMedicalProjection(doc, options, false); err == nil {
						t.Fatal("raw toilet guard accepted changed provider projection")
					}
					var html bytes.Buffer
					if err := RenderReaderHTML(&html, doc, options); err == nil || html.Len() != 0 {
						t.Fatal("raw reader accepted changed provider projection")
					}
					if _, err := PreparedToiletSelection(prepared, options); err == nil {
						t.Fatal("prepared audit accepted changed provider projection")
					}
					if err := validateToiletMedicalProjection(prepared, options, true); err == nil {
						t.Fatal("prepared reader guard accepted changed provider projection")
					}
					module := n.Books[0].Modules[code]
					module.Blocks = mutate(module.Blocks)
					n.Books[0].Modules[code] = module
					result, err := RenderReader(context.Background(), n.Books[0], options)
					if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" {
						t.Fatal("reader accepted changed provider projection")
					}
				})
			}
		}
	}
}

func TestToiletMedicalLegacyUnboundRejectsSourceClaims(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
			for _, mutation := range []string{"intact", "extra", "provider", "incomplete", "title"} {
				t.Run(fmt.Sprintf("held=%t/%s/%s", held, code, mutation), func(t *testing.T) {
					s, set := toiletMedicalFixture(t)
					set.Book1.ToiletTrainingSelected = true
					set.Book1.ConstipationSelected = true
					set.Book1.Sections = []Section{
						{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Purpose: "Provider context"},
						{BlockID: "B1-017", TemplateID: "B1-TRACKER-01", Title: "Constipation", Purpose: "Provider context"},
					}
					if held {
						toiletMedicalHold(t, &s, &set)
					}
					n := toiletMedicalBindings(t, s, set)
					for _, other := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
						if other == code {
							continue
						}
						module := n.Books[0].Modules[other]
						var blocks []bookdocx.Block
						for _, block := range module.Blocks {
							if !strings.HasPrefix(block.Source, toiletMedicalSourceFamily) {
								blocks = append(blocks, block)
							}
						}
						if len(blocks) == 0 {
							blocks = []bookdocx.Block{nativeText("Source unavailable.")}
						}
						module.Blocks = blocks
						n.Books[0].Modules[other] = module
					}
					if !hasToiletSource(n.Books[0].Modules[code].Blocks, toiletMedicalSourceFamily) {
						t.Fatal("target source claim missing from fixture")
					}
					doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
					if err != nil {
						t.Fatal(err)
					}
					current := toiletMedicalReaderOptions(set, n)
					prepared, err := PrepareParentReader(doc, current)
					if err != nil {
						t.Fatal(err)
					}
					mutate := func(module *bookdocx.ReaderModule) {
						switch mutation {
						case "extra":
							module.Content.Blocks = append(module.Content.Blocks, nativeText("unverified extra text"))
						case "provider":
							module.Content.Blocks[0].Paragraph.Runs[0].Text = "changed provider context"
						case "incomplete":
							module.Content.Blocks = module.Content.Blocks[2:]
						case "title":
							module.Title[0].Runs[0].Text = "changed title"
						}
					}
					for _, candidate := range []*bookdocx.ReaderDocument{&doc, &prepared} {
						for _, node := range candidate.Nodes {
							if node.Module != nil && node.Module.Code == code {
								mutate(node.Module)
							}
						}
					}
					module := n.Books[0].Modules[code]
					switch mutation {
					case "extra":
						module.Blocks = append(module.Blocks, nativeText("unverified extra text"))
					case "provider":
						module.Blocks[0].Paragraph.Runs[0].Text = "changed provider context"
					case "incomplete":
						module.Blocks = module.Blocks[2:]
					}
					n.Books[0].Modules[code] = module
					legacy := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, doc, legacy); err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "unbound legacy document cannot claim") {
						t.Fatalf("legacy HTML source guard did not reject the claim: %v", err)
					}
					if err := validateToiletMedicalProjection(prepared, legacy, true); err == nil || !strings.Contains(err.Error(), "unbound legacy document cannot claim") {
						t.Fatalf("legacy prepared source guard did not reject the claim: %v", err)
					}
					if _, err := PreparedToiletSelection(prepared, legacy); err == nil || !strings.Contains(err.Error(), "unbound legacy document cannot claim") {
						t.Fatalf("legacy audit source guard did not reject the claim: %v", err)
					}
					result, err := RenderReader(context.Background(), n.Books[0], legacy)
					if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" || !strings.Contains(err.Error(), "unbound legacy document cannot claim") {
						t.Fatalf("legacy reader source guard did not reject the claim: %v", err)
					}
				})
			}
		}
	}
}

func TestToiletMedicalSourceFreeLegacyCompatibility(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := toiletMedicalFixture(t)
			set.Book1.ToiletTrainingSelected = true
			if held {
				toiletMedicalHold(t, &s, &set)
			}
			_ = toiletMedicalBindings(t, s, set)
			doc := readerFixture(t, 1, "en")
			var nodes []bookdocx.ReaderNode
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-49" {
					nodes = append(nodes, node)
				}
			}
			doc.Nodes = nodes
			legacy := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
			if err := validateToiletMedicalSource(doc, legacy); err != nil {
				t.Fatalf("source-free legacy toilet guard: %v", err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, legacy); err != nil || out.Len() == 0 {
				t.Fatalf("source-free legacy reader failed: %v", err)
			}
			prepared, err := PrepareParentReader(doc, legacy)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateToiletMedicalProjection(prepared, legacy, true); err != nil {
				t.Fatalf("source-free legacy prepared toilet guard: %v", err)
			}
			audit, err := PreparedToiletSelection(prepared, legacy)
			if err != nil || audit.State != "legacy_unbound" || audit.Effective {
				t.Fatalf("source-free legacy audit differs: %+v %v", audit, err)
			}
		})
	}
}

func TestToiletMedicalLegacyHeldPlannerGap(t *testing.T) {
	s, set := toiletMedicalFixture(t)
	toiletMedicalHold(t, &s, &set)
	n := toiletMedicalBindings(t, s, set)
	legacy := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, Book1SourceContract: Book1SourceLegacyUnbound}
	doc := readerFixture(t, 1, "en")
	if err := validatePlannerSource(doc, legacy, plannerRaw); err == nil || err.Error() != "daily planner differs from the selected Word source rows" {
		t.Fatalf("generic legacy planner gap accepted under hold: %v", err)
	}
	planner := n.Books[0].Modules["B1-49"]
	if len(planner.Blocks) != 0 || len(planner.Entries) != 0 || planner.Gap == "" {
		t.Fatal("held legacy planner gap must not claim planner rows")
	}
	found := false
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			node.Module.Content = planner
			found = true
		}
	}
	if !found {
		t.Fatal("legacy planner destination missing")
	}
	if err := validatePlannerSource(doc, legacy, plannerRaw); err != nil {
		t.Fatalf("same-generation held planner gap rejected: %v", err)
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, legacy); err != nil || out.Len() == 0 {
		t.Fatalf("held legacy planner gap reader failed: %v", err)
	}
}

func TestToiletMedicalLegacyRejectsEntryClaim(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := toiletMedicalFixture(t)
		if held {
			toiletMedicalHold(t, &s, &set)
		}
		n := toiletMedicalBindings(t, s, set)
		module := n.Books[0].Modules["B1-01"]
		module.Entries = append(module.Entries, bookdocx.Entry{ID: "claimed-source", Blocks: []bookdocx.Block{toiletMedicalBlocks("B1-37", toiletMedicalSelection{Training: true})[0]}})
		n.Books[0].Modules["B1-01"] = module
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		legacy := ReaderOptions{Book1: &set.Book1, Book1SourceContract: Book1SourceLegacyUnbound}
		prepared, err := PrepareParentReader(doc, legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateToiletMedicalProjection(prepared, legacy, true); err == nil || !strings.Contains(err.Error(), "cannot bind to an entry") {
			t.Fatalf("legacy prepared entry guard did not reject the claim: %v", err)
		}
		if _, err := PreparedToiletSelection(prepared, legacy); err == nil || !strings.Contains(err.Error(), "cannot bind to an entry") {
			t.Fatalf("legacy audit entry guard did not reject the claim: %v", err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, legacy); err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "cannot bind to an entry") {
			t.Fatalf("legacy HTML entry guard did not reject the claim: %v", err)
		}
		result, err := RenderReader(context.Background(), n.Books[0], legacy)
		if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" || !strings.Contains(err.Error(), "cannot bind to an entry") {
			t.Fatalf("legacy reader entry guard did not reject the claim: %v", err)
		}
	}
}

func TestToiletMedicalDynamicProviderLabels(t *testing.T) {
	for _, held := range []bool{false, true} {
		s, set := toiletMedicalFixture(t)
		set.Book1.ToiletTrainingSelected = true
		set.Book1.Sections = []Section{{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Caregiver choice", Purpose: "See B2-01 for context", Domains: []DailyDomain{{ID: "DL-TOIL-01", Domain: "Readiness"}}}}
		if held {
			toiletMedicalHold(t, &s, &set)
		}
		n := toiletMedicalBindings(t, s, set)
		options := toiletMedicalReaderOptions(set, n)
		doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := PrepareParentReader(doc, options)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := PreparedToiletSelection(prepared, options); err != nil {
			t.Fatalf("dynamic prepared source rejected: %v", err)
		}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, options); err != nil || out.Len() == 0 {
			t.Fatalf("dynamic provider labels rejected: %v", err)
		}
	}
}

func TestToiletMedicalSelectedTranslationUnavailable(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		for _, topic := range []string{"training", "constipation", "bedwetting"} {
			t.Run(language+"/"+topic, func(t *testing.T) {
				s, set := toiletMedicalFixture(t)
				set.Book1.Metadata.Language, s.LanguageID = language, language
				toiletMedicalLanguage(&set, language)
				set.Book1.ToiletTrainingSelected = topic == "training"
				set.Book1.ConstipationSelected = topic == "constipation"
				set.Book1.BedWettingSelected = topic == "bedwetting"
				n := toiletMedicalBindings(t, s, set)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				options := toiletMedicalReaderOptions(set, n)
				if err := validateToiletMedicalSource(doc, options); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" {
					t.Fatalf("toilet source language guard: %v", err)
				}
				if _, err := parentLegacyToiletMedicalForms(set.Book1, true); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" {
					t.Fatalf("legacy toilet source language guard: %v", err)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, options); err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" || native.Len() != 0 {
					t.Fatalf("native source language accepted: %v", err)
				}
				result, err := RenderReader(context.Background(), n.Books[0], options)
				if err == nil || err.Error() != "selected toilet or medical source is unavailable in this language" || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" {
					t.Fatal("reader accepted unavailable source language")
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || err.Error() != fmt.Sprintf("fixed observation source and its gap have no approved translation for %s", language) || legacy.Len() != 0 {
					t.Fatalf("legacy source language accepted: %v", err)
				}
				if _, err := parentLegacyToiletMedicalForms(set.Book1, false); err != nil {
					t.Fatalf("explicit older compatibility rejected: %v", err)
				}
			})
		}
	}
}

func TestToiletMedicalExcludedRecordedTracker(t *testing.T) {
	for _, block := range []string{"B1-017", "B1-023", "B1-024"} {
		t.Run(block, func(t *testing.T) {
			s, set := toiletMedicalFixture(t)
			set.Book1.Sections = []Section{{BlockID: block, Trackers: []TrackerSpec{{Columns: []string{"Observation"}, Prefilled: [][]string{{"recorded observation"}}}}}}
			before, _ := json.Marshal(set)
			n := toiletMedicalBindings(t, s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateToiletMedicalSource(doc, toiletMedicalReaderOptions(set, n)); err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") {
				t.Fatalf("recorded tracker guard: %v", err)
			}
			var native, legacy bytes.Buffer
			if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err == nil || native.Len() != 0 {
				t.Fatal("native accepted an excluded recorded tracker")
			}
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || legacy.Len() != 0 {
				t.Fatal("legacy accepted an excluded recorded tracker")
			}
			after, _ := json.Marshal(set)
			if !bytes.Equal(before, after) {
				t.Fatal("recorded tracker input mutated")
			}
		})
	}
}

func TestToiletMedicalRecordedTrackerDoesNotDisappear(t *testing.T) {
	s, set := toiletMedicalFixture(t)
	set.Book1.ToiletTrainingSelected = true
	set.Book1.Sections = []Section{{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Trackers: []TrackerSpec{{Title: "Recorded tracker", Columns: []string{"Date", "Observation"}, Prefilled: [][]string{{"2026-01-02", "recorded observation"}}}}}}
	before, _ := json.Marshal(set)
	n := toiletMedicalBindings(t, s, set)
	if !strings.Contains(strings.Join(n.Omissions[0], " "), "Recorded tracker values") {
		t.Fatal("record mapping gap missing")
	}
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := validateToiletMedicalSource(doc, toiletMedicalReaderOptions(set, n)); err == nil || !strings.Contains(err.Error(), "tracker values require a verified mapping") {
		t.Fatalf("recorded tracker guard: %v", err)
	}
	var native, legacy bytes.Buffer
	if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err == nil || native.Len() != 0 {
		t.Fatal("native accepted unmapped recorded tracker")
	}
	if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err == nil || legacy.Len() != 0 {
		t.Fatal("legacy accepted unmapped recorded tracker")
	}
	after, _ := json.Marshal(set)
	if !bytes.Equal(before, after) {
		t.Fatal("recorded model changed")
	}
}

func TestToiletMedicalBranchPreparedHeadings(t *testing.T) {
	for _, tc := range []struct {
		name, want     string
		bowel, urinary bool
	}{
		{"none", "", false, false},
		{"constipation", "Constipation", true, false},
		{"bedwetting", "Bed-wetting", false, true},
		{"both", "Constipation and bed-wetting", true, true},
	} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/held=%t", tc.name, held), func(t *testing.T) {
				s, set := toiletMedicalFixture(t)
				set.Book1.ConstipationSelected, set.Book1.BedWettingSelected = tc.bowel, tc.urinary
				if held {
					toiletMedicalHold(t, &s, &set)
				}
				n := toiletMedicalBindings(t, s, set)
				before, _ := json.Marshal(n.Books[0])
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				opts := toiletMedicalReaderOptions(set, n)
				if err := validateToiletMedicalSource(doc, opts); err != nil {
					t.Fatal(err)
				}
				sourceHeading := ""
				if tc.bowel || tc.urinary {
					sourceHeading = "Constipation and bed-wetting"
				}
				if got := toiletMedicalDOCXHeading(t, doc.DOCX); got != sourceHeading {
					t.Fatalf("source heading %q, want %q", got, sourceHeading)
				}
				prepared, err := PrepareParentReader(doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				got := ""
				for _, node := range prepared.Nodes {
					if node.Module != nil && node.Module.Code == "B1-40" {
						for _, p := range node.Module.Title {
							got += parentBook2Runs(p.Runs)
						}
					}
				}
				if got != tc.want {
					t.Fatalf("reader heading %q, want %q", got, tc.want)
				}
				var legacy bytes.Buffer
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				for _, row := range []struct {
					text string
					want bool
				}{{"Persistent constipation", tc.bowel}, {"Return of bed-wetting", tc.urinary}, {"Previous period of night-time dryness, if any", tc.bowel || tc.urinary}} {
					if strings.Contains(legacy.String(), row.text) != row.want {
						t.Errorf("legacy row %q state changed", row.text)
					}
				}
				after, _ := json.Marshal(n.Books[0])
				if !bytes.Equal(before, after) {
					t.Fatal("request changed")
				}
			})
		}
	}
}

func toiletMedicalDOCXHeading(t *testing.T, data []byte) string {
	t.Helper()
	var envelope struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(growthLogZipMember(t, data, "word/document.xml"), &envelope); err != nil {
		t.Fatal(err)
	}
	for _, e := range envelope.Body.Elements {
		if e.XMLName.Local != "tbl" {
			continue
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+e.XML+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		for _, row := range table.Rows {
			if len(row.Cells) == 3 && growthLogXMLText(t, row.Cells[0].XML) == "B1-40" {
				return growthLogXMLText(t, row.Cells[1].XML)
			}
		}
	}
	return ""
}

func TestToiletMedicalEntireSourceRequired(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, mode := range []string{"whole-module", "whole-source", "source-and-marker", "wrong-book", "wrong-language"} {
			t.Run(fmt.Sprintf("held=%t/%s", held, mode), func(t *testing.T) {
				s, set := toiletMedicalFixture(t)
				set.Book1.ToiletTrainingSelected = true
				if held {
					toiletMedicalHold(t, &s, &set)
				}
				n := toiletMedicalBindings(t, s, set)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, toiletMedicalReaderOptions(set, n)); err != nil {
					t.Fatalf("positive control: %v", err)
				}
				req := n.Books[0]
				if mode == "whole-module" {
					req.Modules["B1-37"] = bookdocx.Module{Suppressed: true, Gap: "removed"}
					var nodes []bookdocx.ReaderNode
					for _, node := range doc.Nodes {
						if node.Module == nil || node.Module.Code != "B1-37" {
							nodes = append(nodes, node)
						}
					}
					doc.Nodes = nodes
				} else {
					m := req.Modules["B1-37"]
					var kept []bookdocx.Block
					for _, b := range m.Blocks {
						if !strings.HasPrefix(b.Source, toiletMedicalSourceFamily) {
							kept = append(kept, b)
						}
					}
					if len(kept) == 0 {
						kept = []bookdocx.Block{nativeText("source absent")}
					}
					m.Blocks = kept
					req.Modules["B1-37"] = m
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == "B1-37" {
							node.Module.Content = m
						}
					}
					if mode == "source-and-marker" || mode == "wrong-book" || mode == "wrong-language" {
						doc.Version = ""
						doc.TemplateSHA256 = ""
					}
					if mode == "wrong-book" {
						doc.Book = 2
						req.Book = 2
					}
					if mode == "wrong-language" {
						doc.Language = "hi"
						req.Language = "hi"
					}
					if mode == "source-and-marker" {
						req.Version = ""
					}
				}
				if err := validateToiletMedicalSource(doc, toiletMedicalReaderOptions(set, n)); err == nil {
					t.Fatal("toilet guard accepted missing source")
				}
				out.Reset()
				if err := RenderReaderHTML(&out, doc, toiletMedicalReaderOptions(set, n)); err == nil || out.Len() != 0 {
					t.Fatal("HTML accepted missing source")
				}
				result, err := RenderReader(context.Background(), req, toiletMedicalReaderOptions(set, n))
				if err == nil || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.PreparedDocument != nil || result.RawDocument != nil || result.LayoutVersion != "" {
					t.Fatal("reader accepted missing source")
				}
			})
		}
	}
}

func TestToiletMedicalNativeLegacyAndDrift(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("selected=%t/held=%t", selected, held), func(t *testing.T) {
				s, set := toiletMedicalFixture(t)
				set.Book1.ToiletTrainingSelected, set.Book1.ConstipationSelected = selected, true
				set.Book1.Sections = []Section{
					{BlockID: "B1-023", TemplateID: "B1-DAILY-01", Title: "Training", Purpose: "Synthetic training reference for a test only."},
					{BlockID: "B1-024", TemplateID: "B1-DAILY-01", Title: "Night dryness", Purpose: "Synthetic night record reference for a test only."},
					{BlockID: "B1-017", TemplateID: "B1-TRACKER-01", Title: "Bowel record", Purpose: "Synthetic bowel record reference for a test only."},
				}
				if held {
					toiletMedicalHold(t, &s, &set)
				}
				n := toiletMedicalBindings(t, s, set)
				doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				audit, err := toiletMedicalPreparedAudit(t, doc, toiletMedicalReaderOptions(set, n))
				if err != nil {
					t.Fatal(err)
				}
				if audit.Requested != selected || audit.Effective != selected || !audit.MedicalReviewPrinted {
					t.Fatalf("audit=%+v", audit)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, toiletMedicalReaderOptions(set, n)); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				for surface, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
					for _, phrase := range []string{"Notices wet or soiled diapers", "After afternoon nap", "Successes", "Next action"} {
						if strings.Contains(output, phrase) != selected {
							t.Errorf("%s: selected=%t phrase %q", surface, selected, phrase)
						}
					}
					if !strings.Contains(output, "Previous period of night-time dryness, if any") {
						t.Errorf("%s: medical qualifier missing", surface)
					}
					if strings.Contains(output, "Return of bed-wetting") {
						t.Errorf("%s: unselected urinary warning row", surface)
					}
				}
				if !selected {
					return
				}
				for _, mutation := range []string{"text", "missing", "duplicate", "identity", "wrong-module", "filled"} {
					copyData, _ := json.Marshal(doc)
					var changed bookdocx.ReaderDocument
					if err := json.Unmarshal(copyData, &changed); err != nil {
						t.Fatal(err)
					}
					copyTestOmissionAuthority(t, doc, changed)
					var target *bookdocx.ReaderModule
					for _, node := range changed.Nodes {
						if node.Module != nil && node.Module.Code == "B1-41" {
							target = node.Module
							break
						}
					}
					if target == nil {
						t.Fatal("tracker module missing")
					}
					idx := -1
					for i, b := range target.Content.Blocks {
						if b.Source == toiletMedicalSourcePrefix+"D806/T43" {
							idx = i
							break
						}
					}
					if idx < 0 {
						t.Fatal("tracker source missing")
					}
					switch mutation {
					case "text":
						target.Content.Blocks[idx].Table.Rows[0][0] = "changed"
					case "missing":
						target.Content.Blocks = append(target.Content.Blocks[:idx], target.Content.Blocks[idx+1:]...)
					case "duplicate":
						target.Content.Blocks = append(target.Content.Blocks, target.Content.Blocks[idx])
					case "identity":
						target.Content.Blocks[idx].Source = "unknown/source"
					case "wrong-module":
						target.Code = "B1-40"
					case "filled":
						target.Content.Blocks[idx].Table.Rows[1][0] = "invented value"
					}
					if err := validateToiletMedicalSource(changed, toiletMedicalReaderOptions(set, n)); err == nil {
						t.Errorf("%s drift escaped toilet guard", mutation)
					}
					var out bytes.Buffer
					if err := RenderReaderHTML(&out, changed, toiletMedicalReaderOptions(set, n)); err == nil || out.Len() != 0 {
						t.Errorf("%s drift was not rejected atomically", mutation)
					}
				}
			})
		}
	}
}
