package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProfilePreciseGrowthRoundTripAndConflicts(t *testing.T) {
	r, h := profileRouter(t)
	ctx := context.Background()
	const id = "TEST-PRECISE-GROWTH"
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	request := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/profiles/"+id, strings.NewReader(body)))
		return rec
	}
	if rec := request("PUT", `{"date_of_birth":"2023-11-18","created_by":"test","display_name":"Before"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO child_growth_measurement
		(child_id,measured_on,weight_kg,height_cm,head_circumference_cm,bmi_for_age_z,weight_for_age_z,height_for_age_z,measured_by)
		VALUES($1,'2026-11-17',0,96.543210987654321,NULL,-1.234567890123456789,0.00000000000000000012345,2.5000,'original recorder')`, id); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var s string
		if err := h.pool.QueryRow(ctx, `SELECT to_jsonb(g)::text FROM child_growth_measurement g WHERE child_id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	get := request("GET", "")
	if get.Code != 200 {
		t.Fatal(get.Body.String())
	}
	if rec := request("PUT", get.Body.String()); rec.Code != 200 {
		t.Fatalf("roundtrip %d: %s", rec.Code, rec.Body.String())
	}
	if snapshot() != before {
		t.Fatalf("SQL decimals or row identity changed after unchanged GET/PUT\nbefore %s\nafter %s", before, snapshot())
	}
	var wire map[string]any
	if err := json.Unmarshal(get.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	row := wire["growth"].([]any)[0].(map[string]any)
	exact := row["exact_values"].(map[string]any)
	if exact["height_cm"] != "96.543210987654321" || exact["bmi_for_age_z"] != "-1.234567890123456789" || exact["height_for_age_z"] != "2.5000" || exact["weight_kg"] != "0" || exact["head_circumference_cm"] != nil {
		t.Fatalf("exact decimal/null representation lost: %v", exact)
	}
	encode := func() string {
		b, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	revision := wire["growth_revision"]
	delete(wire, "growth_revision")
	delete(row, "exact_values")
	if rec := request("PUT", encode()); rec.Code != 200 || snapshot() != before {
		t.Fatalf("legacy unchanged numeric roundtrip altered storage: %d %s", rec.Code, rec.Body.String())
	}
	row["height_cm"] = 97.0
	if rec := request("PUT", encode()); rec.Code != 409 || snapshot() != before {
		t.Fatalf("unversioned changed history accepted: %d %s", rec.Code, rec.Body.String())
	}
	wire["growth_revision"] = revision
	row["height_cm"] = 96.54321098765432
	row["interpretation"] = "explicit note edit"
	if rec := request("PUT", encode()); rec.Code != 400 || !strings.Contains(rec.Body.String(), "exact_values") || snapshot() != before {
		t.Fatalf("versioned rounded numeric input succeeded ambiguously: %d %s", rec.Code, rec.Body.String())
	}
	preciseEdit := strings.Replace(encode(), `"height_cm":96.54321098765432`, `"height_cm":96.543210987654322`, 1)
	if preciseEdit == encode() {
		t.Fatal("precision-edit token was not replaced")
	}
	if rec := request("PUT", preciseEdit); rec.Code != 400 || !strings.Contains(rec.Body.String(), "height_cm") || !strings.Contains(rec.Body.String(), "exact_values") || snapshot() != before {
		t.Fatalf("deliberate beyond-float edit silently ignored: %d %s", rec.Code, rec.Body.String())
	}
	row["exact_values"] = exact
	if rec := request("PUT", encode()); rec.Code != 200 {
		t.Fatalf("versioned exact metadata edit: %d %s", rec.Code, rec.Body.String())
	}
	var decimal string
	if err := h.pool.QueryRow(ctx, `SELECT height_cm::text FROM child_growth_measurement WHERE child_id=$1`, id).Scan(&decimal); err != nil || decimal != "96.543210987654321" {
		t.Fatalf("numeric-only unchanged field rounded: %s %v", decimal, err)
	}
	staleBefore := snapshot()
	if rec := request("PUT", get.Body.String()); rec.Code != 409 || snapshot() != staleBefore {
		t.Fatalf("stale revision changed history: %d %s", rec.Code, rec.Body.String())
	}
	var fresh map[string]any
	if err := json.Unmarshal(request("GET", "").Body.Bytes(), &fresh); err != nil {
		t.Fatal(err)
	}
	wire = fresh
	row = wire["growth"].([]any)[0].(map[string]any)
	exact = row["exact_values"].(map[string]any)
	exact["height_cm"] = "97.1234567890123456789"
	delete(row, "height_cm")
	if rec := request("PUT", encode()); rec.Code != 200 {
		t.Fatalf("exact edit: %d %s", rec.Code, rec.Body.String())
	}
	if err := h.pool.QueryRow(ctx, `SELECT height_cm::text FROM child_growth_measurement WHERE child_id=$1`, id).Scan(&decimal); err != nil || decimal != "97.1234567890123456789" {
		t.Fatalf("exact edit rounded: %s %v", decimal, err)
	}
	if rec := request("PUT", `{"date_of_birth":"2023-11-18","created_by":"test","display_name":"Basic edit"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
}

func TestGrowthExactValuesRejectAmbiguityAndUnsupportedValues(t *testing.T) {
	base := `{"date_of_birth":"2023-11-18","growth":[{"measured_on":"2026-11-17","exact_values":{"weight_kg":"0","height_cm":"96.543210987654321","head_circumference_cm":null,"bmi_for_age_z":"-1.234567890123456789","weight_for_age_z":null,"height_for_age_z":null}}]}`
	for _, tc := range []struct{ name, body, message string }{
		{"missing", strings.Replace(base, `"weight_kg":"0",`, "", 1), "all six"},
		{"extra", strings.Replace(base, `"weight_kg":"0"`, `"extra":null,"weight_kg":"0"`, 1), "all six"},
		{"malformed", strings.Replace(base, `"0"`, `"abc"`, 1), "weight_kg"},
		{"not finite", strings.Replace(base, `"0"`, `"NaN"`, 1), "weight_kg"},
		{"overflow", strings.Replace(base, `"0"`, `"1e9999"`, 1), "display range"},
		{"underflow", strings.Replace(base, `"0"`, `"1e-9999"`, 1), "display range"},
		{"conflict", strings.Replace(base, `"exact_values"`, `"height_cm":97,"exact_values"`, 1), "height_cm conflicts"},
		{"null conflict", strings.Replace(base, `"exact_values"`, `"height_cm":null,"exact_values"`, 1), "height_cm conflicts"},
		{"zero conflict", strings.Replace(base, `"exact_values"`, `"head_circumference_cm":0,"exact_values"`, 1), "head_circumference_cm conflicts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req generateRequest
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatal(err)
			}
			if _, err := req.toStored(); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("want %q: %v", tc.message, err)
			}
		})
	}
	var req generateRequest
	if err := json.Unmarshal([]byte(base), &req); err != nil {
		t.Fatal(err)
	}
	s, err := req.toStored()
	if err != nil || *s.Growth[0].HeightCm != 96.543210987654321 || *s.Growth[0].WeightKg != 0 || s.Growth[0].HeadCircumferenceCm != nil {
		t.Fatalf("valid exact inline data lost: %+v %v", s.Growth, err)
	}
}

