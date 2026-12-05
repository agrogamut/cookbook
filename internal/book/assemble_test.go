package book

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// storedProfileAged returns a minimal profile.Stored whose derived age is approximately
// months old as of time.Now(). Tests that only need a particular age band, not a particular
// child, share this rather than each hand-rolling a DateOfBirth.
func storedProfileAged(months int) profile.Stored {
	return profile.Stored{
		ChildID:     "BOOK-TEST-AGE",
		DisplayName: "Test",
		DateOfBirth: time.Now().AddDate(0, -months, 0),
	}
}

func TestAgeLabel(t *testing.T) {
	for _, c := range []struct {
		months int
		want   string
	}{
		{8, "8 months"},
		{23, "23 months"},
		{24, "2 years"},
		{51, "4 years 3 months"}, // the prototype's own child, Aarav
	} {
		if got := ageLabel(c.months); got != c.want {
			t.Fatalf("ageLabel(%d) = %q, want %q", c.months, got, c.want)
		}
	}
}

func TestAllergyStatusNamesEveryRecordedState(t *testing.T) {
	for _, c := range []struct {
		name            string
		confirmed       []string
		suspected       []string
		wantNone        bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:     "nothing recorded",
			wantNone: true,
		},
		{
			name:      "empty lists",
			confirmed: []string{},
			suspected: []string{},
			wantNone:  true,
		},
		{
			name:            "confirmed only",
			confirmed:       []string{"Peanut"},
			wantContains:    []string{"Peanut", "Confirmed"},
			wantNotContains: []string{"AS-002"},
		},
		{
			name:         "suspected only",
			suspected:    []string{"Peanut"},
			wantContains: []string{"Peanut", "Suspected", "AS-002", "not filtered out"},
		},
		{
			name:         "both",
			confirmed:    []string{"Milk"},
			suspected:    []string{"Peanut"},
			wantContains: []string{"Milk", "Peanut", "Confirmed", "Suspected", "AS-002"},
		},
		{
			// A resolved allergen never reaches either list: ToChildProfile keeps it out
			// of both and reports it in the omissions instead, which
			// TestResolvedAllergenIsReportedAsAnOmission pins.
			name:     "resolved only",
			wantNone: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := allergyStatus(c.confirmed, c.suspected)
			const none = "No active allergy declarations recorded"
			if c.wantNone {
				if got != none {
					t.Fatalf("allergy status = %q, want %q", got, none)
				}
				return
			}
			if strings.Contains(got, none) {
				t.Fatalf("a recorded allergen must never render as %q, got %q", none, got)
			}
			for _, want := range c.wantContains {
				if !strings.Contains(got, want) {
					t.Fatalf("allergy status %q must contain %q", got, want)
				}
			}
			for _, unwanted := range c.wantNotContains {
				if strings.Contains(got, unwanted) {
					t.Fatalf("allergy status %q must not contain %q", got, unwanted)
				}
			}
		})
	}
}

// The printed page, not just the helper: a suspected allergen must be named on the book's
// own profile page, in both books, because the HTTP omissions header never reaches paper.
func TestSuspectedAllergenReachesBothPrintedBooks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)

	s := profile.Stored{
		ChildID:     "BOOK-TEST-SUSPECT",
		DisplayName: "Suspected Allergen Child",
		DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
		DietType:    "Vegetarian",
		Allergens: []profile.DeclaredAllergen{
			{Group: "Peanut", Status: "suspected", Source: "clinician"},
		},
	}

	b1, _, err := AssembleBook1(ctx, pool, s, asOf)
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	b2, _, err := AssembleBook2(ctx, pool, s, asOf)
	if err != nil {
		t.Fatalf("AssembleBook2: %v", err)
	}

	for _, c := range []struct {
		book   string
		status string
	}{{"book1", b1.Child.AllergyStatus}, {"book2", b2.Child.AllergyStatus}} {
		if strings.Contains(c.status, "No known food allergy reported") {
			t.Fatalf("%s prints %q for a child with a suspected peanut allergy", c.book, c.status)
		}
		if !strings.Contains(c.status, "Peanut") {
			t.Fatalf("%s must name the suspected group, got %q", c.book, c.status)
		}
	}
	if b1.Child.AllergyStatus != b2.Child.AllergyStatus {
		t.Fatalf("the two books disagree about the same child: %q vs %q",
			b1.Child.AllergyStatus, b2.Child.AllergyStatus)
	}

	// And it reaches the rendered page, not only the model.
	var buf bytes.Buffer
	if err := RenderHTML(&buf, Kind1, b1.Metadata, b1); err != nil {
		t.Fatalf("render book1: %v", err)
	}
	if !strings.Contains(buf.String(), "Peanut") {
		t.Fatal("the suspected group must appear on the rendered Book 1 profile page")
	}
}

