package engine

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
)

func TestFinalSourceSuspectedAllergens(t *testing.T) {
	pool := casePool(t)
	ctx := context.Background()
	prior, err := casesource.AllergenEvidenceCounts(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for code, evidence := range prior {
		if evidence.Matches != 0 {
			t.Fatalf("older source counted as current accepted policy: %s %+v", code, evidence)
		}
	}
	baseline, err := os.ReadFile("../../data/case-source/3ae4477c943f672c4912ae532c1096dfc7da351d9aea9414bf03e523799797e2.zip")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../data/case-source/" + casesource.FinalArchiveSHA256 + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := casesource.ImportIntake(ctx, pool, data, baseline); err != nil {
		t.Fatal(err)
	}
	if _, err := casesource.Activate(ctx, pool, casesource.FinalArchiveSHA256); err != nil {
		t.Fatal(err)
	}
	coverage, err := casesource.AllergenEvidenceCounts(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"ALG-MUSTARD", "ALG-SHELLFISH"} {
		if coverage[code].Matches == 0 || coverage[code].CurrentRecipes < coverage[code].Matches {
			t.Fatalf("missing current case-policy association for %s: %+v", code, coverage[code])
		}
	}
	if coverage["ALG-SULPHITE"].Matches != 0 {
		t.Fatal("invented sulphite association", coverage["ALG-SULPHITE"])
	}
	gaps, err := AllergenScreeningGaps(ctx, pool, []string{"Mustard", "Crustacean/Mollusc"})
	if err != nil || len(gaps) != 1 || gaps[0] != "Crustacean/Mollusc" {
		t.Fatalf("case association must not close provider recipe gap: %v %v", gaps, err)
	}
	for _, test := range []struct{ group, code, rawTag string }{
		{"Mustard", "ALG-MUSTARD", "Mustard"},
		{"Crustacean/Mollusc", "ALG-SHELLFISH", "Shellfish"},
	} {
		t.Run(test.group, func(t *testing.T) {
			var id string
			err := pool.QueryRow(ctx, `SELECT r.candidate_id FROM case_source_active_recipe r
			 JOIN case_source_recipe_policy p USING(candidate_id)
			 WHERE p.policy->'allergen_codes' ? $1 AND r.fields->>'Allergen_Tags' NOT ILIKE '%' || $2 || '%'
			 ORDER BY r.case_number=12 DESC,r.recipe_id LIMIT 1`, test.code, test.rawTag).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			recipes, err := casesource.Recipes(ctx, pool, []string{id})
			if err != nil || len(recipes) != 1 {
				t.Fatal(err)
			}
			r := recipes[0]
			age, err := strconv.Atoi(r.Fields["Min_Age_Months"])
			if err != nil {
				t.Fatal(err)
			}
			if test.group == "Mustard" && len(casesource.Assess(r, casesource.Input{AgeMonths: age})) != 0 {
				t.Fatal("mustard positive must be eligible", r.Citation)
			}
			confirmed := false
			for _, gap := range casesource.Assess(r, casesource.Input{AgeMonths: age, AllergenCodes: []string{test.code}}) {
				confirmed = confirmed || gap.Code == "allergen_excluded"
			}
			if !confirmed {
				t.Fatal("confirmed source association lost", r.Citation)
			}
			input := []models.RankedRecipe{{RecipeID: id, RankedScore: 1, AgeInBand: true}, {RecipeID: "unknown-control", RankedScore: 1, AgeInBand: true}}
			for _, groups := range [][]string{nil, {test.group}, {test.group, test.group}} {
				out, step, err := applySuspectedAllergenRank(ctx, pool, models.ChildProfile{AgeMonths: age, SuspectedAllergens: groups}, input)
				if err != nil || len(out) != len(input) || step.CandidatesIn != step.CandidatesOut {
					t.Fatal("suspected association excluded candidates", err, step)
				}
				if len(groups) > 0 && (!strings.HasPrefix(step.Note, "1 of 2 candidates carry a suspected allergen association") || strings.Contains(step.Note, "demoted nothing")) {
					t.Fatal("suspected note contradicts derived match", step.Note)
				}
				want := 1.0
				if len(groups) > 0 {
					want -= 0.15
				}
				for _, v := range out {
					expected := 1.0
					if v.RecipeID == id {
						expected = want
					}
					if v.RankedScore != expected {
						t.Errorf("%s suspected %v score=%v want=%v", v.RecipeID, groups, v.RankedScore, expected)
					}
				}
			}
			t.Logf("FINAL_SUSPECTED_CONTROL recipe=%s group=%s raw=%q", r.Citation.RecipeID, test.group, r.Fields["Allergen_Tags"])
		})
	}
}

