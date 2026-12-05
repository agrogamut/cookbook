package growth

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func number(v float64) *float64 { return &v }
func boolean(v bool) *bool      { return &v }

func TestPublishedWHO2007WorkedExamples(t *testing.T) {
	// The guide rounds tail cutoffs before its final worked arithmetic.
	for _, tc := range []struct {
		row                             ReferenceRow
		bmi, expected, cutoff2, cutoff3 float64
	}{
		{ReferenceRow{L: -1.7862, M: 16.9392, S: .11070}, 30, 3.35, 22.45, 28.03},
		{ReferenceRow{L: -1.3529, M: 20.4951, S: .12579}, 14, -3.80, 16.50, 15.11},
		{ReferenceRow{L: -1.6318, M: 16.0490, S: .10038}, 19, 1.47, 0, 0},
	} {
		got := zScore(tc.bmi, tc.row, true)
		if !finite(got) {
			t.Fatal("nonfinite published score")
		}
		if tc.cutoff2 == 0 {
			if math.Abs(got-tc.expected) > .005 {
				t.Fatalf("published central example %g", got)
			}
			continue
		}
		sign := 1.0
		if tc.expected < 0 {
			sign = -1
		}
		for z, want := range map[float64]float64{2 * sign: tc.cutoff2, 3 * sign: tc.cutoff3} {
			if value := valueAtZ(tc.row, z); !finite(value) || math.Abs(value-want) > .005 {
				t.Fatalf("published cutoff %g changed", z)
			}
		}
		rounded := 3*sign + (tc.bmi-tc.cutoff3)/math.Abs(tc.cutoff3-tc.cutoff2)
		if !finite(rounded) || math.Abs(rounded-tc.expected) > .005 {
			t.Fatal("published rounded arithmetic changed")
		}
		low, high := math.Inf(1), math.Inf(-1)
		for _, a := range []float64{tc.cutoff2 - .005, tc.cutoff2 + .005} {
			for _, b := range []float64{tc.cutoff3 - .005, tc.cutoff3 + .005} {
				z := 3*sign + (tc.bmi-b)/math.Abs(b-a)
				low, high = math.Min(low, z), math.Max(high, z)
			}
		}
		if got < low || got > high {
			t.Fatalf("unrounded tail %g outside published precision interval [%g,%g]", got, low, high)
		}
	}
}

func visit(days int) Input {
	dob := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	return Input{DateOfBirth: dob.Format("2006-01-02"), MeasuredOn: dob.AddDate(0, 0, days).Format("2006-01-02"), Sex: "male", WeightKg: number(15), LengthHeightCm: number(100), HeadCircumferenceCm: number(48), MeasurementPosition: Standing, Edema: boolean(false)}
}

