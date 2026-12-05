package growth

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func abs(v float64) float64 { return math.Abs(v) }

func inputMeasure(v *float64, name string) string {
	if v == nil {
		return name + "_missing"
	}
	if !finite(*v) || *v <= 0 {
		return name + "_invalid"
	}
	return ""
}

func ageDays(in Input) (int, string) {
	if in.DateOfBirth == "" || in.MeasuredOn == "" {
		return 0, "exact_dates_missing"
	}
	dob, err := time.Parse("2006-01-02", in.DateOfBirth)
	if err != nil || dob.Year() < 1 {
		return 0, "date_of_birth_invalid"
	}
	measured, err := time.Parse("2006-01-02", in.MeasuredOn)
	if err != nil || measured.Year() < 1 {
		return 0, "measurement_date_invalid"
	}
	if measured.Before(dob) {
		return 0, "measurement_before_birth"
	}
	// Unix seconds avoid duration overflow for valid but widely separated dates.
	days := int((measured.Unix() - dob.Unix()) / 86400)
	if days > MaxReferenceAgeDays {
		return days, "age_outside_supported_range"
	}
	return days, ""
}

// Calculate never substitutes missing facts or writes to a profile or its history.
func Calculate(in Input) Result {
	copyNumber := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		n := *v
		return &n
	}
	in.WeightKg, in.LengthHeightCm, in.HeadCircumferenceCm = copyNumber(in.WeightKg), copyNumber(in.LengthHeightCm), copyNumber(in.HeadCircumferenceCm)
	if in.Edema != nil {
		v := *in.Edema
		in.Edema = &v
	}
	days, ageReason := ageDays(in)
	out := Result{MethodID: MethodID, Scores: []Score{}, Input: in}
	if encoded, err := json.Marshal(in); err == nil {
		out.InputSHA256 = fmt.Sprintf("%x", sha256.Sum256(encoded))
	}
	if ageReason == "" || ageReason == "age_outside_supported_range" {
		out.AgeDays = &days
	}
	wfl := WeightForLength
	if days >= 731 {
		wfl = WeightForHeight
	}
	for _, indicator := range []Indicator{WeightForAge, LengthHeightForAge, BMIForAge, HeadCircumferenceForAge, wfl} {
		score := Score{Indicator: indicator, Status: "unavailable"}
		switch {
		case ageReason != "":
			score.Reason = ageReason
		case in.Sex == "":
			score.Reason = "sex_missing"
		case in.Sex != "male" && in.Sex != "female":
			score.Reason = "sex_reference_unavailable"
		default:
			score = calculateIndicator(in, days, indicator)
		}
		out.Scores = append(out.Scores, score)
	}
	return out
}