func TestApplyMealFilterDegradesOnEmptyResult(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 8})
	ranked, _, err := rankByTarget(ctx, pool, "NT01", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	out, step, err := applyMealFilter(ctx, pool, models.ChildProfile{MealType: "Recovery Meal"}, ranked)
	if err != nil {
		t.Fatalf("applyMealFilter: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("meal filter must degrade to the unfiltered ranking rather than return zero rows (step 6 is demoted, per CLAUDE.md)")
	}
	if step.Note == "" {
		t.Fatal("a degraded step must say so in its note")
	}
}

func TestCapToTargetUsesProviderRecipeCount(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	ranked, _, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	out, step, err := capToTarget(ctx, pool, models.ChildProfile{MealType: "Lunch"}, ranked)
	if err != nil {
		t.Fatalf("capToTarget: %v", err)
	}
	if len(out) > 25 {
		t.Fatalf("meal_category_target.default_target_recipes for Lunch is 25 (provider value), got %d", len(out))
	}
	if step.CandidatesOut != len(out) {
		t.Fatalf("step accounting mismatch: %d vs %d", step.CandidatesOut, len(out))
	}

	// Prove the value was genuinely read from the database, not silently defaulted:
	// confirm it matches the live column exactly, and that the input pool was large
	// enough that a broken read (falling through to some other value) would show up.
	var providedText string
	if err := pool.QueryRow(ctx, `SELECT default_target_recipes FROM meal_category_target WHERE meal_category = $1`, "Lunch").Scan(&providedText); err != nil {
		t.Fatalf("reading meal_category_target directly: %v", err)
	}
	provided, err := strconv.Atoi(providedText)
	if err != nil {
		t.Fatalf("meal_category_target.default_target_recipes not numeric: %q", providedText)
	}
	if len(ranked) <= provided {
		t.Skip("candidate pool not larger than the provider target; cannot distinguish a genuine live read from a coincidental match")
	}
	if len(out) != provided {
		t.Fatalf("capToTarget must return exactly meal_category_target.default_target_recipes (%d) when the pool is larger, got %d", provided, len(out))
	}
}

func TestDedupeNearDuplicatesDemotesSharedCoreIngredients(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	ranked, _, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	out, step, err := dedupeNearDuplicates(ctx, pool, ranked)
	if err != nil {
		t.Fatalf("dedupeNearDuplicates: %v", err)
	}
	if len(out) != len(ranked) {
		t.Fatalf("dedupe re-ranks, it does not remove recipes: in=%d out=%d", len(ranked), len(out))
	}
	if step.CandidatesIn != step.CandidatesOut {
		t.Fatalf("dedupe step must report equal in/out: %+v", step)
	}

	// Prove real work happened, not a no-op pass-through: the note must report at
	// least one demotion, and the resulting order must differ from the input order
	// somewhere (a genuine demotion always moves at least one recipe).
	if strings.Contains(step.Note, "0 recipe(s) demoted") {
		t.Fatalf("expected at least one demotion on this dataset, got note: %q", step.Note)
	}
	reordered := false
	for i := range out {
		if out[i].RecipeID != ranked[i].RecipeID {
			reordered = true
			break
		}
	}
	if !reordered {
		t.Fatal("dedupe produced identical order to the input; expected at least one recipe to move after a demotion")
	}
}

// TestIsRiceBased pins the real, hand-verified rice-grain vocabulary riceIngredientIDs uses,
// including the one deliberate exclusion: ING0274 "Rice bean" is a pulse, an
// ILIKE '%rice%' false positive on the name, not an actual rice grain.
func TestIsRiceBased(t *testing.T) {
	for _, c := range []struct {
		name string
		set  map[string]bool
		want bool
	}{
		{"real rice grain", map[string]bool{"ING0009": true}, true},
		{"rice bean explicitly excluded", map[string]bool{"ING0274": true}, false},
		{"no rice", map[string]bool{"ING0500": true}, false},
		{"empty set", map[string]bool{}, false},
		{"rice grain among several ingredients", map[string]bool{"ING0500": true, "ING0362": true}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := isRiceBased(c.set); got != c.want {
				t.Fatalf("isRiceBased(%v) = %v, want %v", c.set, got, c.want)
			}
		})
	}
}