// A resolved allergen prints nowhere and is reported everywhere: it excludes nothing, so
// naming it as a current status would be wrong, and dropping it silently would hide a
// recorded clinical fact from the reviewer.
func TestResolvedAllergenIsReportedAsAnOmission(t *testing.T) {
	pool := testPool(t)
	s := profile.Stored{
		ChildID:     "BOOK-TEST-RESOLVED",
		DisplayName: "Resolved Allergen Child",
		DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
		Allergens: []profile.DeclaredAllergen{
			{Group: "Egg", Status: "resolved", Source: "clinician"},
		},
	}
	b, skipped, err := AssembleBook1(context.Background(), pool, s,
		time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	if b.Child.AllergyStatus != "No active allergy declarations recorded" {
		t.Fatalf("a resolved allergen excludes nothing and must not print as a current "+
			"status, got %q", b.Child.AllergyStatus)
	}
	found := false
	for _, s := range skipped {
		if strings.Contains(s, "Egg") && strings.Contains(s, "resolved") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a resolved allergen must be named in the omissions, got %v", skipped)
	}
}

// A missing measurement renders as a writing line, never as zero. This is the assembler half
// of that contract: the pointer stays nil rather than becoming "0.0 kg".
func TestMissingGrowthStaysNil(t *testing.T) {
	pool := testPool(t)
	s := storedProfileAged(51)
	b, _, err := AssembleBook1(context.Background(), pool, s, time.Now())
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	if b.Child.WeightKg != nil || b.Child.HeightCm != nil {
		t.Fatalf("a child with no growth measurement must carry nil, got %v / %v",
			b.Child.WeightKg, b.Child.HeightCm)
	}
}

// Blocks with no template mapping must be reported, not silently dropped. A reviewer needs
// to know the book is missing sections.
func TestUnmappedBlocksAreReported(t *testing.T) {
	pool := testPool(t)
	s := storedProfileAged(51)
	_, skipped, err := AssembleBook1(context.Background(), pool, s, time.Now())
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	// 32 blocks exist and blockTemplate maps 6, so a real database must report skips.
	if len(skipped) == 0 {
		t.Fatal("no skipped blocks reported; with 6 of 32 blocks mapped this cannot be right")
	}
}

// Every one of the 32 content blocks is either rendered or named in the skip list. This is
// the honest-gap rule made checkable: a book that quietly contains 30 of 32 blocks looks
// exactly like a book that contains all of them.
//
// Only entries prefixed "block " are counted, because skipped also carries profile-level
// drops from ToChildProfile, which are not blocks.
func TestEveryBlockIsEitherRenderedOrReported(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM book1_content_block`).Scan(&total); err != nil {
		t.Fatalf("count blocks: %v", err)
	}

	// Two ages either side of the corpus, so age exclusion is exercised in both directions.
	for _, months := range []int{7, 51, 200} {
		b, skipped, err := AssembleBook1(ctx, pool, storedProfileAged(months), time.Now())
		if err != nil {
			t.Fatalf("assemble at %d months: %v", months, err)
		}
		blockSkips := 0
		for _, s := range skipped {
			if strings.HasPrefix(s, omissionBlock) {
				blockSkips++
			}
		}
		// B1-CONNECT-01 ("Being Together"), B1-NUTRITION-01 (Personal Nutrition Target) and
		// B1-DATAQUALITY-01 (data quality checklist) are all synthetic -- inserted by their
		// own insertXSection helpers, not book1_content_block rows -- so they are
		// deliberately outside this test's universe of `total`, the same way
		// B1-COVER-01/B1-TOC-01/B1-SIGNOFF-01/B1-END-01 already are. Excluded here rather
		// than counted against `total`, because `total` is specifically "how many real
		// provider blocks does this table have," and that number does not change when this
		// project adds its own page.
		synthetic := map[string]bool{
			"B1-CONNECT-01": true, "B1-NUTRITION-01": true, "B1-DATAQUALITY-01": true,
			"B1-WHYFIT-01": true,
		}
		rendered := 0
		for _, sec := range b.Sections {
			if !synthetic[sec.BlockID] {
				rendered++
			}
		}
		if got := rendered + blockSkips; got != total {
			t.Fatalf("at %d months: %d rendered + %d reported skips = %d, want %d; "+
				"a block that is neither rendered nor reported is silently absent",
				months, rendered, blockSkips, got, total)
		}
	}
}

// A rendered section must carry content. TestEveryBlockIsEitherRenderedOrReported proves
// every block is rendered or reported; it says nothing about whether a rendered block has
// anything in it, which is exactly how a heading over an empty table shipped once already
// on this branch (D1). This is the other half: for every section AssembleBook1 puts in the
// book, at least one of Rows, Growth or Callout must be non-empty.
func TestRenderedSectionsAreNotEmpty(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	for _, months := range []int{7, 51, 200} {
		b, _, err := AssembleBook1(ctx, pool, storedProfileAged(months), time.Now())
		if err != nil {
			t.Fatalf("assemble at %d months: %v", months, err)
		}
		for _, sec := range b.Sections {
			// SectionHasContent rather than a hand-written list of the shapes a section
			// can carry. The hand-written version listed rows, growth and callout, and went
			// on passing when four more content kinds were added -- a test that checks a
			// subset of the ways a page can be empty is a test that stops noticing.
			if !SectionHasContent(sec) {
				t.Fatalf("at %d months: block %s (%s) was rendered carrying nothing -- "+
					"a heading over an empty area, not a book",
					months, sec.BlockID, sec.TemplateID)
			}
		}
	}
}

// The single most important property of this package, and it covers both books because the
// provider's rule is "Condition is a STOP GATE, not a simple recipe filter". A special-care
// condition stops generation, and a book issued in the child's name -- a recipe book, or a
// Book 1 of general-population milestone tables -- is exactly the artifact that would
// override a clinician's judgement if it were produced anyway.
//
// Every condition id is read from special_care_condition_gate rather than hardcoding one:
// the gate covers six conditions, and a test that exercises one of them proves nothing about
// the other five.
// Every one of the provider's six STOP-REVIEW conditions still produces both books.
//
// This test used to assert the opposite, and the inversion is the whole of SP1: the stop
// was sized against a non-clinical operator, and the input is now a verified doctor. The
// loop over every condition id in the table is kept, because the property worth pinning is
// still "all six behave the same way", only the way has changed. See
// docs/superpowers/specs/2026-09-05-direct-generation-design.md.
func TestEverySpecialCareConditionStillProducesBothBooks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)

	rows, err := pool.Query(ctx, `SELECT condition_id FROM special_care_condition_gate ORDER BY condition_id`)
	if err != nil {
		t.Fatalf("load special-care condition ids: %v", err)
	}
	var conditionIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan condition id: %v", err)
		}
		conditionIDs = append(conditionIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("condition id rows: %v", err)
	}
	if len(conditionIDs) == 0 {
		t.Fatal("special_care_condition_gate is empty; the stop gate cannot be exercised")
	}

	for _, conditionID := range conditionIDs {
		s := profile.Stored{
			ChildID:     "BOOK-TEST-003",
			DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
			Conditions: []profile.ClinicalCondition{{
				TriggerField: "Special_Care_Condition", FlagValue: conditionID, Class: "congenital",
			}},
		}

		b2, _, err := AssembleBook2(ctx, pool, s, asOf)
		if err != nil {
			t.Fatalf("%s: a special-care child must still get a recipe book, got err = %v",
				conditionID, err)
		}
		if len(b2.MealSections) == 0 {
			t.Fatalf("%s: the recipe book has no chapters", conditionID)
		}

		b1, _, err := AssembleBook1(ctx, pool, s, asOf)
		if err != nil {
			t.Fatalf("%s: a special-care child must still get a Book 1, got err = %v",
				conditionID, err)
		}
		if len(b1.Sections) == 0 {
			t.Fatalf("%s: Book 1 has no sections", conditionID)
		}
	}
}

// An empty chapter is omitted and reported, never rendered as a heading with nothing under
// it. Four of seven categories have no mapped recipes today.
//
// The assertion is the conservation invariant, not just "some skip happened": every one of
// the 7 rows in meal_category_target must be either rendered as a chapter or named in the
// skipped list. A weaker len(skipped) == 0 check already let a real defect ship once in this
// plan, where content rows vanished from both the document and the skip list while the test
// stayed green -- counting only meal-category skip entries and reconciling against the total
// is what catches that class of bug.
func TestEmptyChaptersAreOmittedAndReported(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM meal_category_target`).Scan(&total); err != nil {
		t.Fatalf("count meal categories: %v", err)
	}

	s := profile.Stored{
		ChildID:     "BOOK-TEST-004",
		DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
		DietType:    "Vegetarian",
	}
	b, skipped, err := AssembleBook2(ctx, pool, s,
		time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("AssembleBook2: %v", err)
	}
	for _, sec := range b.MealSections {
		if len(sec.Recipes) == 0 {
			t.Fatalf("chapter %s rendered with no recipes; it should have been omitted",
				sec.MealCategoryID)
		}
	}

	// Only omissionMealCategory entries are counted, because skipped also carries
	// profile-level drops from ToChildProfile, which are not meal categories.
	categorySkips := 0
	for _, sk := range skipped {
		if strings.HasPrefix(sk, omissionMealCategory) {
			categorySkips++
		}
	}
	if got := len(b.MealSections) + categorySkips; got != total {
		t.Fatalf("%d rendered + %d reported skips = %d, want %d (all rows of "+
			"meal_category_target); a category that is neither rendered nor reported is "+
			"silently absent", len(b.MealSections), categorySkips, got, total)
	}
}

