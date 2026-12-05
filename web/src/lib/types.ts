// Mirrors internal/models/profile.go and engine.go field-for-field. Keep in sync by hand --
// there is no shared codegen between Go and TypeScript in this project, so a field added to
// ChildProfile or EngineResult on the Go side must be added here in the same change.

export interface ChildProfile {
  child_id?: string;
  age_months: number;
  diet_type?: "Vegetarian" | "Non-vegetarian" | "Eggetarian";
  vegan?: boolean;
  allergens?: string[];
  /** Ranker input, never a filter: AS-002 marks a suspected allergy hard_block = N, so
   *  these are ranked down and never excluded. Distinct from `allergens`, which is step
   *  2's hard filter and is never relaxed. */
  suspected_allergens?: string[];
  /** A special_care_condition_gate.condition_id. All six are STOP-REVIEW in the provider's
   *  master, and the engine used to stop on them. Since the 2026-09-05 gate removal it
   *  records the provider's action, reviewer and stop text in the step list and ranks the
   *  child like any other. */
  special_care_condition?: string;
  clinical_flags?: Record<string, string>;
  clinical_marker?: string;
  region_culture?: string;
  cuisine_code?: string;
  meal_type?: string;
  budget_band?: "Low" | "Moderate" | "Premium";
  max_prep_time_min?: number;
  max_cook_time_min?: number;
  limit?: number;
}

export interface StepResult {
  execution?: "not_run_due_to_hold";
  step: number;
  name: string;
  /** "record" is a step that neither filters nor reorders: it looks a provider row up and
   *  reports what it says. The special-care and clinical-rule steps are both records now
   *  that neither stops generation. It replaced "escalation", whose only producer was the
   *  clinical escalation block and which went with it. */
  kind: "hard_filter" | "ranker" | "target" | "record";
  candidates_in: number;
  candidates_out: number;
  note?: string;
  excluded?: ExclusionReason[];
}

export interface ExclusionReason {
  recipe_id: string;
  recipe_name: string;
  reason: string;
}

export interface RankedRecipe {
  recipe_id: string;
  source_recipe_id?: string;
  source_revision?: { archive_sha256: string; member_sha256: string; workbook: string; case: number; sheet: string; row: number; recipe_id: string };
  recipe_name: string;
  region_culture: string;
  meal_type: string;
  diet_type: string;
  clinical_tag: string;
  age_group: string;
  /** Whether this recipe's age band contains the child's age.
   *
   *  Age orders the result list rather than filtering it, so an out-of-band recipe is a real
   *  result the operator may act on, not an escaped one. It sorts below every in-band recipe
   *  and is only reached once the in-band pool runs out, which for the 2-to-5 band happens
   *  routinely: the corpus holds 17 in-band Breakfast recipes against a 25 target.
   *
   *  This is the operator's signal and it exists on no printed page. A generated book gives a
   *  family no indication which half of the partition a recipe came from, by decision, so the
   *  console is the only place the distinction is visible before a book is signed. */
  age_in_band: boolean;
  /** "provider" for a recipe from the provider's corpus, "ai" for one from the verified AI
   *  corpus. The second partition key after age_in_band: every provider recipe sorts above
   *  every AI one at the same age-band standing.
   *
   *  A partition rather than a score adjustment because the two are scored against different
   *  bases -- the provider half normalises within a band built from recipe_master's group-level
   *  placeholder values, the AI half over nutrition computed from real ingredient quantities --
   *  so their scores are not comparable numbers.
   *
   *  Like age_in_band, this is the operator's signal and appears on no printed page. A family
   *  is given no indication which corpus a recipe came from, so the console is the only place
   *  the distinction is visible before a book is signed. */
  source: "provider" | "ai" | "case_source";
  nutrition_score: number | null;
  ranked_score: number | null;
  scored_axes: string;
  value_kind: "derived" | "unavailable";
}

export interface EngineResult {
  recipe_hold?: { code: string; message: string };
  recipes: RankedRecipe[];
  steps: StepResult[];
  active_target: string;
  target_reason: string;
  /** Declared provider-recipe matching gaps; case policies and fallback coverage are separate. */
  unscreened_allergens?: string[];
}

export interface Allergen {
  allergen_group: string;
  corpus_tag: string | null;
  note: string;
  screens: boolean;
  allergen_id?: string;
  provider_recipe_matches?: number;
  catalogue_tag_matches?: number;
  ingredient_override_matches?: number;
  fallback_ingredient_matches?: number;
  unknown_ingredient_rows?: number;
  case_policy_recipe_matches?: number;
  case_source_current_recipes?: number;
}

