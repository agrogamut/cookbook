package profile

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrGrowthConflict = errors.New("growth history changed or requires a current growth_revision; reload before replacing it")

var growthDecimal = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

var growthKeys = []string{"weight_kg", "height_cm", "head_circumference_cm", "bmi_for_age_z", "weight_for_age_z", "height_for_age_z"}

func (g *GrowthMeasurement) values() []**float64 {
	return []**float64{&g.WeightKg, &g.HeightCm, &g.HeadCircumferenceCm, &g.BMIForAgeZ, &g.WeightForAgeZ, &g.HeightForAgeZ}
}

// ApplyExactValues retains decimal text for storage and converts only the display fields.
func (g *GrowthMeasurement) ApplyExactValues() error {
	if g.MeasurementPosition != "" && g.MeasurementPosition != "recumbent" && g.MeasurementPosition != "standing" {
		return fmt.Errorf("measurement_position must be recumbent, standing or unknown: %w", ErrInvalidProfile)
	}
	exact := g.ExactValues
	if exact == nil {
		exact = g.NumericText
	}
	if exact == nil {
		return nil
	}
	if len(exact) != len(growthKeys) {
		return fmt.Errorf("exact_values requires all six growth fields: %w", ErrInvalidProfile)
	}
	for i, key := range growthKeys {
		value, ok := exact[key]
		if !ok {
			return fmt.Errorf("exact_values requires %s: %w", key, ErrInvalidProfile)
		}
		if value == nil {
			*g.values()[i] = nil
			continue
		}
		if !growthDecimal.MatchString(*value) {
			return fmt.Errorf("exact_values.%s must be a finite decimal string or null: %w", key, ErrInvalidProfile)
		}
		v, err := strconv.ParseFloat(*value, 64)
		mantissa := strings.Split(strings.ToLower(*value), "e")[0]
		underflow := v == 0 && strings.Trim(mantissa, "-0.") != ""
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) || underflow {
			return fmt.Errorf("exact_values.%s is outside the supported display range: %w", key, ErrInvalidProfile)
		}
		*g.values()[i] = &v
	}
	return nil
}

func (g *GrowthMeasurement) decimalValues() []any {
	values := make([]any, len(growthKeys))
	for i, key := range growthKeys {
		if g.ExactValues != nil {
			values[i] = g.ExactValues[key]
		} else if g.NumericText != nil {
			values[i] = g.NumericText[key]
		} else if v := *g.values()[i]; v != nil {
			values[i] = strconv.FormatFloat(*v, 'g', -1, 64)
		}
	}
	return values
}

type growthQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func loadGrowth(ctx context.Context, db growthQuerier, childID string, lock bool) ([]GrowthMeasurement, string, error) {
	query := `SELECT measured_on, weight_kg::text, height_cm::text, head_circumference_cm::text,
		bmi_for_age_z::text, weight_for_age_z::text, height_for_age_z::text,
		coalesce(interpretation,''), measured_by, coalesce(measurement_position,''), edema, to_jsonb(g)::text
		FROM child_growth_measurement g WHERE child_id=$1 ORDER BY measured_on DESC`
	if lock {
		query += " FOR UPDATE"
	}
	rows, err := db.Query(ctx, query, childID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []GrowthMeasurement
	snapshot := []string{}
	for rows.Next() {
		var g GrowthMeasurement
		var exact [6]*string
		var row string
		if err := rows.Scan(&g.MeasuredOn, &exact[0], &exact[1], &exact[2], &exact[3], &exact[4], &exact[5], &g.Interpretation, &g.MeasuredBy, &g.MeasurementPosition, &g.Edema, &row); err != nil {
			return nil, "", err
		}
		g.ExactValues = map[string]*string{}
		for i, key := range growthKeys {
			g.ExactValues[key] = exact[i]
		}
		if err := g.ApplyExactValues(); err != nil {
			return nil, "", err
		}
		out = append(out, g)
		snapshot = append(snapshot, row)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, "", err
	}
	return out, fmt.Sprintf("%x", sha256.Sum256(encoded)), nil
}

func legacyGrowthEqual(a, b []GrowthMeasurement) bool {
	if len(a) != len(b) {
		return false
	}
	byDate := map[string]GrowthMeasurement{}
	for _, g := range b {
		g.ExactValues = nil
		g.NumericText = nil
		g.MetadataPresent = nil
		byDate[g.MeasuredOn.Format("2006-01-02")] = g
	}
	for _, g := range a {
		g.ExactValues = nil
		g.NumericText = nil
		g.MetadataPresent = nil
		other, ok := byDate[g.MeasuredOn.Format("2006-01-02")]
		if !ok || !reflect.DeepEqual(g, other) {
			return false
		}
	}
	return true
}

func preserveUnchangedDecimals(incoming, current []GrowthMeasurement, versioned bool) error {
	byDate := map[string]GrowthMeasurement{}
	for _, g := range current {
		byDate[g.MeasuredOn.Format("2006-01-02")] = g
	}
	for i := range incoming {
		g := &incoming[i]
		old, ok := byDate[g.MeasuredOn.Format("2006-01-02")]
		if !ok || g.ExactValues != nil {
			continue
		}
		g.ExactValues = map[string]*string{}
		for j, key := range growthKeys {
			value := *g.values()[j]
			if reflect.DeepEqual(value, *old.values()[j]) {
				if versioned && value != nil && *value != 0 && g.NumericText[key] != nil && !sameDecimal(*g.NumericText[key], *old.ExactValues[key]) {
					return fmt.Errorf("growth %s %s differs from the recorded decimal beyond display precision; send exact_values to make the intended edit explicit: %w", g.MeasuredOn.Format("2006-01-02"), key, ErrInvalidProfile)
				}
				g.ExactValues[key] = old.ExactValues[key]
			} else if value == nil {
				g.ExactValues[key] = nil
			} else if g.NumericText != nil {
				g.ExactValues[key] = g.NumericText[key]
			} else {
				text := strconv.FormatFloat(*value, 'g', -1, 64)
				g.ExactValues[key] = &text
			}
		}
	}
	return nil
}

func sameDecimal(a, b string) bool {
	if a == b {
		return true
	}
	left, leftOK := new(big.Rat).SetString(a)
	right, rightOK := new(big.Rat).SetString(b)
	return leftOK && rightOK && left.Cmp(right) == 0
}