// capToTarget (engine step 13) applies its 25-recipe cap to the flat, cross-category ranked
// list before AssembleBook2 ever splits it by meal category, so today's per-chapter target of
// 25 is unreachable for more than one chapter regardless of how many safe candidates actually
// exist. Breakfast, Lunch and Dinner each carry roughly 190 recipes mapped to them (migration
// 0016), so a broad vegetarian profile at this age should reach each chapter's own target
// independently rather than sharing one book-wide cap.
func TestBook2ReachesPerChapterTargetsNotOneGlobalCap(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	s := profile.Stored{
		ChildID:     "BOOK-TEST-005",
		DateOfBirth: time.Date(2022, 5, 1, 0, 0, 0, 0, time.UTC),
		DietType:    "Vegetarian",
	}
	b, _, err := AssembleBook2(ctx, pool, s,
		time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("AssembleBook2: %v", err)
	}

	// Breakfast, Lunch and Dinner all survive this child's age/diet/allergy filters with a
	// real, non-trivial pool -- so all three should render, and only capToTarget capping the
	// whole book before category-splitting could make their combined total top out at 25 or
	// below, the way it did before this fix (13 total, 12 of the top-25 globally-ranked
	// recipes belonging to unmapped meal types like Mid-morning that contribute nothing).
	populated := 0
	for _, sec := range b.MealSections {
		if len(sec.Recipes) > 0 {
			populated++
		}
	}
	if populated < 3 {
		t.Fatalf("only %d chapter(s) rendered with recipes; want Breakfast, Lunch and Dinner "+
			"all populated for this broad vegetarian profile", populated)
	}
	if got := b.RecipeCount(); got <= 25 {
		t.Fatalf("book recipe count was %d, want more than 25 -- a total this low or capped "+
			"exactly at 25 across three well-populated chapters means capToTarget is still "+
			"capping the whole book once, before the category split, rather than each "+
			"chapter independently", got)
	}
}