/** One selectable value for a clinical marker, and the truth the engine actually applies
 *  to it. loadable says whether internal/engine/clinical.go's clinicalFilter query reads the
 *  rule behind this value, which is every domain but Age/Feeding and Data Quality.
 *
 *  There was an `escalates` flag here saying whether firing the rule would hold generation
 *  for specialist review. Nothing holds generation after the 2026-09-05 gate removal, so the
 *  field went with the behaviour: a client cannot render a state the system cannot reach. */
export interface ClinicalMarkerValue {
  value: string;
  rule_id: string;
  loadable: boolean;
}

export interface ClinicalMarker {
  trigger_field: string;
  rule_ids: string;
  domains: string;
  engine_actions: string;
  specialist_required: string;
  /** clinical_rule_master.trigger_operator; every row for a trigger_field shares one
   *  operator (asserted by TestReferenceClinicalMarkersCoversEveryTriggerField).
   *  Determines which control renders. */
  trigger_operator: string;
  /** Distinct trigger_value(s) for this field, each carrying its own loadable. Loadability
   *  is a fact about a value rather than the field -- see the handler's comment on
   *  Coeliac_Status for why a field-level flag could lie. */
  values: ClinicalMarkerValue[];
}

export interface EnumValue {
  value: string;
  count: number;
}

export type ReferenceEnums = Record<string, EnumValue[]>;

export interface RecipeMethodCard {
  recipe_id: string;
  recipe_name: string;
  region_culture: string;
  provider_method: string;
  provider_review_status: string;
  suggested_method_external: string | null;
  suggested_method_source: string | null;
  suggested_method_url: string | null;
  suggested_method_confidence: number | null;
  suggested_method_region_match: string | null;
  suggestion_disclosure: string;
}

export interface RecipeNutritionRecomputed {
  energy_kcal: number;
  protein_g: number;
  iron_mg: number;
  calcium_mg: number;
  ingredient_coverage: number;
  fully_verified: boolean;
  provider_energy_kcal: number;
  provider_protein_g: number;
  provider_iron_mg: number;
  provider_calcium_mg: number;
  energy_pct_diff: number | null;
  iron_pct_diff: number | null;
  value_kind: "derived";
  formula: string;
}

export interface RecipeDetail {
  method: RecipeMethodCard;
  nutrition: RecipeNutritionRecomputed | null;
  nutrition_gap?: string;
  case_source?: {
    candidate_id: string;
    source: {
      archive_sha256: string;
      member_sha256: string;
      workbook: string;
      case: number;
      sheet: string;
      row: number;
      recipe_id: string;
    };
    fields: Record<string, string>;
    serving_grams: string;
    ingredients: {
      ordinal: number;
      meaning_id: string;
      raw_id: string;
      raw_name: string;
      raw_grams: string;
      grams: string;
    }[];
  };
}

// Every field here is optional-nullable except ingredient_id/english_name/food_group/
// value_source/verified -- mirrors ingredient_nutrition_corrected column-for-column
// (internal/api/handlers/ingredients.go).
export interface Ingredient {
  ingredient_id: string;
  english_name: string;
  bengali_name: string | null;
  food_group: string;
  ifct_food_code: string | null;
  ifct_food_name: string | null;
  ifct_match_exactness: string | null;
  ifct_resolved_by: string | null;
  value_source: "ifct" | "provider";
  verified: boolean;
  energy_kcal_100g: number;
  protein_g_100g: number;
  iron_mg_100g: number;
  calcium_mg_100g: number;
  provider_energy_kcal_100g: number;
  provider_protein_g_100g: number;
  provider_iron_mg_100g: number;
  provider_calcium_mg_100g: number;
  provider_review_status: string;
  provider_data_quality: string;
}

export interface NutritionDiscrepancy {
  ingredient_id: string;
  english_name: string;
  matched_ifct_food: string | null;
  used_in_recipes: number;
  provider_energy: number | null;
  external_energy: number | null;
  energy_pct_diff: number | null;
  provider_protein: number | null;
  external_protein: number | null;
  protein_pct_diff: number | null;
  provider_iron: number | null;
  external_iron: number | null;
  iron_pct_diff: number | null;
  provider_calcium: number | null;
  external_calcium: number | null;
  calcium_pct_diff: number | null;
}

export type GapSeverity = "warning" | "major" | "minor" | "parked";

export interface Gap {
  gap_id: string;
  severity: GapSeverity;
  area: string;
  source_table: string | null;
  source_column: string | null;
  description: string;
  affected_rows: number | null;
  measured_by: "seed" | "importer";
  ui_behaviour: string;
  resolution_path: string;
  measured_at: string | null;
}

export interface ImportTableStat {
  table_name: string;
  rows_read: number;
  rows_written: number;
  rows_skipped: number;
  content_hash: string;
}

