package models

// StepResult records what one engine step did to the candidate pool, so the "why this
// result" panel can show every step rather than just the final list.
type StepResult struct {
	Execution string `json:"execution,omitempty"`
	Step      int    `json:"step"`
	Name      string `json:"name"`
	// Kind is one of "hard_filter", "ranker", "target" or "record".
	//
	// "record" is a step that neither filters nor reorders: it looks a provider row up and
	// reports what it says, which is what the special-care and clinical-rule steps do now
	// that neither stops generation. It replaced "escalation", which had exactly one
	// producer -- the clinical escalation block -- and was removed with it on 2026-09-05.
	Kind          string            `json:"kind"`
	CandidatesIn  int               `json:"candidates_in"`
	CandidatesOut int               `json:"candidates_out"`
	Note          string            `json:"note,omitempty"`
	Excluded      []ExclusionReason `json:"excluded,omitempty"`
}

// ExclusionReason names one recipe a step removed and why, capped by the caller (Task 7)
// so a step that removes hundreds of recipes doesn't bloat the response -- the count in
// StepResult is always exact even when Excluded is truncated.
type ExclusionReason struct {
	RecipeID   string `json:"recipe_id"`
	RecipeName string `json:"recipe_name"`
	Reason     string `json:"reason"`
}

// RankedRecipe is one row of the final ordered result.
type RankedRecipe struct {
	RecipeID      string `json:"recipe_id"`
	RecipeName    string `json:"recipe_name"`
	RegionCulture string `json:"region_culture"`
	MealType      string `json:"meal_type"`
	DietType      string `json:"diet_type"`
	ClinicalTag   string `json:"clinical_tag"`
	AgeGroup      string `json:"age_group"`

	// AgeInBand reports whether this recipe's [min_age_months, max_age_months] contains
	// the child's age. Age orders the list rather than filtering it: every in-band recipe
	// sorts above every out-of-band one, and an out-of-band recipe is reachable only once
	// the in-band pool is exhausted. See engine.applyAgeRank.
	AgeInBand bool `json:"age_in_band"`

	// Source is "provider" for a recipe from the provider's corpus and "ai" for one from
	// the verified AI corpus (ai_recipe). It is the second partition key, applied after
	// AgeInBand: every provider recipe sorts above every AI one at the same age-band
	// standing, and an AI recipe is reached only once the provider pool at that standing is
	// exhausted.
	//
	// Partition rather than a score penalty, for the same reason AgeInBand is one:
	// recipe_target_score normalises within a band built from recipe_master's provider
	// placeholder values, while ai_recipe_target_score normalises over nutrition computed
	// from real ingredient quantities. The two scores are not the same measurement, so no
	// constant could make them comparable.
	//
	// Age deliberately outranks source. An in-band AI recipe beats an out-of-band provider
	// one, because printing an age-inappropriate recipe is a fact about the child while
	// preferring provider data is a preference about provenance.
	//
	// Like AgeInBand, this is the operator's signal and appears on no printed page.
	Source string `json:"source"`

	NutritionScore float64 `json:"nutrition_score"`
	RankedScore    float64 `json:"ranked_score"`
	ScoredAxes     string  `json:"scored_axes"`
	ValueKind      string  `json:"value_kind"` // always "derived"
}

// EngineResult is the full response of a search: the ordered list plus the full step
// accounting and the target that was selected and why.
type EngineResult struct {
	RecipeHold   *RecipeHold    `json:"recipe_hold,omitempty"`
	Recipes      []RankedRecipe `json:"recipes"`
	Steps        []StepResult   `json:"steps"`
	ActiveTarget string         `json:"active_target"`
	TargetReason string         `json:"target_reason"`

	// UnscreenedAllergens names declared allergen groups that have no tag anywhere in
	// the recipe corpus (allergen_tag_vocabulary.corpus_tag IS NULL). They excluded zero
	// recipes because nothing carries the tag, not because the filter passed. Any client
	// rendering a result set MUST render this: a result page that omits it implies a
	// screening that did not happen, which is the one failure mode this project treats
	// as dangerous rather than untidy.
	UnscreenedAllergens []string `json:"unscreened_allergens,omitempty"`
}
