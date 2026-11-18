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
		"The recipe data has no matching tag or documented ingredient override for these declared groups. " +
		"These declarations have not excluded recipes. Review this limitation before using or signing the book; " +
		"do not treat the recipe list as screened for these groups."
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
		"The recipe data has no matching tag or documented ingredient override for these declared groups. " +
		"These declarations have not lowered recipe rankings. Existing recipes are not excluded for suspected declarations.", nil
}
