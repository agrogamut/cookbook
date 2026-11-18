package engine

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AllergenScreeningGaps reports unsupported declarations without selecting recipes.
// Standalone profile documents need the same coverage check as recipe selection.
func AllergenScreeningGaps(ctx context.Context, pool *pgxpool.Pool, groups []string) ([]string, error) {
	unknown, err := unknownAllergenGroups(ctx, pool, groups)
	if err != nil {
		return nil, err
	}
	unscreened, err := unscreenedGroups(ctx, pool, groups)
	if err != nil {
		return nil, err
	}
	gaps := append(unknown, unscreened...)
	slices.Sort(gaps)
	return slices.Compact(gaps), nil
}
