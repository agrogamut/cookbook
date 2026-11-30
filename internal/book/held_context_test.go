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
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
)

const heldScopeExpected = "General age-stage reference. These rows do not establish this child's prescribed texture or swallowing clearance."

func heldContextFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	open := func(name, hash string) *excelize.File {
		data, err := os.ReadFile("../../data/provider/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
			t.Fatal("provider source changed: " + name)
		}
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	f := open("MadamGY_Age_Feeding_Stage_Master_V1.xlsx", "28628e08b5e74c5d2ef9c0824f914459c23e81d7fb8e84e6ad946fb1bdea1e30")
	stages := feedingSafetySourceFixture(t)
	for i := range stages {
		v := reflect.ValueOf(&stages[i]).Elem()
		for field, col := range map[string]string{"Phase": "G", "ComplementaryFood": "H", "MilkContext": "I", "BreastfedMeals": "J", "BreastfedSnacks": "K", "NonBreastfedMeals": "L", "TextureMinimum": "M", "TextureProgression": "N", "FingerFood": "O", "FamilyFood": "P", "SelfFeeding": "Q", "CaregiverMode": "R", "ResponsiveFeeding": "S", "QuantityRule": "T", "VarietyRule": "U", "AnimalSourceRule": "V", "FruitVegRule": "W", "ConsistencyRule": "X", "HygieneRule": "Y", "HoneyRule": "AC", "SaltSugar": "AD", "EscalationTriggers": "AJ"} {
			text, err := f.GetCellValue("Age-Feeding Stage Master", fmt.Sprintf("%s%d", col, i+5))
			if err != nil {
				t.Fatal(err)
			}
			v.FieldByName(field).SetString(text)
		}
	}
	f = open("MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx", "9a7c5d3dd0acda9819ccdf1297c8dee18be97f920641c555f1430e9e36405740")
	cell := func(col string) string {
		text, err := f.GetCellValue("Book 1 Content Master", col+"10")
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	sec := Section{BlockID: cell("A"), Title: cell("C"), Subtitle: cell("D"), Purpose: cell("H"), Covers: splitDeclared(cell("I")), TemplateID: "B1-STAGE-01", Part: "C", Stage: &StagePage{Facet: "schedule", Prev: &stages[4], Current: &stages[5], Next: &stages[6]}}
	if sec.BlockID != "B1-006" || sec.Stage.Current.StageCode != "AF05" {
		t.Fatal("wrong source rows")
	}
	set.Book1.Sections = []Section{sec}
	for _, spec := range [][2]string{{"B1-005", "target"}, {"B1-007", "approach"}, {"B1-008", "comparison"}} {
		other := sec
		stage := *sec.Stage
		stage.Facet = spec[1]
		other.Stage = &stage
		other.BlockID = spec[0]
		other.Title = "Source stage reference"
		other.Subtitle = ""
		other.Purpose = ""
		other.Covers = nil
		if other.BlockID == "B1-007" {
			fields := make([]string, 4)
			for i, column := range []string{"C", "D", "H", "I"} {
				value, err := f.GetCellValue("Book 1 Content Master", column+"11")
				if err != nil {
					t.Fatal(err)
				}
				fields[i] = value
			}
			other.Title, other.Subtitle, other.Purpose, other.Covers = fields[0], fields[1], fields[2], splitDeclared(fields[3])
		}
		set.Book1.Sections = append(set.Book1.Sections, other)
	}
	set.Book1.Sections = append(set.Book1.Sections, nutritionTargetSection("NT00", "no applicable clinical marker, routine age-appropriate default", nutritionTargetRow{TargetName: "Routine age-appropriate nutrition", Book1Output: "Source target action"}), dataQualitySection(dataQualityChecklist(s)))
	return s, set
}

func heldContextTestProjection(t *testing.T, s profile.Stored, set Set) Set {
	t.Helper()
	view := heldSet(s, set)
	if hold := view.Book1.RecipeHold; hold != nil {
		view.Book2.SelectionRuns = []SelectionRun{{State: "selection_not_run_due_to_hold", Result: models.EngineResult{
			RecipeHold: hold, TargetReason: "Target not selected: recipe selection is on hold.",
			Steps: []models.StepResult{{Step: 3, Name: "Swallowing specialist review", Kind: "hard_filter", Execution: "not_run_due_to_hold", CandidatesIn: -1, CandidatesOut: -1, Note: hold.Message}},
		}}}
	} else if len(view.Book2.MealSections) > 0 && len(view.Book2.MealSections[0].Recipes) > 0 {
		card := view.Book2.MealSections[0].Recipes[0]
		view.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	}
	if err := validateHeldAssembly(s, view.Book1, view.Book2); err != nil {
		t.Fatalf("invalid held-context test assembly: %v", err)
	}
	return view
}

func TestHeldContextActualSourcePaths(t *testing.T) {
	for _, cause := range []string{"off", "raw", "expired", "linked"} {
		t.Run(cause, func(t *testing.T) {
			s, set := heldContextFixture(t)
			switch cause {
			case "raw":
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			case "expired":
				onset := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
				days := 1
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &days}}
			case "linked":
				s.LinkedSwallowingConcern = true
			}
			set.Book1.Sections[len(set.Book1.Sections)-1] = dataQualitySection(dataQualityChecklist(s))
			before, _ := json.Marshal(set)
			held := heldContextTestProjection(t, s, set)
			n := NativeBindings(s, held)
			pair := n.PairedReferenceExpectation()
			wantPair := "held"
			if cause == "off" {
				wantPair = "available"
			}
			if pair.State != wantPair {
				t.Fatalf("paired outcome %q, want %q", pair.State, wantPair)
			}
			for i, req := range n.Books {
				if req.Book != 1 {
					continue
				}
				doc, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				docBefore, _ := json.Marshal(doc)
				var out bytes.Buffer
				options := ReaderOptions{Book1: &held.Book1, Book2: &held.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
				if err := validatePairedReferences(req.RecipeReferences, options); err != nil {
					t.Fatal(err)
				}
				if err := RenderReaderHTML(&out, doc, options); err != nil {
					t.Fatal(err)
				}
				checkHeldContextText(t, compactNodeText(parseParentHTML(t, out.String())), i+1, cause != "off", set)
				after, _ := json.Marshal(doc)
				if !bytes.Equal(docBefore, after) {
					t.Fatal("source document mutated")
				}
			}
			for i, data := range []any{held.Book1} {
				var out bytes.Buffer
				kind := Kind1
				meta := held.Book1.Metadata
				if i == 1 {
					kind = Kind2
					meta = held.Book2.Metadata
				}
				if err := RenderHTML(&out, kind, meta, data); err != nil {
					t.Fatal(err)
				}
				checkHeldContextText(t, compactNodeText(parseParentHTML(t, out.String())), i+1, cause != "off", set)
			}
			after, _ := json.Marshal(set)
			if !bytes.Equal(before, after) {
				t.Fatal("raw source or assembled model mutated")
			}
		})
	}
}