func calculateIndicator(in Input, days int, indicator Indicator) Score {
	out := Score{Indicator: indicator, Status: "unavailable"}
	older := days > MaxAgeDays
	months := float64(days) / 30.4375
	if older {
		if indicator == HeadCircumferenceForAge || indicator == WeightForLength || indicator == WeightForHeight {
			out.Reason = "indicator_unsupported_for_older_reference"
			return out
		}
		if indicator == WeightForAge && months >= 121 {
			out.Reason = "weight_for_age_outside_2007_range"
			return out
		}
	}
	weightBased := indicator == WeightForAge || indicator == BMIForAge || indicator == WeightForLength || indicator == WeightForHeight
	heightBased := indicator == LengthHeightForAge || indicator == BMIForAge || indicator == WeightForLength || indicator == WeightForHeight
	if weightBased {
		if out.Reason = inputMeasure(in.WeightKg, "weight"); out.Reason != "" {
			return out
		}
		if in.Edema == nil {
			out.Reason = "edema_unknown"
			return out
		}
		if *in.Edema {
			out.Reason = "edema_present"
			return out
		}
	}
	var adjusted, adjustment float64
	if heightBased {
		if out.Reason = inputMeasure(in.LengthHeightCm, "length_height"); out.Reason != "" {
			return out
		}
		if in.MeasurementPosition != Recumbent && in.MeasurementPosition != Standing {
			out.Reason = "measurement_position_unknown"
			return out
		}
		if older && in.MeasurementPosition != Standing {
			out.Reason = "older_reference_requires_standing_height"
			return out
		}
		if in.MeasurementPosition == Standing && float64(days)/30.4375 < 9 {
			out.Reason = "standing_below_9_months_unsupported"
			return out
		}
		if days < 731 && in.MeasurementPosition == Standing {
			adjustment = .7
		}
		if days >= 731 && in.MeasurementPosition == Recumbent {
			adjustment = -.7
		}
		adjusted = *in.LengthHeightCm + adjustment
		if !finite(adjusted) || adjusted <= 0 {
			out.Reason = "adjusted_length_height_invalid"
			return out
		}
	}
	y, unit, index := 0.0, "", float64(days)
	switch indicator {
	case WeightForAge:
		y, unit = *in.WeightKg, "kg"
	case LengthHeightForAge:
		y, unit = adjusted, "cm"
	case BMIForAge:
		y, unit = *in.WeightKg/math.Pow(adjusted/100, 2), "kg/m2"
	case HeadCircumferenceForAge:
		if out.Reason = inputMeasure(in.HeadCircumferenceCm, "head_circumference"); out.Reason != "" {
			return out
		}
		y, unit = *in.HeadCircumferenceCm, "cm"
	case WeightForLength, WeightForHeight:
		y, unit, index = *in.WeightKg, "kg", adjusted
	}
	if !finite(y) || y <= 0 {
		out.Reason = "derived_measurement_invalid"
		return out
	}
	table := referenceTables[indicator]
	if older {
		table, index = olderReferenceTables[indicator], months
	}
	rows := table.rows[in.Sex]
	if index < rows[0].Index || index > rows[len(rows)-1].Index {
		out.Reason = "measurement_outside_reference_range"
		return out
	}
	axis := index/table.step - float64(table.minimum)
	// Remove floating-point noise at exact 0.1 cm grid points only.
	if abs(axis-math.Round(axis)) < 1e-10 {
		axis = math.Round(axis)
	}
	lower := int(math.Floor(axis))
	fraction := axis - float64(lower)
	used := []ReferenceRow{rows[lower]}
	lms := rows[lower]
	if fraction > 0 {
		if lower+1 >= len(rows) {
			out.Reason = "reference_row_unavailable"
			return out
		}
		upper := rows[lower+1]
		used = append(used, upper)
		lms.L += fraction * (upper.L - lms.L)
		lms.M += fraction * (upper.M - lms.M)
		lms.S += fraction * (upper.S - lms.S)
	}
	z := zScore(y, lms, weightBased)
	if !finite(z) {
		out.Reason = "calculation_outside_numeric_range"
		return out
	}
	flagZ := math.RoundToEven(z*100) / 100
	low, high := -5.0, 5.0
	if indicator == WeightForAge {
		low = -6
	}
	if indicator == LengthHeightForAge {
		low, high = -6, 6
	}
	flag := flagZ < low || flagZ > high
	out.Status, out.ZScore, out.Flagged = "derived", &z, &flag
	if abs(z) <= 3 {
		p := 50 * math.Erfc(-z/math.Sqrt2)
		out.Percentile = &p
	} else {
		out.PercentileReason = "outside_who_percentile_range"
	}
	prov := &Provenance{ValueSource: "derived", FormulaID: MethodID, Source: table.source(), Rows: used, InterpolationFraction: fraction, Sex: in.Sex, AgeDays: days, Measurement: y, Unit: unit, LengthHeightAdjustmentCm: adjustment}
	for _, row := range used {
		prov.RowIDs = append(prov.RowIDs, fmt.Sprintf("%s/sex=%s/%s=%g", table.file, in.Sex, table.axis, row.Index))
	}
	if heightBased {
		prov.AdjustedLengthHeightCm = &adjusted
	}
	out.Provenance = prov
	return out
}

func valueAtZ(row ReferenceRow, z float64) float64 {
	if row.L == 0 {
		return row.M * math.Exp(row.S*z)
	}
	return row.M * math.Pow(1+row.L*row.S*z, 1/row.L)
}

func zScore(y float64, row ReferenceRow, restricted bool) float64 {
	if y == valueAtZ(row, -3) {
		return -3
	}
	if y == valueAtZ(row, 3) {
		return 3
	}
	var z float64
	if row.L == 0 {
		z = math.Log(y/row.M) / row.S
	} else {
		z = math.Expm1(row.L*math.Log(y/row.M)) / (row.L * row.S)
	}
	if restricted && z > 3 {
		upper := valueAtZ(row, 3)
		return 3 + (y-upper)/(upper-valueAtZ(row, 2))
	}
	if restricted && z < -3 {
		lower := valueAtZ(row, -3)
		return -3 + (y-lower)/(valueAtZ(row, -2)-lower)
	}
	return z
}
