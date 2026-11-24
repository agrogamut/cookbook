package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestProfileHistoryPresenceAndRoundTrip(t *testing.T) {
	r, h := profileRouter(t)
	const id = "TEST-HISTORY-PRESENCE"
	ctx := context.Background()
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	request := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/profiles/"+id, strings.NewReader(body)))
		return rec
	}
	seed := `{"date_of_birth":"2023-11-18","display_name":"History","created_by":"test",
	"growth":[{"measured_on":"2026-11-17","weight_kg":0,"height_cm":96.5432,"bmi_for_age_z":0,"measured_by":"recorded clinician","interpretation":"supplied text"}],
	"conditions":[{"trigger_field":"Diarrhoea","flag_value":"Yes","class":"acute","onset_date":"2026-11-16","expires_after_days":3,"specialist_target_id":"recorded target","entered_by":"recorded clinician"}],
	"preferences":[{"ingredient_id":"ING0001","kind":"accepted","entered_by":"parent"}],
	"allergens":[{"group":"Peanut","status":"resolved","severity":"systemic","source":"clinician_documented","last_reaction_on":"2026-01-02","entered_by":"recorded clinician"}]}`
	if rec := request("PUT", seed); rec.Code != 200 {
		t.Fatalf("seed %d: %s", rec.Code, rec.Body.String())
	}
	snapshot := func() []string {
		t.Helper()
		var out []string
		for _, table := range []string{"child_growth_measurement", "child_allergen", "child_preference", "child_clinical_condition"} {
			var row string
			if err := h.pool.QueryRow(ctx, "SELECT coalesce(jsonb_agg(to_jsonb(t))::text,'[]') FROM "+table+" t WHERE child_id=$1", id).Scan(&row); err != nil {
				t.Fatal(err)
			}
			out = append(out, row)
		}
		return out
	}
	before := snapshot()
	get := request("GET", "")
	var details profileDetailsDTO
	if err := json.Unmarshal(get.Body.Bytes(), &details); err != nil {
		t.Fatal(err)
	}
	if len(details.Growth) != 1 || details.Growth[0].WeightKg == nil || *details.Growth[0].WeightKg != 0 || *details.Growth[0].HeightCm != 96.5432 || *details.Growth[0].BMIForAgeZ != 0 {
		t.Fatalf("growth lost exact or zero values: %+v", details.Growth)
	}
	if len(details.Conditions) != 1 || details.Conditions[0].OnsetDate != "2026-11-16" || *details.Conditions[0].ExpiresAfterDays != 3 || details.Conditions[0].SpecialistTargetID != "recorded target" || details.Conditions[0].EnteredBy != "recorded clinician" {
		t.Fatalf("condition metadata lost: %+v", details.Conditions)
	}
	var inline generateRequest
	if err := json.Unmarshal(get.Body.Bytes(), &inline); err != nil {
		t.Fatal(err)
	}
	supplied, err := inline.toStored()
	if err != nil || len(supplied.Growth) != 1 || len(supplied.Conditions) != 1 || supplied.Conditions[0].EnteredBy != "recorded clinician" {
		t.Fatalf("GET to inline lost history: %+v, %v", supplied, err)
	}
	for _, body := range []string{
		`{"date_of_birth":"2023-11-18","display_name":"Updated","created_by":"test"}`,
		`{"date_of_birth":"2023-11-18","display_name":"Updated","created_by":"test","growth":null,"conditions":null,"preferences":null,"allergens":null}`,
		get.Body.String(),
	} {
		if rec := request("PUT", body); rec.Code != 200 {
			t.Fatalf("PUT %d: %s", rec.Code, rec.Body.String())
		}
		if after := snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("history values, row identities or timestamps changed\nbefore %v\nafter %v", before, after)
		}
	}
	invalid := strings.Replace(seed, `"class":"acute"`, `"class":"invalid"`, 1)
	if rec := request("PUT", invalid); rec.Code != 400 {
		t.Fatalf("invalid class = %d: %s", rec.Code, rec.Body.String())
	}
	if after := snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatal("invalid update changed history")
	}
	cleared := `{"date_of_birth":"2023-11-18","created_by":"test","growth_revision":"` + details.GrowthRevision + `","growth":[],"conditions":[],"preferences":[],"allergens":[]}`
	if rec := request("PUT", cleared); rec.Code != 200 {
		t.Fatalf("clear %d: %s", rec.Code, rec.Body.String())
	}
	for _, rows := range snapshot() {
		if rows != "[]" {
			t.Fatalf("explicit empty array did not clear: %s", rows)
		}
	}
}