func TestLegacyNumericTokensRetainInputDecimals(t *testing.T) {
	r, h := profileRouter(t)
	ctx := context.Background()
	const id = "TEST-PRECISE-NUMERIC-INPUT"
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	body := `{"date_of_birth":"2023-11-18","created_by":"test","growth":[{"measured_on":"2026-11-17","weight_kg":12.1234567890123456789,"height_cm":96.543210987654321,"bmi_for_age_z":-1.234567890123456789,"height_for_age_z":2.5000,"measured_by":"original"}]}`
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/profiles/"+id, strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("numeric insert %d: %s", rec.Code, rec.Body.String())
	}
	var weight, height, z, scale string
	if err := h.pool.QueryRow(ctx, `SELECT weight_kg::text,height_cm::text,bmi_for_age_z::text,height_for_age_z::text FROM child_growth_measurement WHERE child_id=$1`, id).Scan(&weight, &height, &z, &scale); err != nil {
		t.Fatal(err)
	}
	if weight != "12.1234567890123456789" || height != "96.543210987654321" || z != "-1.234567890123456789" || scale != "2.5000" {
		t.Fatalf("numeric input rounded: %s %s %s %s", weight, height, z, scale)
	}
}

func TestVersionedEquivalentNumericValuePreservesScale(t *testing.T) {
	r, h := profileRouter(t)
	ctx := context.Background()
	const id = "TEST-EQUIVALENT-NUMERIC-INPUT"
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	request := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/profiles/"+id, strings.NewReader(body)))
		return rec
	}
	rec := request(`{"date_of_birth":"2023-11-18","created_by":"test","growth":[{"measured_on":"2026-11-17","weight_kg":0,"height_cm":2.5000,"measured_by":"original"}]}`)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	var wire map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	row := wire["growth"].([]any)[0].(map[string]any)
	delete(row, "exact_values")
	row["weight_kg"] = json.Number("0e1000")
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if rec := request(string(encoded)); rec.Code != 200 {
		t.Fatalf("equivalent decimals rejected: %d %s", rec.Code, rec.Body.String())
	}
	var height, weight string
	if err := h.pool.QueryRow(ctx, `SELECT height_cm::text,weight_kg::text FROM child_growth_measurement WHERE child_id=$1`, id).Scan(&height, &weight); err != nil {
		t.Fatal(err)
	}
	if height != "2.5000" || weight != "0" {
		t.Fatalf("equivalent number changed scale or zero: %s %s", height, weight)
	}
}
