package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/profile"
)

func TestRecordedGrowthPlanProductionRouteAccess(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	staff := func() (string, string) {
		t.Helper()
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			t.Fatal(err)
		}
		token := hex.EncodeToString(secret)
		hash := sha256.Sum256([]byte(token))
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO app_private.staff_account(id,name,email,role) VALUES(gen_random_uuid(),'Synthetic growth staff',$1,'doctor') RETURNING id`, token+"@example.invalid").Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM app_private.staff_account WHERE id=$1`, id) })
		if _, err := pool.Exec(ctx, `INSERT INTO app_private.staff_session(token_hash,staff_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, hex.EncodeToString(hash[:]), id); err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	assignedID, assigned := staff()
	_, unassigned := staff()
	s := profile.Stored{ChildID: "TEST-PLAN-ROUTE-" + assignedID, DateOfBirth: time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), CreatedBy: assignedID,
		GrowthPlan: &profile.GrowthPlan{Plan: "Private recorded wording", RecordedBy: "Supplied author", Source: "Original note"}}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID) })
	if err := profile.SaveSelected(ctx, pool, s, profile.Collections{}); err != nil {
		t.Fatal(err)
	}
	var registration string
	if err := pool.QueryRow(ctx, `INSERT INTO app_private.consultation_registration(token_hash,guardian_name,child_name,date_of_birth,phone,child_id,assigned_doctor_id) VALUES($1,'Synthetic Guardian','Synthetic Child',$2,'+919999990061',$3,$4) RETURNING id`, assignedID, s.DateOfBirth, s.ChildID, assignedID).Scan(&registration); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM app_private.consultation_registration WHERE id=$1`, registration)
	})
	router := NewRouter(pool, aidraft.Disabled)
	body := fmt.Sprintf(`{"date_of_birth":"2023-01-01","growth_plan_revision":%q,"growth_plan":{"plan":"Changed private wording","recorded_by":"Supplied author","source":"Original note"}}`, profile.GrowthPlanRevision(s.GrowthPlan))
	for _, tc := range []struct {
		name, token string
		status      int
	}{{"unauthenticated", "", 401}, {"unassigned", unassigned, 404}, {"assigned", assigned, 200}} {
		for _, method := range []string{"GET", "PUT"} {
			req := httptest.NewRequest(method, "/api/profiles/"+s.ChildID, strings.NewReader(body))
			req.Header.Set("X-Madamgy-Request", "1")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("%s %s: %d %s", tc.name, method, rec.Code, rec.Body.String())
			}
			if tc.status != 200 && strings.Contains(rec.Body.String(), "wording") {
				t.Fatal("denied request exposed recorded plan")
			}
			if tc.status == 200 && !strings.Contains(rec.Body.String(), "growth_plan") {
				t.Fatal("authorized response omitted plan")
			}
		}
	}
	var actor, saved string
	if err := pool.QueryRow(ctx, `SELECT updated_by,plan FROM child_growth_plan WHERE child_id=$1`, s.ChildID).Scan(&actor, &saved); err != nil || actor != assignedID || saved != "Changed private wording" {
		t.Fatalf("authorized update: actor=%s plan=%q error=%v", actor, saved, err)
	}
}
