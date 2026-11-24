package book

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestRecipeHoldRemovesStaleCardsAndBlankPlans(t *testing.T) {
	s := storedProfileAged(36)
	s.DisplayName = "Synthetic Hold Child"
	s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := Set{AsOf: time.Now(), Book1: Book1{Metadata: Metadata{Language: language}, Sections: []Section{
				{BlockID: "B1-WHYFIT-01", TemplateID: "B1-WHYFIT-01", Prose: []string{"STALE-WHY-FIT"}},
				{BlockID: "B1-RECIPEINDEX-01", TemplateID: "B1-RECIPEINDEX-01", Prose: []string{"STALE-INDEX"}},
				{BlockID: "B1-006", TemplateID: "B1-STAGE-01", Stage: &StagePage{Facet: "schedule", Current: &AgeStage{HygieneRule: "PRESERVED-SAFETY"}}},
			}}, Book2: Book2{Metadata: Metadata{Language: language}, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{RecipeID: "STALE-RECIPE", Title: "STALE-DISH"}}}}, SafetySOP: []SafetyGuideline{{SOPID: "SYN-SOP", Rule: "PRESERVED-SOP"}}}}
			set = heldSet(s, set)
			if len(set.Book2.MealSections) != 0 || set.Book1.RecipeHold == nil {
				t.Fatal("held set retained recipe output")
			}
			n := NativeBindings(s, set)
			if err := NativeIndices(context.Background(), nil, set, &n); err != nil {
				t.Fatal(err)
			}
			for _, req := range n.Books {
				content, err := bookdocx.ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				var html bytes.Buffer
				if err := RenderReaderHTML(&html, content, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err != nil {
					t.Fatal(err)
				}
				for _, bad := range []string{"STALE-RECIPE", "STALE-DISH", "STALE-WHY-FIT", "STALE-INDEX", "Dish (from Book 2)", "This week&#39;s plan"} {
					if strings.Contains(html.String(), bad) {
						t.Fatalf("book%d retained %q", req.Book, bad)
					}
				}
				if req.Book == 2 && language == "en" {
					for _, bad := range []string{"Explain why these recipes", "Organize recipes around", "Match recipes to approved", "Select beverages from", "Meal-time recipe collections", "Ingredient-based collections", "Nutrition-targeted collections", "Illness and special-condition collections", "Personalized beverage collection", "Recipe and beverage card standard", "Connect recipes to daily use"} {
						if strings.Contains(html.String(), bad) {
							t.Fatalf("held context retained %q", bad)
						}
					}
				}
				if !strings.Contains(html.String(), hold.Message) {
					t.Fatal("hold message missing")
				}
				if req.Book == 2 && !strings.Contains(html.String(), "PRESERVED-SOP") {
					t.Fatal("safety lost")
				}
			}
			for _, sec := range set.Book1.Sections {
				b, _ := json.Marshal(nativeSection(sec))
				if strings.Contains(string(b), "Dish (from Book 2)") {
					t.Fatal("empty recipe form retained")
				}
			}
		})
	}
}

func TestRecipeHoldStopsFallbackBeforeDependencies(t *testing.T) {
	cp := models.ChildProfile{AgeMonths: 240, RecordedSwallowingConcern: true}
	cards, note := topUpInvented(context.Background(), nil, aidraft.Disabled, cp, mealCategory{Target: 1}, "", models.EngineResult{}, []RecipeCard{{RecipeID: "STALE"}})
	if len(cards) != 0 || note != models.SwallowingReviewMessage {
		t.Fatalf("cards=%v note=%q", cards, note)
	}
	if _, err := inventCard(context.Background(), nil, aidraft.Disabled, cp, mealCategory{}, "", models.EngineResult{}, nil); err == nil {
		t.Fatal("fallback did not refuse")
	}
}

func TestRecipeHoldClearsBothNamedReferenceDirections(t *testing.T) {
	for _, cause := range []string{"raw_record", "book1", "book2", "native"} {
		t.Run(cause, func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			ordinary := NativeBindings(s, set)
			if len(ordinary.Books[0].RecipeReferences) != 1 || len(ordinary.Books[1].RecipeReferences) != 1 {
				t.Fatal("ordinary reference control did not bind")
			}
			switch cause {
			case "raw_record":
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			case "book1":
				set.Book1.RecipeHold = hold
			case "book2":
				set.Book2.RecipeHold = hold
			case "native":
				ordinary.recipeHold = hold
				bindRecipeReferences(&ordinary, set)
				if len(ordinary.Books[0].RecipeReferences)+len(ordinary.Books[1].RecipeReferences) != 0 {
					t.Fatal("native hold rebound stale references")
				}
				return
			}
			held := heldSet(s, set)
			if len(held.RecipeReferences) != 0 {
				t.Fatal("held set retained reference sidecar")
			}
			n := NativeBindings(s, held)
			for _, req := range n.Books {
				if len(req.RecipeReferences) != 0 {
					t.Fatal("held book retained named pointer")
				}
			}
		})
	}
}