export interface ImportRun {
  run_id: number;
  started_at: string;
  finished_at: string | null;
  source_dir: string;
  ok: boolean;
  tables: ImportTableStat[];
}

export interface Region {
  region_culture: string;
  country: string;
  focus_tier: number;
  rank_weight: number;
  enrichment_scope: boolean;
  rationale: string;
}

export interface Cuisine {
  culture_code: string;
  cuisine_cluster: string;
  country: string;
  state_province: string | null;
  region_culture: string;
  focus_tier: number;
  rank_weight: number;
  recipe_count: number;
}

export interface NutritionTarget {
  target_code: string;
  target_name: string;
  target_category: string | null;
  age_from_months: number;
  age_to_months: number;
  trigger_input: string | null;
  trigger_logic: string | null;
  recipe_score_energy: number;
  recipe_score_protein: number;
  recipe_score_iron: number;
  recipe_score_calcium: number;
  recipe_score_fruitveg: number;
  recipe_score_diversity: number;
  recipe_score_cost: number;
  hard_exclusions: string | null;
  soft_penalties: string | null;
}

export interface Book1Block {
  block_id: string;
  book_order: number;
  part: string | null;
  section: string | null;
  subsection: string | null;
  age_from_mo: number | null;
  age_to_mo: number | null;
  trigger_or_eligibility: string | null;
  personalization_inputs: string | null;
  table_or_format: string | null;
  nutrition_target_link: string | null;
  clinical_rule_link: string | null;
  safety_link: string | null;
  ai_can_draft: "Y" | "N";
  human_approval: string | null;
  status: string | null;
}

export interface StoredProfileAllergen {
  group: string;
  status: string;
  severity?: string;
  source?: string;
  last_reaction_on?: string;
  entered_by?: string;
}

export type GrowthExactValues = Record<
  "weight_kg" | "height_cm" | "head_circumference_cm" | "weight_for_age_z" | "height_for_age_z" | "bmi_for_age_z",
  string | null
>;

export interface StoredProfileGrowth {
	measurement_position?: "recumbent" | "standing" | "" | null;
	edema?: boolean | null;
  measured_on: string;
  weight_kg?: number; height_cm?: number; head_circumference_cm?: number;
  weight_for_age_z?: number; height_for_age_z?: number; bmi_for_age_z?: number;
  exact_values?: GrowthExactValues | null;
  interpretation?: string; measured_by?: string;
}

export interface RecordedGrowthPlan {
  target?: string;
  target_date?: string;
  plan?: string;
  recorded_by?: string;
  source?: string;
}

export interface StoredProfileCondition {
  trigger_field: string;
  flag_value: string;
  class?: string;
  onset_date?: string;
  expires_after_days?: number;
  specialist_target_id?: string;
  entered_by?: string;
}

export interface StoredProfilePreference {
  ingredient_id: string;
  kind: string;
  entered_by?: string;
}

export interface MatchCandidate {
  child_id: string;
  case_id?: string;
  display_name?: string;
  date_of_birth: string;
  last_touched: string;
}

export interface StoredProfile {
  child_id: string;
  case_id?: string;
  mother_name?: string;
  display_name?: string;
  date_of_birth: string;
  sex?: string;
  language_id?: string;
  region_culture?: string;
  cuisine_code?: string;
  diet_type?: string;
  vegan?: boolean;
  religious_restriction?: string;
  budget_band?: string;
  max_prep_time_min?: number;
  max_cook_time_min?: number;
  created_by?: string;
  allergens: StoredProfileAllergen[];
  growth?: StoredProfileGrowth[];
  growth_plan?: RecordedGrowthPlan;
  growth_plan_revision?: string;
  growth_revision?: string;
  conditions?: StoredProfileCondition[];
  preferences?: StoredProfilePreference[];
}

/**
 * What the engine would receive for this child today, plus every stored fact that did not
 * survive the conversion. `dropped` is always an array, never null. `as_of` matters
 * because age is derived from it: the same profile read next month yields a different
 * query, so a response without it is not reproducible.
 */
export interface EngineInputResult {
  profile: ChildProfile;
  dropped: string[];
  as_of: string;
}

/** One of the six special-care conditions. All are STOP-REVIEW in the provider's master, and
 *  the engine used to stop on them. Since the 2026-09-05 gate removal it records the row --
 *  the provider's automatic_action, mandatory_reviewer and stop_if, verbatim -- in the step
 *  list, and ranks the child like any other. Nothing here filters or ranks. */
export interface SpecialCareCondition {
  condition_id: string;
  condition: string;
  gate_level: string;
  mandatory_reviewer: string;
  automatic_action: string;
}
