package allergens

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type Queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// The two catalogue-only aliases preserve the provider's raw Shellfish/Tree nut tags;
// they do not activate a recipe or fallback matching path.
const ProviderEvidenceSQL = `
SELECT a.allergen_group, a.allergen_id, v.corpus_tag,
 (SELECT count(*) FROM recipe_master r WHERE
   (v.corpus_tag IS NOT NULL AND (r.allergen_tags ILIKE '%' || v.corpus_tag || '%'
    OR EXISTS (SELECT 1 FROM recipe_ingredient_mapping m WHERE m.recipe_id=r.recipe_id
      AND m.ingredient_allergen_tag ILIKE '%' || v.corpus_tag || '%')))
   OR EXISTS (SELECT 1 FROM recipe_ingredient_mapping m
      JOIN ingredient_allergen_override o ON o.ingredient_id=m.ingredient_id
      WHERE m.recipe_id=r.recipe_id AND o.allergen_group=a.allergen_group)) AS provider_recipe_matches,
 (SELECT count(*) FROM ingredient_master i WHERE i.allergen_tags ILIKE '%' ||
   coalesce(v.corpus_tag, CASE a.allergen_id WHEN 'ALG-SHELLFISH' THEN 'Shellfish'
    WHEN 'ALG-TREENUT' THEN 'Tree nut' END) || '%') AS catalogue_tag_matches,
 (SELECT count(*) FROM ingredient_allergen_override o JOIN ingredient_master i USING(ingredient_id)
   WHERE o.allergen_group=a.allergen_group) AS ingredient_override_matches,
 (SELECT count(*) FROM ingredient_master i WHERE
   (v.corpus_tag IS NOT NULL AND i.allergen_tags ILIKE '%' || v.corpus_tag || '%')
   OR EXISTS (SELECT 1 FROM ingredient_allergen_override o WHERE o.ingredient_id=i.ingredient_id
      AND o.allergen_group=a.allergen_group)) AS fallback_ingredient_matches,
 (SELECT count(*) FROM ingredient_master WHERE allergen_tags ILIKE '%starter tagging%') AS unknown_ingredient_rows
FROM allergen_mapping a LEFT JOIN allergen_tag_vocabulary v USING(allergen_group)`

const ProviderGapCountSQL = `SELECT count(*) FROM (` + ProviderEvidenceSQL + `) evidence WHERE provider_recipe_matches=0`

type Coverage struct {
	Group                     string  `json:"allergen_group"`
	Code                      string  `json:"allergen_id"`
	CorpusTag                 *string `json:"corpus_tag"`
	ProviderRecipeMatches     int     `json:"provider_recipe_matches"`
	CatalogueTagMatches       int     `json:"catalogue_tag_matches"`
	IngredientOverrideMatches int     `json:"ingredient_override_matches"`
	FallbackIngredientMatches int     `json:"fallback_ingredient_matches"`
	UnknownIngredientRows     int     `json:"unknown_ingredient_rows"`
	CasePolicyRecipeMatches   int     `json:"case_policy_recipe_matches"`
	CaseSourceCurrentRecipes  int     `json:"case_source_current_recipes"`
	Screens                   bool    `json:"screens"`
	Note                      string  `json:"note"`
}

func ProviderEvidence(ctx context.Context, db Queryer) ([]Coverage, error) {
	rows, err := db.Query(ctx, ProviderEvidenceSQL+` ORDER BY a.allergen_group`)
	if err != nil {
		return nil, fmt.Errorf("allergen provider evidence: %w", err)
	}
	defer rows.Close()
	out := []Coverage{}
	for rows.Next() {
		var c Coverage
		if err := rows.Scan(&c.Group, &c.Code, &c.CorpusTag, &c.ProviderRecipeMatches,
			&c.CatalogueTagMatches, &c.IngredientOverrideMatches, &c.FallbackIngredientMatches, &c.UnknownIngredientRows); err != nil {
			return nil, fmt.Errorf("allergen provider evidence row: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("allergen provider evidence rows: %w", err)
	}
	return out, nil
}

func (c *Coverage) Summarize() {
	c.Screens = c.ProviderRecipeMatches > 0 || c.CasePolicyRecipeMatches > 0
	c.Note = fmt.Sprintf("Recorded associations: %d provider recipes; %d current case-source policies among %d active case recipes (including held records); %d tagged catalogue ingredients; %d documented ingredient overrides; %d fallback ingredient matches. These are limited matching paths, not complete allergen screening. %d ingredient rows remain unknown under GAP-006. Product labels, cross-contact and individual eligibility require separate evidence; source review flags remain unchanged.",
		c.ProviderRecipeMatches, c.CasePolicyRecipeMatches, c.CaseSourceCurrentRecipes, c.CatalogueTagMatches, c.IngredientOverrideMatches, c.FallbackIngredientMatches, c.UnknownIngredientRows)
}