// TestDedupeThresholdOnlyLoosensForRiceVsRice pins the one condition under which the lenient
// 0.8 bar applies: both recipes in the compared pair must be rice-based. Every other
// combination -- including a rice recipe compared against a non-rice one -- stays at the
// general 0.6 threshold, unaffected.
func TestDedupeThresholdOnlyLoosensForRiceVsRice(t *testing.T) {
	for _, c := range []struct {
		aRice, bRice bool
		want         float64
	}{
		{true, true, DuplicateJaccardThresholdRiceVsRice},
		{true, false, DuplicateJaccardThreshold},
		{false, true, DuplicateJaccardThreshold},
		{false, false, DuplicateJaccardThreshold},
	} {
		if got := dedupeThreshold(c.aRice, c.bRice); got != c.want {
			t.Fatalf("dedupeThreshold(%v, %v) = %v, want %v", c.aRice, c.bRice, got, c.want)
		}
	}
}

// TestDedupeNearDuplicatesLeniencyIsRiceOnly pins the live-data behavior against two real
// corpus pairs, found by querying recipe_ingredient_mapping directly rather than fabricated:
// MG-R-00068/MG-R-00864 are both rice-based with a real measured Jaccard of 0.75 -- under the
// old flat 0.6 threshold this pair would have been demoted; under the new rice-vs-rice bar of
// 0.8 it must not be. MG-R-00053/MG-R-00544 are both non-rice with a real measured Jaccard of
// 1.0 (identical ingredient sets) -- this pair must still be demoted exactly as before, proving
// the leniency never reaches a non-rice pair.
func TestDedupeNearDuplicatesLeniencyIsRiceOnly(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	recipes := []models.RankedRecipe{
		{RecipeID: "MG-R-00068", RankedScore: 0.90},
		{RecipeID: "MG-R-00864", RankedScore: 0.80}, // rice-vs-rice, jaccard 0.75: must NOT be demoted
		{RecipeID: "MG-R-00053", RankedScore: 0.70},
		{RecipeID: "MG-R-00544", RankedScore: 0.60}, // non-rice, jaccard 1.0: must still be demoted
	}

	out, _, err := dedupeNearDuplicates(ctx, pool, recipes)
	if err != nil {
		t.Fatalf("dedupeNearDuplicates: %v", err)
	}

	scoreByID := make(map[string]float64, len(out))
	for _, r := range out {
		scoreByID[r.RecipeID] = r.RankedScore
	}

	if scoreByID["MG-R-00864"] != 0.80 {
		t.Fatalf("MG-R-00864 (rice-vs-rice, jaccard 0.75) score = %v, want unchanged 0.80 -- "+
			"the rice-vs-rice leniency must stop this pair from being demoted",
			scoreByID["MG-R-00864"])
	}
	wantDemoted := 0.60 - 0.02
	if scoreByID["MG-R-00544"] != wantDemoted {
		t.Fatalf("MG-R-00544 (non-rice, jaccard 1.0) score = %v, want %v -- "+
			"a non-rice near-duplicate pair must still be demoted exactly as before",
			scoreByID["MG-R-00544"], wantDemoted)
	}
}