// The property under test: for the ids handed to loadRecipeCards, every id ends up either as
// a rendered card or named in the skip slice, never neither. recipe_method_card joins
// recipe_master 1:1 across all 940 recipes today, so a genuine join miss cannot be produced by
// asking AssembleBook2 for a real child -- it is fabricated directly here by asking for one
// real recipe id alongside one that does not exist in recipe_method_card, exercising the exact
// path that is otherwise unreachable on current data. This is the same defect class that
// already shipped once on this branch for Book 1 content, where a dropped row left the
// rendered count and the skip list both short and the test stayed green.
func TestLoadRecipeCardsReportsAJoinMiss(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	var realID string
	if err := pool.QueryRow(ctx, `SELECT recipe_id FROM recipe_method_card LIMIT 1`).Scan(&realID); err != nil {
		t.Fatalf("find a real recipe id: %v", err)
	}
	const missingID = "MG-R-99999"

	ids := []string{realID, missingID}
	cards, skipped, err := loadRecipeCards(ctx, pool, ids, "MC-TEST", "v-test",
		map[string]bool{}, map[string][]string{}, map[string]string{}, map[string]models.RankedRecipe{},
		models.ChildProfile{}, models.EngineResult{}, aidraft.Disabled, nil)
	if err != nil {
		t.Fatalf("loadRecipeCards: %v", err)
	}

	if len(cards)+len(skipped) != len(ids) {
		t.Fatalf("%d ids requested, %d cards + %d skips = %d; every id must be either "+
			"rendered or reported, never neither",
			len(ids), len(cards), len(skipped), len(cards)+len(skipped))
	}
	if len(cards) != 1 || cards[0].RecipeID != realID {
		t.Fatalf("the real id must still be rendered, got %+v", cards)
	}
	found := false
	for _, s := range skipped {
		if strings.Contains(s, missingID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("recipe id %s has no method card row; it must be named in the skip list, got %v",
			missingID, skipped)
	}
}

// The union's headline result, pinned so a regression that quietly stops AI recipes reaching
// the pool is visible as a failing test rather than as a book nobody notices got worse.
//
// An ordinary three-year-old's Book 2 needed an out-of-band fill before migration 0039 and
// must not need one after it. The corpus holds 17 in-band Breakfast recipes for the 2-5 band
// against a 25 target, so the chapter used to reach for a teenage recipe; the AI corpus adds
// 10 more in-band, and it no longer has to.
//
// This asserts the outcome, not the mechanism: it does not care how many AI recipes are
// printed or whether any are, only that no chapter had to go outside the child's age band to
// fill itself. If the provider ever ships enough real 2-5y Breakfast recipes, this keeps
// passing for the better reason.
func TestTheUnionRemovesTheOrdinaryOutOfBandFill(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)

	s := profile.Stored{
		ChildID:     "BOOK-TEST-UNION",
		DisplayName: "Union Child",
		DateOfBirth: asOf.AddDate(-3, 0, 0),
	}

	_, omissions, err := AssembleBook2(ctx, pool, s, asOf)
	if err != nil {
		t.Fatalf("AssembleBook2: %v", err)
	}
	for _, o := range omissions {
		if strings.Contains(o, "outside this child's age band") {
			t.Fatalf("an ordinary three-year-old should no longer need an out-of-band fill "+
				"now that the AI corpus is in the candidate pool, but a chapter reported one: %s", o)
		}
	}
}

