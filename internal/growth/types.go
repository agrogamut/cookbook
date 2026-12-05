// Package growth calculates derived scores without changing recorded measurements.
package growth

type Indicator string

const (
	WeightForAge            Indicator = "weight_for_age"
	LengthHeightForAge      Indicator = "length_height_for_age"
	BMIForAge               Indicator = "bmi_for_age"
	HeadCircumferenceForAge Indicator = "head_circumference_for_age"
	WeightForLength         Indicator = "weight_for_length"
	WeightForHeight         Indicator = "weight_for_height"
	Recumbent                         = "recumbent"
	Standing                          = "standing"
	MethodID                          = "who-growth-lms-restricted-v1"
	MaxAgeDays                        = 1826
	MaxReferenceAgeDays               = 6970
)

type Input struct {
	DateOfBirth         string   `json:"date_of_birth"`
	MeasuredOn          string   `json:"measured_on"`
	Sex                 string   `json:"sex"`
	WeightKg            *float64 `json:"weight_kg"`
	LengthHeightCm      *float64 `json:"length_height_cm"`
	HeadCircumferenceCm *float64 `json:"head_circumference_cm"`
	MeasurementPosition string   `json:"measurement_position"`
	Edema               *bool    `json:"edema"`
}

type Source struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Revision string `json:"revision"`
	License  string `json:"license"`
}

type ReferenceRow struct {
	Index    float64 `json:"index"`
	L        float64 `json:"l"`
	M        float64 `json:"m"`
	S        float64 `json:"s"`
	Position string  `json:"position,omitempty"`
}

type Provenance struct {
	ValueSource              string         `json:"value_source"`
	FormulaID                string         `json:"formula_id"`
	Source                   Source         `json:"source"`
	RowIDs                   []string       `json:"row_ids"`
	Rows                     []ReferenceRow `json:"rows"`
	InterpolationFraction    float64        `json:"interpolation_fraction"`
	Sex                      string         `json:"sex"`
	AgeDays                  int            `json:"age_days"`
	Measurement              float64        `json:"measurement"`
	Unit                     string         `json:"unit"`
	AdjustedLengthHeightCm   *float64       `json:"adjusted_length_height_cm,omitempty"`
	LengthHeightAdjustmentCm float64        `json:"length_height_adjustment_cm"`
}

type Score struct {
	Indicator        Indicator   `json:"indicator"`
	Status           string      `json:"status"`
	ZScore           *float64    `json:"z_score"`
	Percentile       *float64    `json:"percentile"`
	PercentileReason string      `json:"percentile_reason,omitempty"`
	Reason           string      `json:"reason,omitempty"`
	Flagged          *bool       `json:"flagged"`
	Provenance       *Provenance `json:"provenance,omitempty"`
}

type Result struct {
	Input       Input   `json:"input"`
	InputSHA256 string  `json:"input_sha256"`
	MethodID    string  `json:"method_id"`
	AgeDays     *int    `json:"age_days"`
	Scores      []Score `json:"scores"`
}
