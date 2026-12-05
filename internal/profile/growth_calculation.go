package profile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/madamgy/recipie/internal/growth"
)

type GrowthCalculation struct {
	SnapshotSHA256 string             `json:"snapshot_sha256"`
	ExactValues    map[string]*string `json:"exact_values,omitempty"`
	MeasuredOn     string             `json:"measured_on"`
	Input          growth.Input       `json:"input"`
	Result         growth.Result      `json:"result"`
}

func (g GrowthCalculation) snapshotHash() string {
	encoded, err := json.Marshal(struct {
		MeasuredOn  string
		Input       growth.Input
		ExactValues map[string]*string
	}{g.MeasuredOn, g.Input, g.ExactValues})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func (g GrowthCalculation) Valid() bool {
	return g.SnapshotSHA256 != "" && g.SnapshotSHA256 == g.snapshotHash() && g.MeasuredOn == g.Input.MeasuredOn && reflect.DeepEqual(g.Result, growth.Calculate(g.Input))
}

func growthDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// CalculateGrowth derives fresh results from each visit without changing entered scores.
func CalculateGrowth(s Stored) []GrowthCalculation {
	out := make([]GrowthCalculation, 0, len(s.Growth))
	for _, measurement := range s.Growth {
		// Exact text is authoritative when both representations are available.
		inputErr := measurement.ApplyExactValues()
		in := growth.Input{DateOfBirth: growthDate(s.DateOfBirth), MeasuredOn: growthDate(measurement.MeasuredOn), Sex: s.Sex,
			WeightKg: measurement.WeightKg, LengthHeightCm: measurement.HeightCm, HeadCircumferenceCm: measurement.HeadCircumferenceCm,
			MeasurementPosition: measurement.MeasurementPosition, Edema: measurement.Edema}
		var exact map[string]*string
		values := measurement.ExactValues
		if values == nil {
			values = measurement.NumericText
		}
		if len(values) > 0 {
			exact = make(map[string]*string, len(values))
		}
		for key, value := range values {
			if value == nil {
				exact[key] = nil
			} else {
				v := *value
				exact[key] = &v
			}
		}
		result := growth.Calculate(in)
		if inputErr != nil {
			for i := range result.Scores {
				result.Scores[i] = growth.Score{Indicator: result.Scores[i].Indicator, Status: "unavailable", Reason: "invalid_measurement_snapshot"}
			}
		}
		calculation := GrowthCalculation{MeasuredOn: in.MeasuredOn, Input: result.Input, Result: result, ExactValues: exact}
		calculation.SnapshotSHA256 = calculation.snapshotHash()
		out = append(out, calculation)
	}
	return out
}

func preserveGrowthMetadata(incoming, current []GrowthMeasurement) {
	byDate := make(map[string]GrowthMeasurement, len(current))
	for _, g := range current {
		byDate[growthDate(g.MeasuredOn)] = g
	}
	for i := range incoming {
		g := &incoming[i]
		old, ok := byDate[growthDate(g.MeasuredOn)]
		if !ok {
			continue
		}
		if !g.MetadataPresent["measurement_position"] && g.MeasurementPosition == "" {
			g.MeasurementPosition = old.MeasurementPosition
		}
		if !g.MetadataPresent["edema"] && g.Edema == nil {
			g.Edema = old.Edema
		}
	}
}
