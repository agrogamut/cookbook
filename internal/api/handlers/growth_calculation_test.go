package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/growth"
)

func TestCalculateGrowthContract(t *testing.T) {
	h := &Handlers{}
	for _, tc := range []struct {
		name, body string
		code       int
	}{
		{"missing facts", `{}`, 200},
		{"explicit values", `{"date_of_birth":"2023-01-01","measured_on":"2023-01-01","sex":"male","weight_kg":3.3464,"edema":false}`, 200},
		{"historical score cannot be submitted", `{"weight_for_age_z":2}`, 400},
		{"source flag cannot be submitted", `{"value_source":"verified"}`, 400},
		{"unknown property", `{"age":100}`, 400},
		{"null object", `null`, 400},
		{"two objects", `{} {}`, 400},
		{"malformed", `{"edema":`, 400},
		{"oversized", `{"sex":"` + strings.Repeat("x", 17000) + `"}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.CalculateGrowth(w, httptest.NewRequest("POST", "/api/growth/calculate", strings.NewReader(tc.body)))
			if w.Code != tc.code {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing cache restriction")
			}
			if tc.code == 200 {
				var result growth.Result
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if len(result.Scores) != 5 {
					t.Fatal("missing indicator results")
				}
				if tc.name == "explicit values" && (result.Scores[0].ZScore == nil || *result.Scores[0].ZScore != 0 || result.Scores[0].Status != "derived") {
					t.Fatalf("unexpected result: %+v", result.Scores[0])
				}
			}
		})
	}
}

func TestGrowthMetadataRejectsImplicitClearingAndScoreWrites(t *testing.T) {
	h := &Handlers{}
	for _, body := range []string{
		`null`, `{}`, `{"growth_revision":"x","visits":[{"measured_on":"2022-01-01","edema":null}]}`,
		`{"growth_revision":"x","visits":[{"measured_on":"2022-01-01","measurement_position":null}]}`,
		`{"growth_revision":"x","visits":[{"measured_on":"2022-01-01","measurement_position":null,"edema":null,"weight_for_age_z":2}]}`,
		`{"growth_revision":"x","visits":[{"measured_on":"2022-01-01","measurement_position":"guessed","edema":null}]}`,
		`{"growth_revision":"x","visits":[{"measured_on":"2022-02-30","measurement_position":null,"edema":null}]}`,
	} {
		w := httptest.NewRecorder()
		h.PutGrowthMetadata(w, httptest.NewRequest("PUT", "/", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("accepted invalid metadata: %s", body)
		}
	}
}

func TestGrowthMetadataDTOKeepsUnknownAbsentAndPresentDistinct(t *testing.T) {
	for _, edema := range []string{"null", "false", "true"} {
		var request generateRequest
		body := `{"date_of_birth":"2020-01-01","sex":"female","growth":[{"measured_on":"2022-01-01","weight_kg":12.3,"weight_for_age_z":9.123456,"measurement_position":"standing","edema":` + edema + `}]}`
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatal(err)
		}
		s, err := request.toStored()
		if err != nil {
			t.Fatal(err)
		}
		g := s.Growth[0]
		if g.MeasurementPosition != "standing" || !g.MetadataPresent["edema"] || *g.WeightForAgeZ != 9.123456 {
			t.Fatal("DTO lost explicit values")
		}
		if (g.Edema == nil) != (edema == "null") || (g.Edema != nil && *g.Edema != (edema == "true")) {
			t.Fatal("edema changed")
		}
		encoded, err := json.Marshal(toProfileDetailsDTO(s))
		if err != nil || !strings.Contains(string(encoded), `"edema":`+edema) || !strings.Contains(string(encoded), `"growth_calculations"`) {
			t.Fatal("response lost metadata", err)
		}
	}
}