func TestApplySuspectedAllergenRankDemotesButNeverRemoves(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, err := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	if err != nil {
		t.Fatalf("inBandIDs: %v", err)
	}
	ranked, _, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}

	p := models.ChildProfile{AgeMonths: 36, SuspectedAllergens: []string{"Peanut"}}
	out, step, err := applySuspectedAllergenRank(ctx, pool, p, ranked)
	if err != nil {
		t.Fatalf("applySuspectedAllergenRank: %v", err)
	}

	// AS-002 marks suspected allergy hard_block = N. Unnecessary elimination is itself a
	// recognised cause of faltering growth, so this must never behave like step 2.
	if len(out) != len(ranked) {
		t.Fatalf("a suspected allergen must not remove recipes: in=%d out=%d", len(ranked), len(out))
	}
	if step.CandidatesIn != step.CandidatesOut {
		t.Fatalf("suspected-allergen step must report equal in/out: %+v", step)
	}
	if step.Note == "" {
		t.Fatal("the step must say how many recipes it demoted and that it excluded none")
	}

	// Peanut-tagged recipes must be denser in the bottom half than the top half.
	half := len(out) / 2
	if half < 4 {
		t.Skip("candidate pool too small to measure")
	}
	tagged := taggedRecipeIDs(t, pool, "Peanut")
	var top, bottom int
	for i, r := range out {
		if !tagged[r.RecipeID] {
			continue
		}
		if i < half {
			top++
		} else {
			bottom++
		}
	}
	if top+bottom == 0 {
		t.Fatal("no peanut-tagged recipes in the pool; the fixture assumption is wrong")
	}
	if bottom <= top {
		t.Fatalf("suspected allergen not demoted: %d tagged in the top half, %d in the bottom", top, bottom)
	}
}

// TestApplySuspectedAllergenRankDemotesGroundnutOilForSuspectedPeanut is the ranker-path
// counterpart to TestAllergyFilterExcludesGroundnutOilRecipeForPeanut: unscreenedGroups is
// shared between the hard filter and this ranker specifically so the two never disagree, and
// this pins that a suspected (not confirmed) Peanut allergy demotes MG-R-00285 (Groundnut
// oil) via ingredient_allergen_override, the same way the hard filter excludes it for a
// confirmed one.
func TestApplySuspectedAllergenRankDemotesGroundnutOilForSuspectedPeanut(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	ranked := []models.RankedRecipe{
		{RecipeID: "MG-R-00285", RankedScore: 1.0},
	}
	out, _, err := applySuspectedAllergenRank(ctx, pool, models.ChildProfile{SuspectedAllergens: []string{"Peanut"}}, ranked)
	if err != nil {
		t.Fatalf("applySuspectedAllergenRank: %v", err)
	}
	if out[0].RankedScore >= ranked[0].RankedScore {
		t.Fatalf("MG-R-00285 uses Groundnut oil, a documented peanut derivative -- a suspected Peanut allergy must demote it, got score %v (was %v)",
			out[0].RankedScore, ranked[0].RankedScore)
	}
}

