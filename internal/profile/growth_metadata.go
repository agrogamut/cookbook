package profile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type GrowthMetadata struct {
	MeasuredOn          string `json:"measured_on"`
	MeasurementPosition string `json:"measurement_position"`
	Edema               *bool  `json:"edema"`
}

func ValidateGrowthMetadata(rows []GrowthMetadata) error {
	seen := map[string]bool{}
	for _, row := range rows {
		d, err := time.Parse("2006-01-02", row.MeasuredOn)
		if err != nil || d.Year() < 1 || seen[row.MeasuredOn] {
			return fmt.Errorf("growth metadata requires unique YYYY-MM-DD visit dates")
		}
		seen[row.MeasuredOn] = true
		if row.MeasurementPosition != "" && row.MeasurementPosition != "standing" && row.MeasurementPosition != "recumbent" {
			return fmt.Errorf("measurement_position must be standing, recumbent or unknown")
		}
	}
	return nil
}

// SaveGrowthMetadata updates existing visits without rewriting measurements or source flags.
func SaveGrowthMetadata(ctx context.Context, pool *pgxpool.Pool, childID, revision string, updates []GrowthMetadata) (string, error) {
	if err := ValidateGrowthMetadata(updates); err != nil {
		return "", err
	}
	if revision == "" {
		return "", ErrGrowthConflict
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("growth metadata begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	if err := tx.QueryRow(ctx, `SELECT child_id FROM child_profile WHERE child_id=$1 FOR UPDATE`, childID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("growth metadata parent lock: %w", err)
	}
	rows, current, err := loadGrowth(ctx, tx, childID, true)
	if err != nil {
		return "", fmt.Errorf("growth metadata read: %w", err)
	}
	if revision != current {
		return "", ErrGrowthConflict
	}
	dates := map[string]bool{}
	for _, row := range rows {
		dates[growthDate(row.MeasuredOn)] = true
	}
	for _, update := range updates {
		if !dates[update.MeasuredOn] {
			return "", ErrGrowthConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE child_growth_measurement SET measurement_position=nullif($3,''), edema=$4 WHERE child_id=$1 AND measured_on=$2::date`, childID, update.MeasuredOn, update.MeasurementPosition, update.Edema); err != nil {
			return "", fmt.Errorf("growth metadata update: %w", err)
		}
	}
	_, next, err := loadGrowth(ctx, tx, childID, false)
	if err != nil {
		return "", fmt.Errorf("growth metadata revision: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("growth metadata commit: %w", err)
	}
	return next, nil
}
