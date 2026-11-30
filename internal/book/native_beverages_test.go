package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func beverageSelectionFixture(t *testing.T, selected bool) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.AsOf = time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	set.Book1.Metadata.GenerationDate = set.AsOf
	set.Book2.Metadata.GenerationDate = set.AsOf
	s.DateOfBirth = set.AsOf.AddDate(-3, 0, 0)
	set.Book1.Child.DateOfBirth = s.DateOfBirth.Format("2006-01-02")
	set.Book2.Child.DateOfBirth = set.Book1.Child.DateOfBirth
	child, _, err := s.ToChildProfile(set.AsOf)
	if err != nil || child.AgeMonths != 36 || set.Book1.Child.AgeMonths != child.AgeMonths || set.Book2.Child.AgeMonths != child.AgeMonths {
		t.Fatalf("inconsistent beverage fixture ages: %v", err)
	}
	if !selected {
		set.Book2.MealSections = nil
		set.RecipeReferences = nil
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_zero_candidates", Result: models.EngineResult{Steps: []models.StepResult{{Step: 13, Name: "Recipe count target", Kind: "target", CandidatesIn: 0, CandidatesOut: 0}}}}}
	} else {
		card := set.Book2.MealSections[0].Recipes[0]
		set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	}
	return s, set
}

func beverageGapDocument(t *testing.T, s profile.Stored, set Set) (bookdocx.ReaderDocument, NativeSet) {
	t.Helper()
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid beverage fixture hold state: %v", err)
	}
	before, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	native := NativeBindings(s, set)
	req := native.Books[1]
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if doc.TemplateSHA256 != "4cdb351dd8b51b3026f46c33660bbb5430e8176f8c091879c979b5e0b3d53731" {
		t.Fatal("beverage source master changed")
	}
	checked := 0
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil || m.Code < "B2-35" || m.Code > "B2-42" {
			continue
		}
		var title strings.Builder
		for _, p := range m.Title {
			for _, run := range p.Runs {
				title.WriteString(run.Text)
			}
		}
		if title.Len() == 0 {
			t.Fatalf("%s has no source title", m.Code)
		}
		want := fmt.Sprintf("No eligible selected beverage records or dedicated source master support %q. No 400-record collection is claimed.", title.String())
		bound := req.Modules[m.Code]
		if bound.Gap != want || m.Content.Gap != want || len(bound.Entries) != 0 || len(bound.Blocks) != 0 || bound.Suppressed {
			t.Fatalf("%s heading %q has mismatched or populated gap: %+v", m.Code, title.String(), bound)
		}
		checked++
	}
	if checked != 8 {
		t.Fatalf("checked %d beverage modules, want 8", checked)
	}
	selected, entries := map[string]int{}, map[string]int{}
	for _, meal := range set.Book2.MealSections {
		for _, card := range meal.Recipes {
			_, sourceKey := recipeIdentity(card)
			selected[card.RecipeID+"\x00"+sourceKey]++
		}
	}
	for _, m := range req.Modules {
		for _, e := range m.Entries {
			entries[e.ID+"\x00"+e.SourceKey]++
		}
	}
	if !reflect.DeepEqual(entries, selected) {
		t.Fatal("native source-qualified recipe occurrences differ from selected occurrences")
	}
	after, err := json.Marshal(set)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("native binding changed the assembled set")
	}
	return doc, native
}

func TestNativeBeverageGapsMatchMaster(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprintf("selected=%t", selected), func(t *testing.T) {
			s, set := beverageSelectionFixture(t, selected)
			doc, native := beverageGapDocument(t, s, set)
			var output bytes.Buffer
			options := parentFixtureOptions(t, s, set, native, 2)
			beforeDoc, _ := json.Marshal(doc)
			beforeOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
			if err := RenderReaderHTML(&output, doc, options); err != nil {
				t.Fatal(err)
			}
			modules := compactHTMLNodes(t, output.String(), func(n *html.Node) bool {
				code := compactAttr(n, "data-module")
				return code >= "B2-35" && code <= "B2-42"
			})
			if len(modules) != 8 {
				t.Fatalf("parent output has %d beverage modules", len(modules))
			}
			for _, m := range modules {
				code := compactAttr(m, "data-module")
				visible := compactNodeText(m)
				if !strings.Contains(visible, docModuleGap(doc, code)) || strings.Contains(visible, code) {
					t.Fatalf("parent gap lost or exposes module code: %s", visible)
				}
			}
			afterDoc, _ := json.Marshal(doc)
			afterOptions, _ := json.Marshal([]any{options.Book1, options.Book2, options.PairedReferences})
			if !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeOptions, afterOptions) {
				t.Fatal("beverage rendering changed the raw document or reader context")
			}
		})
	}
}

func docModuleGap(doc bookdocx.ReaderDocument, code string) string {
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil && m.Code == code {
			return m.Content.Gap
		}
	}
	return ""
}

func TestNativeBeverageGapsAssembled(t *testing.T) {
	pool := testPool(t)
	s := storedProfileAged(36)
	s.DisplayName = "Synthetic beverage binding child"
	s.LanguageID = "en"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	set, err := AssembleSet(ctx, pool, s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Book2.MealSections) == 0 || len(set.RecipeReferences) == 0 {
		t.Fatal("source fixture has no selected meals or source-qualified references")
	}
	_, _ = beverageGapDocument(t, s, set)
	t.Log("assembled beverage bindings verified")
}