func taggedRecipeIDs(t *testing.T, pool *pgxpool.Pool, group string) map[string]bool {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT r.recipe_id FROM recipe_master r
		JOIN allergen_tag_vocabulary v ON v.allergen_group = $1 AND v.corpus_tag IS NOT NULL
		WHERE r.allergen_tags ILIKE '%' || v.corpus_tag || '%'`, group)
	if err != nil {
		t.Fatalf("tagged lookup: %v", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("tagged scan: %v", err)
		}
		out[id] = true
	}
	return out
}

func TestApplySuspectedAllergenRankIsANoOpWhenNoneDeclared(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	ranked, _, _ := rankByTarget(ctx, pool, "NT00", ids)

	out, step, err := applySuspectedAllergenRank(ctx, pool, models.ChildProfile{AgeMonths: 36}, ranked)
	if err != nil {
		t.Fatalf("applySuspectedAllergenRank: %v", err)
	}
	if len(out) != len(ranked) || step.CandidatesIn != step.CandidatesOut {
		t.Fatalf("no suspected allergens must be a pure no-op: %+v", step)
	}
}

func TestApplyDietRankLiftsTheDeclaredPracticeWithoutReSorting(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, err := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	if err != nil {
		t.Fatalf("inBandIDs: %v", err)
	}
	ranked, _, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	// applyAgeRank first, exactly as pipeline.go runs it (step 5 rank, then step 1's ranker
	// half, then step 4's). It is what establishes the age and source partitions, and every
	// later ranker sorts through them. Feeding rankByTarget's output straight to a later
	// ranker would test a state the pipeline never produces: source-mixed, unpartitioned, so
	// the first sortWithinPartitions call legitimately reorders it.
	ranked, _, err = applyAgeRank(ctx, pool, models.ChildProfile{AgeMonths: 36}, ranked)
	if err != nil {
		t.Fatalf("applyAgeRank: %v", err)
	}

	posBefore := make(map[string]int, len(ranked))
	for i, r := range ranked {
		posBefore[r.RecipeID] = i
	}

	out, step, err := applyDietRank(ctx, pool,
		models.ChildProfile{AgeMonths: 36, DietType: "Non-vegetarian"}, ranked)
	if err != nil {
		t.Fatalf("applyDietRank: %v", err)
	}
	if len(out) != len(ranked) {
		t.Fatalf("a ranker reorders, it never removes: in=%d out=%d", len(ranked), len(out))
	}
	if step.CandidatesIn != step.CandidatesOut {
		t.Fatalf("diet ranker must report equal in/out: %+v", step)
	}

	// The declared practice must rise. Mean position rather than top-quarter density,
	// because a boost small enough to stay inside the nutrition ordering cannot lift a
	// low-scoring minority into the top quarter -- and a boost that could would be
	// outranking nutrition, which the magnitude budget exists to prevent.
	var sumBefore, sumAfter, n int
	for i, r := range out {
		if r.MealType == "" {
			t.Fatalf("row %d has no meal_type; the ranker must not fabricate rows", i)
		}
		if r.DietType != "Non-vegetarian" {
			continue
		}
		sumBefore += posBefore[r.RecipeID]
		sumAfter += i
		n++
	}
	if n == 0 {
		t.Fatal("no non-vegetarian recipes in the 36-month pool; the fixture assumption is wrong")
	}
	if sumAfter >= sumBefore {
		t.Fatalf("declared practice did not rise: mean position %.2f -> %.2f over %d recipes",
			float64(sumBefore)/float64(n), float64(sumAfter)/float64(n), n)
	}

	// ...and it must be a nudge, not a re-sort. The boost is uniform within a diet_type,
	// so relative order inside each class must be untouched. This is the property that
	// distinguishes adding a constant from sorting on a new key.
	lastPos := map[string]int{}
	for _, r := range out {
		if p, ok := lastPos[r.DietType]; ok && posBefore[r.RecipeID] < p {
			t.Fatalf("relative order inside diet_type %q changed; a uniform boost must not "+
				"reorder within a class", r.DietType)
		}
		lastPos[r.DietType] = posBefore[r.RecipeID]
	}
}

func TestApplyDietRankLeavesAVegetarianProfileUntouched(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	ranked, _, err := rankByTarget(ctx, pool, "NT00", ids)
	if err != nil {
		t.Fatalf("rankByTarget: %v", err)
	}
	// applyAgeRank first, exactly as pipeline.go runs it (step 5 rank, then step 1's ranker
	// half, then step 4's). It is what establishes the age and source partitions, and every
	// later ranker sorts through them. Feeding rankByTarget's output straight to a later
	// ranker would test a state the pipeline never produces: source-mixed, unpartitioned, so
	// the first sortWithinPartitions call legitimately reorders it.
	ranked, _, err = applyAgeRank(ctx, pool, models.ChildProfile{AgeMonths: 36}, ranked)
	if err != nil {
		t.Fatalf("applyAgeRank: %v", err)
	}
	// A vegetarian declaration permits only Vegetarian recipes, so step 4 has already
	// narrowed the pool to rows that all match. Boosting every row equally changes no
	// ordering, and the step must say so rather than claim work it did not do.
	vegOnly := make([]models.RankedRecipe, 0, len(ranked))
	for _, r := range ranked {
		if r.DietType == "Vegetarian" {
			vegOnly = append(vegOnly, r)
		}
	}
	out, step, err := applyDietRank(ctx, pool,
		models.ChildProfile{AgeMonths: 36, DietType: "Vegetarian"}, vegOnly)
	if err != nil {
		t.Fatalf("applyDietRank: %v", err)
	}
	for i := range out {
		if out[i].RecipeID != vegOnly[i].RecipeID {
			t.Fatalf("ordering changed at index %d when every candidate matches the declared practice", i)
		}
	}
	if step.Note == "" {
		t.Fatal("a step that changed no ordering must say why")
	}
}

func TestApplyDietRankIsANoOpWithNoDeclaredPractice(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ids, _ := inBandIDs(ctx, pool, models.ChildProfile{AgeMonths: 36})
	ranked, _, _ := rankByTarget(ctx, pool, "NT00", ids)

	out, step, err := applyDietRank(ctx, pool, models.ChildProfile{AgeMonths: 36}, ranked)
	if err != nil {
		t.Fatalf("applyDietRank: %v", err)
	}
	if len(out) != len(ranked) || step.CandidatesIn != step.CandidatesOut {
		t.Fatalf("no declared practice must be a pure no-op: %+v", step)
	}
}

// Every in-band recipe sorts above every out-of-band one, all the way through the pipeline
// and not merely immediately after applyAgeRank. This is the guard that catches a later
// ranker sorting by score across the partition instead of within it: without
// sortWithinAgeBand, a matching region or a liked ingredient is enough to lift a teenage
// recipe above an infant's purees, because recipe_target_score normalises within a band and
// the two scores were never comparable.
func TestAgeAppropriateRecipesSortAboveEveryOutOfBandOne(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	// A region preference is set deliberately: applyCultureRank adds a flat 0.05 boost, and
	// an unguarded score sort there is exactly how the partition would break.
	p := models.ChildProfile{AgeMonths: 7, RegionCulture: "South India"}
	res, err := Run(ctx, pool, p)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Recipes) == 0 {
		t.Fatal("empty result list")
	}

	seenOutOfBand := false
	for i, r := range res.Recipes {
		if !r.AgeInBand {
			seenOutOfBand = true
			continue
		}
		if seenOutOfBand {
			t.Fatalf("recipe %d (%s) is in this child's age band but sits below an out-of-band recipe",
				i, r.RecipeID)
		}
	}
}

// Age removes nothing. Asked for the whole corpus, the pipeline returns the whole corpus.
func TestAgeNeverRemovesARecipe(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM recipe_master`).Scan(&total); err != nil {
		t.Fatalf("count: %v", err)
	}

	// Limit 0 would take the category default, so ask for everything explicitly. No diet,
	// no allergens: the two hard filters that legitimately still remove recipes stay no-ops
	// here, leaving age as the only thing that could have cut the list.
	res, err := Run(ctx, pool, models.ChildProfile{AgeMonths: 7, Limit: total})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Recipes) != total {
		t.Fatalf("age must not remove a recipe: got %d of %d", len(res.Recipes), total)
	}
}

// A seven-month-old's list still opens with recipes actually meant for a seven-month-old.
// Removing the hard filter is only safe because this holds.
func TestAnInfantsListOpensWithInfantRecipes(t *testing.T) {
	pool := testPool(t)
	res, err := Run(context.Background(), pool, models.ChildProfile{AgeMonths: 7})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Recipes) == 0 {
		t.Fatal("empty result list")
	}
	if !res.Recipes[0].AgeInBand {
		t.Fatalf("the top recipe (%s, %s) is not in this child's age band",
			res.Recipes[0].RecipeID, res.Recipes[0].AgeGroup)
	}
}