func TestPrintedAgeNotesMatchFinalCards(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)
	for _, narrow := range []bool{false, true} {
		t.Run(fmt.Sprintf("narrow_%t", narrow), func(t *testing.T) {
			s := profile.Stored{DisplayName: "Age accounting", DateOfBirth: asOf.AddDate(-3, 0, 0)}
			if narrow {
				s.Vegan = true
				s.Allergens = []profile.DeclaredAllergen{{Group: "Peanut", Status: "confirmed"}, {Group: "Milk", Status: "confirmed"}, {Group: "Wheat", Status: "confirmed"}}
			}
			b, omissions, err := AssembleBook2(ctx, pool, s, asOf)
			if err != nil {
				t.Fatal(err)
			}
			positive := 0
			for _, section := range b.MealSections {
				ids := make([]string, len(section.Recipes))
				for i, card := range section.Recipes {
					ids[i] = card.RecipeID
				}
				if len(ids) > maxRecipesPerSection || (!narrow && len(ids) != maxRecipesPerSection) {
					t.Fatal("printed count changed", section.Title, len(ids))
				}
				var outside int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM engine_candidate WHERE recipe_id=ANY($1) AND NOT(min_age_months<=36 AND max_age_months>=36)`, ids).Scan(&outside); err != nil {
					t.Fatal(err)
				}
				found := false
				for _, note := range omissions {
					if strings.HasPrefix(note, section.MealCategoryID+" (") && strings.Contains(note, "outside this child's age band") {
						found = true
						want := fmt.Sprintf("%s (%s): %d of %d printed recipes are outside this child's age band.", section.MealCategoryID, section.Title, outside, len(ids))
						if outside == 0 || !strings.HasPrefix(note, want) {
							t.Errorf("note does not describe final cards: %q, actual outside=%d total=%d", note, outside, len(ids))
						}
					}
				}
				if found != (outside > 0) {
					t.Errorf("%s outside=%d reported=%t", section.Title, outside, found)
				}
				positive += outside
			}
			if (positive > 0) != narrow {
				t.Fatal("source-backed age control changed", narrow, positive)
			}
		})
	}
}

func TestBook1EndsOnItsOwnBackPage(t *testing.T) {
	pool := testPool(t)
	for _, months := range []int{7, 51, 200} {
		b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(months), time.Now())
		if err != nil {
			t.Fatalf("assemble at %d months: %v", months, err)
		}
		var buf bytes.Buffer
		if err := RenderHTML(&buf, Kind1, b.Metadata, b); err != nil {
			t.Fatalf("render at %d months: %v", months, err)
		}
		out := buf.String()
		if dir := os.Getenv("BOOK_BACKPAGE_EVIDENCE"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("book1-%d-months.html", months)), buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := book1BackPageLast(out); err != nil {
			t.Fatalf("at %d months: %v", months, err)
		}
	}
}

func book1BackPageLast(document string) error {
	root, err := html.Parse(strings.NewReader(document))
	if err != nil {
		return err
	}
	var last, back *html.Node
	count := 0
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "section" {
			last = n
			for _, attr := range n.Attr {
				if attr.Key == "data-navigation-fixed" && attr.Val == "B1-END-01" {
					back = n
					count++
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	if count != 1 || back != last || !compactClass(back, "backcover-page") || !strings.Contains(compactNodeText(back), "About this copy") {
		return fmt.Errorf("Book 1 must end with exactly one B1-END-01 back page")
	}
	return nil
}

func TestBook1BackPageOracle(t *testing.T) {
	back := `<section class="backcover-page" data-navigation-fixed="B1-END-01">About this copy</section>`
	for _, tc := range []struct {
		name, document string
		valid          bool
	}{
		{"contents-repeat", "<section>About this copy</section>" + back, true},
		{"missing", "<section>About this copy</section>", false},
		{"misordered", back + "<section>Later content</section>", false},
		{"duplicate", back + back, false},
		{"missing-title", strings.ReplaceAll(back, "About this copy", ""), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := book1BackPageLast(tc.document); (err == nil) != tc.valid {
				t.Fatalf("back-page oracle: %v", err)
			}
		})
	}
}

// TestOnlyTheZScoreBlockIsUnmapped is the assertion conservation accounting cannot make.
//
// "Rendered plus reported equals total" held at seven-plus-twenty-five exactly as well as it
// holds at twenty-nine-plus-three, which is how this book shipped nearly empty with a green
// suite: twenty-four blocks reported "no template mapping" while the provider's content for
// them sat in four tables nothing queried. Counting cannot tell those two states apart. This
// names which block may be missing, and B1-004 is the only answer.
//
// B1-004 is growth trend interpretation. Its declared input is a z-score/percentile engine,
// which means computing against the WHO reference tables this project does not carry, and a
// trend stated without them is a clinical finding with no source. If it ever appears in a
// book, that happened here and not in a clinic.
func TestOnlyTheZScoreBlockIsUnmapped(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	// Fifty-one months: inside the declared age range of every block except the adolescent
	// one, and the prototype's own child.
	_, omissions, err := AssembleBook1(ctx, pool, storedProfileAged(51), time.Now())
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}

	var unmapped []string
	for _, o := range omissions {
		if strings.Contains(o, "no template mapping") {
			unmapped = append(unmapped, o)
		}
	}
	if len(unmapped) != 1 {
		t.Fatalf("want exactly one unmapped block, got %d:\n  %s",
			len(unmapped), strings.Join(unmapped, "\n  "))
	}
	if !strings.Contains(unmapped[0], "B1-004") {
		t.Errorf("the unmapped block is not B1-004: %s", unmapped[0])
	}
}

// TestBookOneIsNotThin holds the floor this whole change exists to raise.
//
// A count, and a weak assertion on its own -- twenty-five sections carrying one row each
// would pass it. It is paired with TestRenderedSectionsAreNotEmpty, which holds every one of
// those sections to carrying something, and with reading the printed pages, which is the only
// check that sees a page whose content is present, correct and useless.
func TestBookOneIsNotThin(t *testing.T) {
	pool := testPool(t)
	b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(51), time.Now())
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if len(b.Sections) < 25 {
		t.Errorf("a four-year-old's Book 1 has %d sections; the provider supplies content "+
			"for at least 25 at this age", len(b.Sections))
	}
}

// TestTheFourFeedingBlocksDoNotPrintTheSamePage: B1-005 to B1-008 share one template, and the
// first version of that template ignored which block it was rendering -- so a book carried the
// same twenty-row feeding table four times in a row. Every row was the provider's own text and
// every test passed; it still read as padding, which is what a reader calls filler regardless
// of where the sentences came from.
func TestTheFourFeedingBlocksDoNotPrintTheSamePage(t *testing.T) {
	pool := testPool(t)
	// Thirty months, not the prototype's four-year-old: B1-008 declares 6-36 months, so at
	// fifty-one it is correctly age-excluded and only three of the four render.
	b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(30), time.Now())
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}

	facets := map[string]string{}
	for _, sec := range b.Sections {
		if sec.TemplateID != "B1-STAGE-01" {
			continue
		}
		if sec.Stage == nil || sec.Stage.Facet == "" {
			t.Fatalf("%s renders B1-STAGE-01 with no facet, so it prints the whole stage "+
				"table like its three neighbours", sec.BlockID)
		}
		if other, dup := facets[sec.Stage.Facet]; dup {
			t.Errorf("%s and %s both render the %q facet", other, sec.BlockID, sec.Stage.Facet)
		}
		facets[sec.Stage.Facet] = sec.BlockID
	}
	if len(facets) != 4 {
		t.Errorf("want four distinct feeding facets, got %d: %v", len(facets), facets)
	}
}

// TestTheTwoMilestoneBlocksDoNotPrintTheSamePage is the same defect on the other shared
// template. B1-011 (surveillance, 0-72 months) and B1-014 (detailed comparison, 0-216) both
// map to B1-DEV-01 and both called milestoneRows, so one book printed the identical
// forty-row table twice.
func TestTheTwoMilestoneBlocksDoNotPrintTheSamePage(t *testing.T) {
	pool := testPool(t)
	b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(51), time.Now())
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}

	var surveillance, detailed []Row
	for _, sec := range b.Sections {
		switch sec.BlockID {
		case "B1-011":
			surveillance = sec.Rows
		case "B1-014":
			detailed = sec.Rows
		}
	}
	if len(surveillance) == 0 || len(detailed) == 0 {
		t.Fatalf("want both milestone blocks rendered, got B1-011=%d rows B1-014=%d rows",
			len(surveillance), len(detailed))
	}
	if len(surveillance) >= len(detailed) {
		t.Errorf("B1-011 (current checkpoint) has %d rows and B1-014 (every checkpoint to "+
			"date) has %d. Surveillance is the checkpoint the child is at, not the whole "+
			"history, so it must be the shorter of the two.", len(surveillance), len(detailed))
	}
}

// TestBook1SectionsFlowRatherThanTakingASheetEach.
//
// Book 1 broke before every one of its thirty-one blocks, so a block holding three writing lines
// took a whole sheet. Breaking once per provider part was tried next and measured better; letting
// the sections flow and breaking only for the four full-page forms measured better again. The
// three counts are in markSheetStarts.
func TestBook1SectionsFlowRatherThanTakingASheetEach(t *testing.T) {
	pool := testPool(t)
	b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(53), time.Now())
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	if len(b.Sections) < 10 {
		t.Fatalf("only %d sections rendered; this guard would prove little", len(b.Sections))
	}

	starts := 0
	for _, s := range b.Sections {
		if s.StartsPart {
			starts++
		}
	}
	// One for the first section, plus one per full-page form, and nothing else.
	want := 1
	for _, s := range b.Sections[1:] {
		if MustStartASheet(s.BlockID) {
			want++
		}
	}
	if starts != want {
		t.Errorf("%d of %d sections start a sheet, want %d (the first, plus the full-page forms)",
			starts, len(b.Sections), want)
	}
	if !b.Sections[0].StartsPart {
		t.Error("the first section must start a sheet; the contents page precedes it")
	}
}

// TestFullPageFormsStillStartASheet holds the four exceptions in pagepolicy.go. Each is a form a
// parent fills in over weeks, where a break landing mid-form costs the column headings on one of
// the two halves.
func TestFullPageFormsStillStartASheet(t *testing.T) {
	pool := testPool(t)
	b, _, err := AssembleBook1(context.Background(), pool, storedProfileAged(53), time.Now())
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}
	found := 0
	for _, s := range b.Sections {
		if !MustStartASheet(s.BlockID) {
			continue
		}
		found++
		if !s.StartsPart {
			t.Errorf("%s is a declared full-page form and must start a sheet", s.BlockID)
		}
	}
	if found == 0 {
		t.Fatal("no declared full-page form rendered; the guard proved nothing")
	}
}

// A section that is neither the first nor a full-page form never forces a break, whatever part it
// sits in. A unit test, because it is a statement about the rule rather than about one child.
func TestOnlyTheFirstSectionAndFullPageFormsBreak(t *testing.T) {
	sections := []Section{
		{BlockID: "B1-002", Part: "A"},
		{BlockID: "B1-003", Part: "B"},
		{BlockID: "B1-019", Part: "L"}, // a declared full-page form
		{BlockID: "B1-021", Part: "N"},
	}
	markSheetStarts(sections)
	for i, want := range []bool{true, false, true, false} {
		if sections[i].StartsPart != want {
			t.Errorf("section %d (%s): StartsPart = %v, want %v",
				i, sections[i].BlockID, sections[i].StartsPart, want)
		}
	}
}

// alwaysWillingDoctorDrafter drafts a doctor-approach note for any block it's asked about --
// the "willing fake" the gate tests below need, so a missing note proves the gate stopped the
// call rather than proving the fake declined to answer.
type alwaysWillingDoctorDrafter struct{ fakeDrafter }

func (alwaysWillingDoctorDrafter) DraftDoctorApproachNote(_ context.Context, req aidraft.DoctorApproachRequest) (aidraft.DraftedText, error) {
	return aidraft.DraftedText{
		Text:             "Mention this at your next visit if you have questions.",
		Source:           "gemini",
		Model:            "test-model",
		GeneratedAt:      time.Now(),
		GroundedOnRuleID: req.EvidenceSourceID,
	}, nil
}

// Every block doctorApproachEligible names must actually carry a note once a willing drafter is
// wired in -- proving the eligibility list isn't just documentation nobody wires up.
func TestDoctorApproachNoteFillsTheGenuineGapBlocks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	b, _, err := AssembleBook1(ctx, pool, storedProfileAged(51), time.Now(),
		WithDrafter(alwaysWillingDoctorDrafter{}))
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}

	found := map[string]bool{}
	for _, s := range b.Sections {
		if s.DoctorApproachNote != nil {
			found[s.BlockID] = true
			if s.DoctorApproachNote.Text == "" {
				t.Errorf("%s: DoctorApproachNote set with an empty Text", s.BlockID)
			}
		}
	}
	for blockID := range doctorApproachEligible {
		if !found[blockID] {
			// Age-eligibility can drop a block for a 51-month-old the same way any other
			// block can be age-excluded; only fail on a block that actually rendered.
			rendered := false
			for _, s := range b.Sections {
				if s.BlockID == blockID {
					rendered = true
				}
			}
			if rendered {
				t.Errorf("%s is in doctorApproachEligible and rendered, but carries no "+
					"DoctorApproachNote under a willing drafter", blockID)
			}
		}
	}
}

// The five ai_can_draft = 'N' blocks must never carry a drafted note, even under a drafter
// that would happily draft one for every block asked -- the same "prove the gate stops the
// call" pattern TestInventedRecipeFallbackNeverRunsBelowMinAge already uses. A missing note
// here proves the code-level gate in book1.go stopped the call; TestAICanDraftGateIsPinned
// (internal/db) separately pins that the underlying data still names exactly these five.
func TestDoctorApproachNoteNeverReachesGatedBlocks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	rows, err := pool.Query(ctx,
		`SELECT block_id FROM book1_content_block WHERE ai_can_draft = 'N' ORDER BY block_id`)
	if err != nil {
		t.Fatalf("query gated blocks: %v", err)
	}
	var gated []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan gated block: %v", err)
		}
		gated = append(gated, id)
	}
	rows.Close()
	if len(gated) == 0 {
		t.Fatal("no ai_can_draft = 'N' blocks found; the gate cannot be exercised")
	}

	b, _, err := AssembleBook1(ctx, pool, storedProfileAged(51), time.Now(),
		WithDrafter(alwaysWillingDoctorDrafter{}))
	if err != nil {
		t.Fatalf("AssembleBook1: %v", err)
	}

	for _, s := range b.Sections {
		for _, g := range gated {
			if s.BlockID == g && s.DoctorApproachNote != nil {
				t.Errorf("%s has ai_can_draft = 'N' and must never carry a DoctorApproachNote, "+
					"even under a drafter willing to supply one", g)
			}
		}
	}
}

// A chapter filled with out-of-band recipes says so in the omissions, and nowhere else.
//
// Two things are pinned together here because they are two halves of one decision. The
// printed page carries no age label, by decision: a recipe book that annotates its own
// recipes as not-quite-right is the hedging this project stopped printing on 2026-08-25.
// The signing doctor still has to be able to see it, so it goes to book2_omissions, which is
// an operator surface and reaches no family.
//
// Without this the 2026-09-05 age change is a silent regression: a chapter short of in-band
// candidates used to fall through to topUpInvented and report a shortfall, and now fills
// with real out-of-band recipes and reports nothing at all.
//
// The profile is narrow on purpose. A plain three-year-old used to trigger this -- 17 in-band
// Breakfast recipes against a 25 target -- and no longer does, because migration 0039's union
// brought the AI corpus into the pool and 2-5y Breakfast now has 27 in-band candidates. That
// is the union working, and TestTheUnionRemovesTheOrdinaryOutOfBandFill below pins it. This
// test still needs a chapter that genuinely runs short, so it declares vegan plus three
// confirmed allergens: measured at three out-of-band chapters, where vegan alone is at zero.
func TestAnOutOfBandChapterIsReportedToTheOperatorAndNotToTheReader(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	asOf := time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)

	s := profile.Stored{
		ChildID:     "BOOK-TEST-AGEBAND",
		DisplayName: "Age Band Child",
		DateOfBirth: asOf.AddDate(-3, 0, 0),
		Vegan:       true,
		Allergens: []profile.DeclaredAllergen{
			{Group: "Peanut", Status: "confirmed"},
			{Group: "Milk", Status: "confirmed"},
			{Group: "Wheat", Status: "confirmed"},
		},
	}

	b2, omissions, err := AssembleBook2(ctx, pool, s, asOf)
	if err != nil {
		t.Fatalf("AssembleBook2: %v", err)
	}

	var reported bool
	for _, o := range omissions {
		if strings.Contains(o, "outside this child's age band") {
			reported = true
		}
	}
	if !reported {
		t.Fatalf("no chapter reported an out-of-band fill; omissions were %v", omissions)
	}

	// This source selection includes an unresolved provider title, which blocks release.
	var buf bytes.Buffer
	if err := RenderHTML(&buf, Kind2, b2.Metadata, b2); err == nil ||
		!strings.Contains(err.Error(), `MG-R-00186/title: unresolved code "#186"`) || buf.Len() != 0 {
		t.Fatalf("unresolved source title must block the whole parent document: %v", err)
	}
	// Inspect template fidelity separately, without treating this private render as accepted.
	if err := renderBookHTML(&buf, Kind2, b2.Metadata, b2); err != nil {
		t.Fatalf("internal template: %v", err)
	}
	for _, phrase := range []string{"outside this child's age band", "age band", "13-18 years"} {
		if strings.Contains(buf.String(), phrase) {
			t.Errorf("%q printed in the recipe book; the age partition is an operator signal, "+
				"not something a family's book comments on", phrase)
		}
	}
}