func TestOfficialOracleVectors(t *testing.T) {
	f, err := os.Open("testdata/official-vectors.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string]int{}
	for i, c := range rows[0] {
		columns[c] = i
	}
	counts := map[string]int{}
	for _, row := range rows[1:] {
		get := func(key string) string { return row[columns[key]] }
		num := func(key string) float64 {
			v, e := strconv.ParseFloat(get(key), 64)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		t.Run(get("id"), func(t *testing.T) {
			in := visit(int(num("age")))
			in.Sex = map[string]string{"1": "male", "2": "female"}[get("sex")]
			in.WeightKg, in.LengthHeightCm, in.HeadCircumferenceCm = number(num("weight")), number(num("lenhei")), number(num("headc"))
			in.MeasurementPosition = map[string]string{"l": Recumbent, "h": Standing}[get("measure")]
			in.Edema = boolean(get("oedema") == "y")
			result := Calculate(in)
			for i, column := range []string{"zwei", "zlen", "zbmi", "zhc", "zwfl"} {
				score := result.Scores[i]
				if (i == 1 || i == 2 || i == 4) && get("c9mo_flag") == "1" {
					if score.ZScore != nil || score.Reason != "standing_below_9_months_unsupported" {
						t.Fatalf("inappropriate position: %+v", score)
					}
					counts[in.Sex+"/position_withheld"]++
					continue
				}
				if get("reference") == "who2007" && in.MeasurementPosition == Recumbent && (i == 1 || i == 2) && *result.AgeDays <= MaxReferenceAgeDays {
					if score.ZScore != nil || score.Reason != "older_reference_requires_standing_height" {
						t.Fatalf("older position: %+v", score)
					}
					counts[in.Sex+"/position_withheld"]++
					continue
				}
				if get(column) == "" {
					if score.ZScore != nil {
						t.Fatalf("%s: expected unavailable, got %g", column, *score.ZScore)
					}
					counts[in.Sex+"/"+column+"/unavailable"]++
					continue
				}
				want := num(column)
				if score.ZScore == nil || math.Abs(*score.ZScore-want) > .005000001 {
					t.Fatalf("%s: got %+v, want rounded %g", column, score, want)
				}
				flagCol := []string{"fwei", "flen", "fbmi", "fhc", "fwfl"}[i]
				if score.Flagged == nil || *score.Flagged != (get(flagCol) == "1") {
					t.Fatalf("%s flag mismatch", column)
				}
				if score.Status != "derived" || score.Provenance == nil || len(score.Provenance.RowIDs) == 0 || score.Provenance.Source.SHA256 == "" {
					t.Fatalf("missing provenance: %+v", score)
				}
				counts[in.Sex+"/"+column+"/compared"]++
				if *score.ZScore > 3 {
					counts[in.Sex+"/"+column+"/upper_tail"]++
				}
				if *score.ZScore < -3 {
					counts[in.Sex+"/"+column+"/lower_tail"]++
				}
			}
		})
	}
	encoded, _ := json.Marshal(counts)
	t.Logf("official vectors=%d counts=%s", len(rows)-1, encoded)
}

func TestUnknownsAndInvalidInputs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(*Input)
		indices []int
		reason  string
	}{
		{"sex missing", func(i *Input) { i.Sex = "" }, []int{0, 1, 2, 3, 4}, "sex_missing"},
		{"sex unsupported", func(i *Input) { i.Sex = "other" }, []int{0, 1, 2, 3, 4}, "sex_reference_unavailable"},
		{"date missing", func(i *Input) { i.DateOfBirth = "" }, []int{0, 1, 2, 3, 4}, "exact_dates_missing"},
		{"date invalid", func(i *Input) { i.DateOfBirth = "2021-02-29" }, []int{0, 1, 2, 3, 4}, "date_of_birth_invalid"},
		{"before birth", func(i *Input) { i.MeasuredOn = "2019-12-31" }, []int{0, 1, 2, 3, 4}, "measurement_before_birth"},
		{"position missing", func(i *Input) { i.MeasurementPosition = "" }, []int{1, 2, 4}, "measurement_position_unknown"},
		{"edema missing", func(i *Input) { i.Edema = nil }, []int{0, 2, 4}, "edema_unknown"},
		{"edema present", func(i *Input) { i.Edema = boolean(true) }, []int{0, 2, 4}, "edema_present"},
		{"weight zero", func(i *Input) { i.WeightKg = number(0) }, []int{0, 2, 4}, "weight_invalid"},
		{"weight NaN", func(i *Input) { i.WeightKg = number(math.NaN()) }, []int{0, 2, 4}, "weight_invalid"},
		{"height infinite", func(i *Input) { i.LengthHeightCm = number(math.Inf(1)) }, []int{1, 2, 4}, "length_height_invalid"},
		{"head missing", func(i *Input) { i.HeadCircumferenceCm = nil }, []int{3}, "head_circumference_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := visit(900)
			tc.mutate(&in)
			got := Calculate(in)
			for _, index := range tc.indices {
				s := got.Scores[index]
				if s.ZScore != nil || s.Percentile != nil || s.Flagged != nil || s.Reason != tc.reason {
					t.Fatalf("%d: %+v", index, s)
				}
			}
		})
	}
}

