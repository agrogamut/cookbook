package book

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestBooksPreserveConfirmedAllergenScreeningGaps(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	for _, group := range []string{"Tree nuts", "Peanut", "Mustard", ""} {
		t.Run(group, func(t *testing.T) {
			s := profile.Stored{DisplayName: "Screening test", DateOfBirth: asOf.AddDate(-3, 0, 0)}
			if group != "" {
				s.Allergens = []profile.DeclaredAllergen{{Group: group, Status: "confirmed", Source: "parent_reported"}}
			}
			cp, _, err := s.ToChildProfile(asOf)
			if err != nil {
				t.Fatal(err)
			}
			res, err := engine.Run(ctx, pool, cp)
			if err != nil {
				t.Fatal(err)
			}
			wantWarning := slices.Contains(res.UnscreenedAllergens, group)
			if wantWarning != (group == "Tree nuts") {
				t.Fatalf("unexpected fixture screening for %q: %v", group, res.UnscreenedAllergens)
			}
			b1, omitted1, err := AssembleBook1(ctx, pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			b2, omitted2, err := AssembleBook2(ctx, pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			for _, book := range []struct {
				kind      Kind
				meta      Metadata
				data      any
				omissions []string
			}{
				{Kind1, b1.Metadata, b1, omitted1}, {Kind2, b2.Metadata, b2, omitted2},
			} {
				var html bytes.Buffer
				if err := RenderHTML(&html, book.kind, book.meta, book.data); err != nil {
					t.Fatal(err)
				}
				for surface, text := range map[string]string{"printed HTML": html.String(), "staff omissions": strings.Join(book.omissions, "\n")} {
					hasWarning := strings.Contains(text, "Allergen screening unavailable for: "+group+".")
					if hasWarning != wantWarning {
						t.Errorf("%s %s: named screening warning present = %t, want %t", book.kind, surface, hasWarning, wantWarning)
					}
				}
				for _, claim := range []string{"Age suitability and allergy exclusion are absolute filters", "Every recipe in this book excludes"} {
					if strings.Contains(html.String(), claim) {
						t.Errorf("%s retains unsupported claim %q", book.kind, claim)
					}
				}
			}
			if group == "Tree nuts" {
				set, err := AssembleSet(ctx, pool, s, asOf)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(strings.Join(set.ProfileOmissions, "\n"), "Allergen screening unavailable for: Tree nuts.") {
					t.Fatal("shared screening limitation missing from set profile omissions")
				}
			}
		})
	}
}

func TestBooksReportUnsupportedSuspectedGroupsWithoutExcluding(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	for _, group := range []string{"Peanut", "Tree nuts", "Penut"} {
		t.Run(group, func(t *testing.T) {
			s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Allergens: []profile.DeclaredAllergen{{Group: group, Status: "suspected", Source: "parent_reported"}}}
			set, err := AssembleSet(ctx, pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			want := group != "Peanut"
			for _, b := range []struct {
				kind    Kind
				meta    Metadata
				data    any
				warning string
			}{
				{Kind1, set.Book1.Metadata, set.Book1, set.Book1.Child.SuspectedAllergenWarning},
				{Kind2, set.Book2.Metadata, set.Book2, set.Book2.Child.SuspectedAllergenWarning},
			} {
				var html bytes.Buffer
				if err := RenderHTML(&html, b.kind, b.meta, b.data); err != nil {
					t.Fatal(err)
				}
				for name, text := range map[string]string{"summary": b.warning, "HTML": html.String(), "staff": strings.Join(set.ProfileOmissions, "\n")} {
					if strings.Contains(text, "Suspected-allergen ranking unavailable for: "+group+".") != want {
						t.Errorf("%s %s incorrect suspected coverage", b.kind, name)
					}
					if strings.Contains(text, "Allergen screening unavailable for:") {
						t.Errorf("%s %s treated suspected as confirmed", b.kind, name)
					}
				}
			}
			cp, _, err := s.ToChildProfile(asOf)
			if err != nil {
				t.Fatal(err)
			}
			cp.Limit = 10000
			with, err := engine.Run(ctx, pool, cp)
			if err != nil {
				t.Fatal(err)
			}
			cp.SuspectedAllergens = nil
			without, err := engine.Run(ctx, pool, cp)
			if err != nil {
				t.Fatal(err)
			}
			if len(with.Recipes) != len(without.Recipes) {
				t.Fatal("suspected declaration changed candidate count")
			}
		})
	}
}

func TestVeganOnlyIsRecordedAndPrinted(t *testing.T) {
	pool := testPool(t)
	asOf := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Vegan: true}
	set, err := AssembleSet(context.Background(), pool, s, asOf)
	if err != nil {
		t.Fatal(err)
	}
	if set.Book2.Child.FoodPractice != "Vegan" {
		t.Fatalf("food practice=%q", set.Book2.Child.FoodPractice)
	}
	for _, row := range dataQualityChecklist(s) {
		if row.Field == "Feeding / diet practice declared" && !row.Recorded {
			t.Fatal("vegan declaration marked absent")
		}
	}
	for _, b := range []struct {
		kind Kind
		meta Metadata
		data any
		word string
	}{{Kind1, set.Book1.Metadata, set.Book1, "vegan"}, {Kind2, set.Book2.Metadata, set.Book2, "Vegan"}} {
		var html bytes.Buffer
		if err := RenderHTML(&html, b.kind, b.meta, b.data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html.String(), b.word) {
			t.Errorf("%s lost explicit vegan declaration", b.kind)
		}
	}
	if s.DietType != "" {
		t.Fatal("display changed supplied diet")
	}
}

func TestOutOfBandOmissionsCountOnlyPrintedCards(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	var positive, negative bool
	for _, restricted := range []bool{false, true} {
		s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0), Vegan: restricted}
		if restricted {
			s.Allergens = []profile.DeclaredAllergen{{Group: "Peanut", Status: "confirmed"}, {Group: "Milk", Status: "confirmed"}, {Group: "Wheat", Status: "confirmed"}}
		}
		b, omissions, err := AssembleBook2(ctx, pool, s, asOf)
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range b.MealSections {
			var ids []string
			for _, r := range section.Recipes {
				ids = append(ids, r.RecipeID)
			}
			var outside int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM engine_candidate WHERE recipe_id=ANY($1) AND NOT coalesce(min_age_months<=36 AND max_age_months>=36,false)`, ids).Scan(&outside); err != nil {
				t.Fatal(err)
			}
			prefix := fmt.Sprintf("%s (%s):", section.MealCategoryID, section.Title)
			var note string
			for _, o := range omissions {
				if strings.HasPrefix(o, prefix) && strings.Contains(o, "outside this child's age band") {
					note = o
				}
			}
			if outside == 0 {
				negative = true
				if note != "" {
					t.Errorf("all printed cards in-band but warning=%q", note)
				}
			} else {
				positive = true
				want := fmt.Sprintf("%d of %d printed recipes", outside, len(ids))
				if !strings.Contains(note, want) {
					t.Errorf("want %q in %q", want, note)
				}
			}
		}
	}
	if !positive || !negative {
		t.Fatalf("fixture needs both controls: positive=%t negative=%t", positive, negative)
	}
}

func TestBookExplanationsDistinguishRankingFromExclusion(t *testing.T) {
	cp := models.ChildProfile{DietType: "Non-vegetarian", Allergens: []string{"Peanut"},
		RegionCulture: "West Bengal / East India", BudgetBand: "Low", MaxPrepTimeMin: 5}
	section := whyTheseRecipesFitSection(cp, "Routine", "age", []string{"Constipation"})
	text := strings.Join(section.Prose, "\n")
	for _, claim := range []string{"only includes non-vegetarian", "Every recipe in this book excludes", "drawn from West Bengal", "filtered to your declared", "factored into every chapter"} {
		if strings.Contains(text, claim) {
			t.Errorf("unsupported claim %q", claim)
		}
	}
	for _, qualification := range []string{"rank", "time", "no recipes", "recorded"} {
		if !strings.Contains(text, qualification) {
			t.Errorf("missing qualification %q", qualification)
		}
	}
}