func checkHeldContextText(t *testing.T, text string, book int, held bool, set Set) {
	t.Helper()
	if strings.Contains(text, "checked against the stored record") {
		t.Error("request-only fields attributed to saved record")
	}
	if !held {
		if strings.Contains(text, heldScopeExpected) {
			t.Error("ordinary stage presentation changed")
		}
		if book == 1 && !strings.Contains(text, "Meal-wise feeding plan") {
			t.Error("ordinary provider scaffold missing")
		}
		return
	}
	for _, bad := range []string{"Meal-wise feeding plan", "Translate targets into breakfast", "Only food/dish name", "detailed recipe stays in Book 2", "Provide practical schedules linked to Book 2", "are scored against", "the two books agree", "Allergen information is shown with each recipe", "behind every recipe in this book", "habits apply to this book's recipes", "This week's plan", "Dish (from Book 2)", set.Book2.MealSections[0].Recipes[0].Title} {
		if strings.Contains(text, bad) {
			t.Errorf("held book%d retained %q", book, bad)
		}
	}
	if !strings.Contains(text, models.SwallowingReviewMessage) {
		t.Error("hold notice missing")
	}
	if book == 1 {
		r := set.Book1.Sections[0].Stage.Current
		for _, want := range []string{heldScopeExpected, r.TextureMinimum, r.ComplementaryFood, r.ReviewStatus, r.HygieneRule, r.ConsistencyRule, "Meals, if breastfed", "Meals, if not breastfed", "Source target action", "Routine age-appropriate nutrition", "no applicable clinical marker"} {
			if !strings.Contains(text, want) {
				t.Errorf("lost source or scope: %q", want)
			}
		}
	}
}

