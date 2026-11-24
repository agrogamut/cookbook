package engine

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/models"
)

func validateHeldInput(ctx context.Context, pool *pgxpool.Pool, p models.ChildProfile) error {
	unknown, err := unknownAllergenGroups(ctx, pool, p.Allergens)
	if err != nil {
		return err
	}
	if len(unknown) > 0 {
		return fmt.Errorf("engine: unrecognized confirmed allergen(s) %v: %w", unknown, ErrInvalidProfile)
	}
	if _, err := specialCareGate(ctx, pool, p); err != nil {
		return err
	}
	if _, _, err := clinicalFilter(ctx, pool, p, nil); err != nil {
		return err
	}
	if p.DietType != "" {
		if _, ok := dietPermits[p.DietType]; !ok {
			return fmt.Errorf("engine: unrecognized diet_type %q: %w", p.DietType, ErrInvalidProfile)
		}
	}
	if _, _, err := SelectTarget(ctx, pool, p); err != nil {
		return err
	}
	_, _, err = applyCultureRank(ctx, pool, p, nil)
	return err
}
