package book

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/engine"
)

func allergenScreeningWarning(groups []string) string {
	if len(groups) == 0 {
		return ""
	}
	return "Allergen screening unavailable for: " + strings.Join(groups, ", ") + ". " +
		"Provider recipes have no matching tag or mapped ingredient override for these declared groups. " +
		"Current case-source policies are assessed separately and may exclude individual recipes. " +
		"Ingredient tagging remains incomplete; product labels and cross-contact need separate review. " +
		"Do not treat the recipe list as allergen-free. Review this limitation before using or signing the book."
}

func suspectedAllergenRankingWarning(ctx context.Context, pool *pgxpool.Pool, groups []string) (string, error) {
	gaps, err := engine.AllergenScreeningGaps(ctx, pool, groups)
	if err != nil {
		return "", err
	}
	if len(gaps) == 0 {
		return "", nil
	}
	return "Suspected-allergen ranking unavailable for: " + strings.Join(gaps, ", ") + ". " +
		"Provider recipes have no matching tag or mapped ingredient override for these declared groups. " +
		"Current case-source policies may still lower individual recipe rankings. Existing recipes are not excluded for suspected declarations. " +
		"Fallback ingredients require separate coverage and exclude both confirmed and suspected matches.", nil
}