func TestReferenceBoundaryAndPreservation(t *testing.T) {
	for _, days := range []int{730, 731, 1826, 1827, 3682, 3683, 6970, 6971} {
		in := visit(days)
		before, _ := json.Marshal(in)
		got := Calculate(in)
		after, _ := json.Marshal(in)
		if string(before) != string(after) {
			t.Fatal("input mutated")
		}
		if got.AgeDays == nil || *got.AgeDays != days {
			t.Fatalf("age %d", days)
		}
		if days <= MaxReferenceAgeDays && got.Scores[1].ZScore == nil {
			t.Fatalf("height unavailable at %d", days)
		}
		if days > MaxReferenceAgeDays && got.Scores[1].Reason != "age_outside_supported_range" {
			t.Fatal("upper age extrapolated")
		}
		if days >= 3683 && days <= MaxReferenceAgeDays && got.Scores[0].Reason != "weight_for_age_outside_2007_range" {
			t.Fatal("older WFA extrapolated")
		}
		if days == 1827 && len(got.Scores[1].Provenance.Rows) != 2 {
			t.Fatal("missing monthly interpolation rows")
		}
	}
	in := visit(0)
	in.DateOfBirth = "2024-02-28"
	in.MeasuredOn = "2024-03-01"
	if *Calculate(in).AgeDays != 2 {
		t.Fatal("leap date arithmetic")
	}
	rows, source, err := ReferenceRows2007(LengthHeightForAge, "female")
	if err != nil || rows[0].Index != 60 || rows[len(rows)-1].Index != 229 || source.Revision == referenceRevision {
		t.Fatal("older supporting rows missing")
	}
	copyRows := append([]ReferenceRow(nil), rows...)
	rows[0].M = -1
	again, _, _ := ReferenceRows2007(LengthHeightForAge, "female")
	if !reflect.DeepEqual(copyRows, again) {
		t.Fatal("reference was mutable")
	}
}

func TestRestrictedTailsAndPercentileLimits(t *testing.T) {
	row := ReferenceRow{L: 0, M: 10, S: .1}
	for _, z := range []float64{-3, -2, 0, 2, 3} {
		if math.Abs(zScore(valueAtZ(row, z), row, true)-z) > 1e-12 {
			t.Fatalf("L=0 z=%g", z)
		}
	}
	in := visit(900)
	row = referenceTables[WeightForAge].rows["male"][900]
	for _, z := range []float64{-4, -3.001, -3, 0, 3, 3.001, 4} {
		in.WeightKg = number(valueAtZ(row, z))
		result := Calculate(in).Scores[0]
		if result.ZScore == nil {
			t.Fatal(result)
		}
		if math.Abs(z) > 3 && result.Percentile != nil {
			t.Fatal("tail percentile exposed")
		}
		if math.Abs(z) <= 3 && result.Percentile == nil {
			t.Fatal("central percentile missing")
		}
		if math.Abs(z) >= 4 && math.Abs(*result.ZScore-z) < 1e-4 {
			t.Fatal("restricted tail not used")
		}
	}
}

func TestOracleReceiptBindsExecutedInputs(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracle-receipt.json")
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Output    string `json:"output_sha256"`
		Generator string `json:"generator_sha256"`
		Wrapper   string `json:"wrapper_sha256"`
		Runtime   string `json:"runtime"`
		Sources   map[string]struct {
			Revision string            `json:"revision"`
			Clean    bool              `json:"clean"`
			Files    map[string]string `json:"files_sha256"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"official-vectors.csv": receipt.Output, "generate.R": receipt.Generator, "generate_oracle.py": receipt.Wrapper} {
		data, err := os.ReadFile("testdata/" + path)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			t.Fatal("oracle receipt changed", path)
		}
	}
	if receipt.Runtime == "" || len(receipt.Sources) != 2 {
		t.Fatal("oracle identity missing")
	}
	for _, source := range receipt.Sources {
		if !source.Clean || len(source.Revision) != 40 || source.Files["R/sysdata.rda"] == "" || source.Files["DESCRIPTION"] == "" {
			t.Fatal("executed source receipt incomplete")
		}
	}
}
