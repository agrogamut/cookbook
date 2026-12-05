package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/profile"
)

func TestRecordedGrowthPlanInlineRoundTrip(t *testing.T) {
	const body = `{"date_of_birth":"2023-01-01","growth_plan":{"target":"Recorded 12.50 kg goal","target_date":"2026-12-31","plan":"Keep the recorded wording.\nNext measurement at the visit.","recorded_by":"Supplied author","source":"Signed note page 2"}}`
	var input generateRequest
	if err := json.Unmarshal([]byte(body), &input); err != nil {
		t.Fatal(err)
	}
	s, err := input.toStored()
	if err != nil {
		t.Fatal(err)
	}
	out := toProfileDetailsDTO(s)
	if !reflect.DeepEqual(input.GrowthPlan, out.GrowthPlan) {
		t.Fatal("recorded plan changed")
	}
	without := s
	without.GrowthPlan = nil
	a, err := snapshotSHA256(s)
	if err != nil {
		t.Fatal(err)
	}
	s.GrowthPlanRevision = "transport revision only"
	withRevision, err := snapshotSHA256(s)
	if err != nil || withRevision != a {
		t.Fatal("transport revision changed clinical snapshot serialization")
	}
	b, err := snapshotSHA256(without)
	if err != nil || a == b {
		t.Fatal("generation audit did not bind the plan")
	}
	input.GrowthPlan.Source = ""
	if _, err := input.toStored(); err == nil || !strings.Contains(err.Error(), "growth_plan") {
		t.Fatal("missing plan provenance was not rejected at the API boundary")
	}
}

func TestRecordedGrowthPlanSavedAndInlineAssembly(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var input generateRequest
	if err := json.Unmarshal([]byte(`{"child_id":"TEST-PLAN-ASSEMBLY","display_name":"Synthetic child","date_of_birth":"2023-01-01","growth_plan":{"plan":"Original wording","recorded_by":"Dr Roy","source":"Source ID"}}`), &input); err != nil {
		t.Fatal(err)
	}
	inline, err := input.toStored()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, inline.ChildID) })
	if err := profile.SaveSelected(ctx, pool, inline, profile.Collections{}); err != nil {
		t.Fatal(err)
	}
	saved, err := profile.Load(ctx, pool, inline.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	var sections []book.Section
	for _, s := range []profile.Stored{inline, saved} {
		assembled, _, err := book.AssembleBook1(ctx, pool, s, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, section := range assembled.Sections {
			if section.BlockID == "B1-RECORDED-GROWTH-01" {
				sections = append(sections, section)
				found = true
			}
		}
		if !found {
			t.Fatal("assembled Book 1 omitted supplied plan")
		}
	}
	if !reflect.DeepEqual(sections[0].Rows, sections[1].Rows) {
		t.Fatal("saved and inline plan assembly differ")
	}
}

func TestRecordedGrowthPlanHTTPStorage(t *testing.T) {
	r, h := profileRouter(t)
	const id = "TEST-RECORDED-GROWTH-PLAN"
	ctx := context.Background()
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	request := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/profiles/"+id, strings.NewReader(body)))
		return rec
	}
	const seed = `{"date_of_birth":"2023-01-01","created_by":"test","growth_plan":{"target":"Recorded target with exact units","target_date":"2027-01-02","plan":"Recorded plan\nSecond line","recorded_by":"Supplied author","source":"Consultation note"}}`
	if rec := request("PUT", seed); rec.Code != 200 {
		t.Fatalf("seed: %d %s", rec.Code, rec.Body.String())
	}
	snapshot := func() string {
		var value string
		if err := h.pool.QueryRow(ctx, `SELECT row_to_json(p)::text FROM child_growth_plan p WHERE child_id=$1`, id).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	get := request("GET", "")
	if get.Code != 200 {
		t.Fatalf("GET: %d %s", get.Code, get.Body.String())
	}
	var decoded profileDetailsDTO
	if err := json.Unmarshal(get.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	want := &profile.GrowthPlan{Target: "Recorded target with exact units", TargetDate: "2027-01-02", Plan: "Recorded plan\nSecond line", RecordedBy: "Supplied author", Source: "Consultation note"}
	if !reflect.DeepEqual(decoded.GrowthPlan, want) || decoded.GrowthPlanRevision == "" {
		t.Fatalf("GET lost plan: %+v", decoded.GrowthPlan)
	}
	for _, body := range []string{
		`{"date_of_birth":"2023-01-01","created_by":"test"}`,
		`{"date_of_birth":"2023-01-01","created_by":"test","growth_plan":null}`,
		seed,
		get.Body.String(),
	} {
		if rec := request("PUT", body); rec.Code != 200 {
			t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
		}
		if snapshot() != before {
			t.Fatal("omitted or unchanged plan was rewritten")
		}
	}
	if rec := request("PUT", strings.Replace(seed, `"source":"Consultation note"`, `"source":""`, 1)); rec.Code != 400 {
		t.Fatalf("invalid plan status = %d", rec.Code)
	}
	if snapshot() != before {
		t.Fatal("invalid input mutated the plan")
	}
	withRevision := func(body, revision string) string {
		return strings.Replace(body, "{", `{"growth_plan_revision":"`+revision+`",`, 1)
	}
	changed := strings.Replace(seed, "Recorded target with exact units", "Updated recorded target", 1)
	for _, body := range []string{changed, withRevision(changed, profile.GrowthPlanRevision(nil)), withRevision(seed, profile.GrowthPlanRevision(nil))} {
		if rec := request("PUT", body); rec.Code != 409 {
			t.Fatalf("changed/no-token or explicit stale revision: %d %s", rec.Code, rec.Body.String())
		}
		if snapshot() != before {
			t.Fatal("conflicting replacement mutated the plan")
		}
	}
	oldRevision := decoded.GrowthPlanRevision
	if rec := request("PUT", withRevision(changed, oldRevision)); rec.Code != 200 {
		t.Fatalf("replacement with current revision: %d %s", rec.Code, rec.Body.String())
	}
	before = snapshot()
	for _, body := range []string{withRevision(seed, oldRevision), withRevision(changed, oldRevision)} {
		if rec := request("PUT", body); rec.Code != 409 {
			t.Fatalf("stale revision after replacement: %d %s", rec.Code, rec.Body.String())
		}
		if snapshot() != before {
			t.Fatal("stale revision mutated the replacement")
		}
	}
	get = request("GET", "")
	if err := json.Unmarshal(get.Body.Bytes(), &decoded); get.Code != 200 || err != nil || decoded.GrowthPlanRevision == oldRevision {
		t.Fatalf("replacement revision not refreshed: %d %v", get.Code, err)
	}
	if rec := request("PUT", `{"date_of_birth":"2023-01-01","created_by":"test","growth_plan":{}}`); rec.Code != 409 {
		t.Fatalf("clear without revision: %d %s", rec.Code, rec.Body.String())
	}
	if rec := request("PUT", `{"date_of_birth":"2023-01-01","created_by":"test","growth_plan_revision":"`+decoded.GrowthPlanRevision+`","growth_plan":{}}`); rec.Code != 200 {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body.String())
	}
	var count int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM child_growth_plan WHERE child_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatal("explicit clear did not remove plan")
	}
	if strings.Contains(request("GET", "").Body.String(), `"growth_plan"`) {
		t.Fatal("absent plan returned a placeholder")
	}
	if rec := request("PUT", seed); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if _, err := h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM child_growth_plan WHERE child_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatal("profile deletion left a growth plan")
	}
}
