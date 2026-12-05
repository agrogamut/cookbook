package casesource

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type AllergenEvidenceCount struct {
	Matches        int
	CurrentRecipes int
}

// Counts describe current source associations, including held records, not child eligibility.
func AllergenEvidenceCounts(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (map[string]AllergenEvidenceCount, error) {
	rules, err := json.Marshal(finalContract.Rules)
	if err != nil {
		return nil, fmt.Errorf("case allergen rule identities: %w", err)
	}
	rows, err := db.Query(ctx, `
	 SELECT a.allergen_id, count(c.candidate_id) FILTER (WHERE
	   c.archive_sha256=$1 AND p.policy->>'contract_sha256'=$2
	   AND p.policy->>'rule_sha256'=($3::jsonb->>c.recipe_id)
	   AND p.policy->'allergen_codes' ? a.allergen_id
	   AND EXISTS (SELECT 1 FROM jsonb_array_elements(p.policy->'allergen_evidence') e
	     WHERE e->>'code'=a.allergen_id AND coalesce(e->>'basis','')<>'')),
	   count(c.candidate_id)
	 FROM allergen_mapping a LEFT JOIN case_source_active_recipe c ON true
	 LEFT JOIN case_source_recipe_policy p USING(candidate_id)
	 GROUP BY a.allergen_id`, finalContract.Archive, hash(finalContractBytes), string(rules))
	if err != nil {
		return nil, fmt.Errorf("case allergen evidence: %w", err)
	}
	defer rows.Close()
	out := map[string]AllergenEvidenceCount{}
	for rows.Next() {
		var code string
		var c AllergenEvidenceCount
		if err := rows.Scan(&code, &c.Matches, &c.CurrentRecipes); err != nil {
			return nil, fmt.Errorf("case allergen evidence row: %w", err)
		}
		out[code] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("case allergen evidence rows: %w", err)
	}
	return out, nil
}