func TestHeldContextEveryStageTable(t *testing.T) {
	s, set := heldContextFixture(t)
	s.LinkedSwallowingConcern = true
	held := heldSet(s, set)
	for _, sec := range held.Book1.Sections {
		if sec.Stage == nil {
			continue
		}
		before, _ := json.Marshal(sec)
		blocks := nativeSection(sec)
		for i, b := range blocks {
			if b.Table == nil || b.Table.Writable {
				continue
			}
			if b.Role != "stage-table" || i == 0 || blocks[i-1].Role != "stage-heading" {
				t.Errorf("%s unqualified stage table", sec.BlockID)
				continue
			}
			heading := parentBook2Runs(blocks[i-1].Paragraph.Runs)
			if !strings.Contains(heading, heldScopeExpected) || !strings.Contains(heading, "months") || !strings.Contains(heading, "Source status:") {
				t.Error("stage context missing own age/status")
			}
			html := readerStageTable(*blocks[i-1].Paragraph, *b.Table)
			if strings.Count(html, "<thead>") != strings.Count(html, "General age-stage reference.") {
				t.Error("scope not repeated with split table headers")
			}
		}
		if sec.Stage.Facet == "comparison" {
			for _, stage := range []*AgeStage{sec.Stage.Prev, sec.Stage.Current, sec.Stage.Next} {
				found := false
				for i, b := range blocks {
					if b.Role != "stage-table" || len(b.Table.Rows) == 0 || b.Table.Rows[0][0] != "Stage" || b.Table.Rows[0][1] != stage.StageName {
						continue
					}
					found = true
					heading := parentBook2Runs(blocks[i-1].Paragraph.Runs)
					if !strings.Contains(heading, stage.DisplayAge) || !strings.Contains(heading, fmt.Sprintf("%d-%d months", stage.AgeFrom, stage.AgeTo)) || !strings.Contains(heading, stage.ReviewStatus) {
						t.Error("comparison row used another stage's age/status")
					}
					if !reflect.DeepEqual(b.Table.Rows[2], []string{"Meals, if not breastfed", stage.NonBreastfedMeals}) {
						t.Error("comparison frequency lost its source condition")
					}
				}
				if !found {
					t.Errorf("lost comparison stage %s", stage.StageName)
				}
			}
		}
		after, _ := json.Marshal(sec)
		if !bytes.Equal(before, after) {
			t.Fatal("stage source changed")
		}
	}
}

func TestHeldContextBeyondStageSource(t *testing.T) {
	s, set := heldContextFixture(t)
	s = storedProfileAged(217)
	s.LinkedSwallowingConcern = true
	set.Book1.Child.AgeMonths, set.Book2.Child.AgeMonths = 217, 217
	if got := selectFeedingSafetyStages(217, feedingSafetySourceFixture(t)); len(got) != 0 {
		t.Fatal("source age extrapolated")
	}
	for i := range set.Book1.Sections {
		set.Book1.Sections[i].Stage = nil
	}
	n := NativeBindings(s, set)
	data, _ := json.Marshal(n.Books[0].Modules["B1-19"])
	if !bytes.Contains(data, []byte(models.SwallowingReviewMessage)) || bytes.Contains(data, []byte("Meal-wise feeding plan")) || bytes.Contains(data, []byte("Regular family texture")) {
		t.Fatal("unsupported stage replaced by plan or borrowed age guidance")
	}
}

func TestHeldContextPinnedMasterSlots(t *testing.T) {
	for language, source := range heldScheduleSources {
		t.Run(language, func(t *testing.T) {
			s, set := heldContextFixture(t)
			s.LinkedSwallowingConcern = true
			set.Book1.Metadata.Language = language
			set.Book2.Metadata.Language = language
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			original := claimParagraphs(doc)
			prefix := "master/book1/" + language + "/v1/"
			for slot, want := range map[string]string{source.Paragraph: source.Purpose + "  " + source.Text, "t1/r6/c3/p1": source.Text} {
				if original[prefix+slot] != want {
					t.Fatalf("actual source locator %s has %q", prefix+slot, original[prefix+slot])
				}
				t.Logf("exact source %s SHA%s: %s", prefix+slot, doc.TemplateSHA256, want)
			}
			before, _ := json.Marshal(doc)
			prepared, err := PrepareParentReader(doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
			if err != nil {
				t.Fatal(err)
			}
			for slot, text := range claimParagraphs(prepared) {
				if strings.Contains(text, source.Text) {
					t.Errorf("held schedule promise retained at%s", slot)
				}
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("master mutated")
			}
			drift := doc
			drift.TemplateSHA256 = "changed"
			if err := prepareParentHeldContext(&drift); err == nil {
				t.Fatal("changed master accepted")
			}
		})
	}
}

func TestHeldContextMissingStageMetadata(t *testing.T) {
	sec := Section{BlockID: "B1-006", RecipeHold: (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold(), Stage: &StagePage{Facet: "schedule", Current: &AgeStage{HygieneRule: "Synthetic preserved warning"}}}
	data, _ := json.Marshal(nativeSection(sec))
	if bytes.Contains(data, []byte("0-0 months")) || !bytes.Contains(data, []byte("Source age range not available.")) || !bytes.Contains(data, []byte("Synthetic preserved warning")) {
		t.Fatal("missing source metadata converted to an age claim or warning lost")
	}
}
