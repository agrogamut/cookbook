package book

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func validateHeldAssembly(s profile.Stored, b1 Book1, b2 Book2) error {
	if !s.HasRecordedSwallowingConcern() && b1.RecipeHold == nil && b2.RecipeHold == nil {
		if hasHeldSelectionTrace(b2) {
			return fmt.Errorf("book: selection hold telemetry conflicts with the assembled hold state")
		}
		return nil
	}
	canonical := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	if b1.RecipeHold == nil || b2.RecipeHold == nil || *b1.RecipeHold != *canonical || *b2.RecipeHold != *canonical || len(b2.SelectionRuns) != 1 || len(b2.FallbackAttempts) != 0 || len(b2.MealSections) != 0 || b2.RotationPlan != nil {
		return fmt.Errorf("book: held assembly has inconsistent selection or fallback telemetry")
	}
	run := b2.SelectionRuns[0]
	if run.MealCategoryID != "" || run.State != "selection_not_run_due_to_hold" || run.Result.RecipeHold == nil || *run.Result.RecipeHold != *canonical || len(run.Result.Recipes) != 0 || run.Result.ActiveTarget != "" || run.Result.TargetReason != "Target not selected: recipe selection is on hold." || len(run.Result.Steps) != 1 {
		return fmt.Errorf("book: held assembly has inconsistent selection or fallback telemetry")
	}
	step := run.Result.Steps[0]
	if step.Step != 3 || step.Name != "Swallowing specialist review" || step.Kind != "hard_filter" || step.Execution != "not_run_due_to_hold" || step.CandidatesIn != -1 || step.CandidatesOut != -1 || step.Note != canonical.Message {
		return fmt.Errorf("book: held assembly has inconsistent selection or fallback telemetry")
	}
	for _, section := range b1.Sections {
		if section.BlockID == "B1-WHYFIT-01" || section.BlockID == "B1-RECIPEINDEX-01" || len(section.WeeklyMealPlan) != 0 || len(section.RecipeLinkIndex) != 0 {
			return fmt.Errorf("book: held assembly contains a recipe plan or reference")
		}
	}
	return nil
}

func hasHeldSelectionTrace(b Book2) bool {
	for _, run := range b.SelectionRuns {
		if run.Result.RecipeHold != nil || run.State == "selection_not_run_due_to_hold" {
			return true
		}
		for _, step := range run.Result.Steps {
			if step.Execution == "not_run_due_to_hold" {
				return true
			}
		}
	}
	for _, attempt := range b.FallbackAttempts {
		if attempt.State == "not_run_due_to_hold" {
			return true
		}
	}
	return false
}

func heldSet(s profile.Stored, set Set) Set {
	hold := set.Book1.RecipeHold
	if hold == nil {
		hold = set.Book2.RecipeHold
	}
	if s.HasRecordedSwallowingConcern() {
		hold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	}
	if hold != nil {
		applyBook1RecipeHold(&set.Book1, hold)
		set.Book2.RecipeHold = hold
		set.Book2.MealSections = nil
		set.Book2.RotationPlan = nil
		set.RecipeReferences = nil
	}
	return set
}

func applyNativeRecipeHold(set Set, n *NativeSet) {
	hold := set.Book1.RecipeHold
	if hold == nil {
		hold = set.Book2.RecipeHold
	}
	if hold == nil {
		hold = n.recipeHold
	}
	if hold == nil {
		return
	}
	n.recipeHold = hold
	for i := range n.Books {
		n.Books[i].RecipeReferences = nil
	}
	for _, book := range []int{1, 2} {
		n.Books[book-1].Modules[fmt.Sprintf("B%d-03", book)] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(hold.Message)}}
	}
	suppress := func(book, slot int) {
		key := fmt.Sprintf("B%d-%02d", book, slot)
		n.Books[book-1].Modules[key] = bookdocx.Module{Suppressed: true, Gap: hold.Message}
	}
	for _, slot := range []int{4, 17, 20, 21, 22, 24} {
		suppress(1, slot)
	}
	blocks := []bookdocx.Block{nativeText(hold.Message)}
	for _, section := range set.Book1.Sections {
		if section.BlockID == "B1-006" {
			section.RecipeHold = hold
			blocks = append(blocks, nativeSection(section)...)
		}
	}
	n.Books[0].Modules["B1-19"] = bookdocx.Module{Blocks: blocks}
	suppress(2, 5)
	for slot := 9; slot <= 54; slot++ {
		suppress(2, slot)
	}
}

func applyBook1RecipeHold(b *Book1, hold *models.RecipeHold) {
	if hold == nil {
		return
	}
	b.RecipeHold = hold
	sections := make([]Section, 0, len(b.Sections))
	for _, section := range b.Sections {
		if section.BlockID == "B1-WHYFIT-01" || section.BlockID == "B1-RECIPEINDEX-01" {
			continue
		}
		section.RecipeHold = hold
		section.WeeklyMealPlan = nil
		section.RecipeLinkIndex = nil
		sections = append(sections, section)
	}
	b.Sections = sections
	markSheetStarts(b.Sections)
}

func assembleHeldBook2(ctx context.Context, pool *pgxpool.Pool, s profile.Stored, cp models.ChildProfile, asOf time.Time, hold *models.RecipeHold) (Book2, error) {
	gaps, err := engine.AllergenScreeningGaps(ctx, pool, cp.Allergens)
	if err != nil {
		return Book2{}, fmt.Errorf("book: held allergen coverage: %w", err)
	}
	suspected, err := suspectedAllergenRankingWarning(ctx, pool, cp.SuspectedAllergens)
	if err != nil {
		return Book2{}, fmt.Errorf("book: held suspected allergen coverage: %w", err)
	}
	safety, err := loadFoodSafetySOP(ctx, pool)
	if err != nil {
		return Book2{}, fmt.Errorf("book: held food safety: %w", err)
	}
	honey, feedingSafetySources, err := loadFeedingSafetyGuidance(ctx, pool)
	if err != nil {
		return Book2{}, fmt.Errorf("book: held feeding safety: %w", err)
	}
	foodPractice := cp.DietType
	if cp.Vegan {
		foodPractice = "Vegan"
	}
	return Book2{
		RecipeHold: hold,
		Metadata:   Metadata{Title: "My Child's Personalized Recipe Book", BookVersion: "V1", GenerationDate: asOf, Language: bookLanguage(s.LanguageID), Logo: logoDataURI},
		Child:      ChildSummary{DisplayName: s.DisplayName, DateOfBirth: s.DateOfBirth.UTC().Format("2006-01-02"), AgeMonths: cp.AgeMonths, AgeLabel: ageLabel(cp.AgeMonths), FoodPractice: foodPractice, AllergyStatus: allergyStatus(cp.Allergens, cp.SuspectedAllergens), AllergenScreeningWarning: allergenScreeningWarning(gaps), SuspectedAllergenWarning: suspected},
		SafetySOP:  safety, HoneyRule: honey, ChokingHazards: feedingChokingControls(selectFeedingSafetyStages(cp.AgeMonths, feedingSafetySources)),
		FeedingSafetySources: feedingSafetySources, SignoffCredits: signoffCredits(),
		MealSections: []MealSection{},
	}, nil
}
