package db

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestRecordedGrowthPlanMigration(t *testing.T) {
	dsn, conn := migrationScratch(t)
	ctx := context.Background()
	migrationBaseline(t, conn, 54)
	if _, err := conn.Exec(ctx, `INSERT INTO child_profile(child_id,date_of_birth,created_by)
		VALUES ('growth-plan-upgrade','2023-01-01','migration-test');
		INSERT INTO child_growth_measurement(child_id,measured_on,weight_kg,measured_by)
		VALUES ('growth-plan-upgrade','2026-01-01',12.5001,'migration-test')`); err != nil {
		t.Fatal(err)
	}
	before := migrationRows(t, conn)
	otherGaps := migrationOtherGapRows(t, conn)
	protectedGap := func() string {
		t.Helper()
		var value string
		if err := conn.QueryRow(ctx, `SELECT (to_jsonb(g)-ARRAY['area','source_table','source_column','description','affected_rows','measured_by','ui_behaviour','resolution_path'])::text FROM gap_register g WHERE gap_id='GAP-017'`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	growthRows := func() string {
		t.Helper()
		var value string
		if err := conn.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(value ORDER BY value),'[]'::jsonb)::text FROM (SELECT to_jsonb(g)-'measurement_position'-'edema' AS value FROM child_growth_measurement g) rows`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	gapBefore, growthBefore := protectedGap(), growthRows()
	for range 2 {
		if err := Migrate(dsn); err != nil {
			t.Fatal(err)
		}
	}
	after := migrationRows(t, conn)
	for table, digest := range before {
		if table == (pgx.Identifier{"public", "gap_register"}).Sanitize() {
			if migrationOtherGapRows(t, conn) != otherGaps || protectedGap() != gapBefore {
				t.Fatal("migration changed unrelated gap rows or GAP-017 fields")
			}
			var description string
			var count *int
			if err := conn.QueryRow(ctx, `SELECT description,affected_rows FROM gap_register WHERE gap_id='GAP-017'`).Scan(&description, &count); err != nil || count == nil || *count != 0 || !strings.Contains(description, "Catalogue-only tags, fallback ingredient matches and current case-source policies are reported separately") {
				t.Fatalf("GAP-017 metadata on empty provider fixture: %q %v %v", description, count, err)
			}
			continue
		}
		if table == (pgx.Identifier{"public", "child_growth_measurement"}).Sanitize() {
			var inferred int
			if err := conn.QueryRow(ctx, `SELECT count(*) FROM child_growth_measurement WHERE measurement_position IS NOT NULL OR edema IS NOT NULL`).Scan(&inferred); err != nil || inferred != 0 || growthRows() != growthBefore {
				t.Fatalf("migration changed recorded growth or inferred metadata: %d %v", inferred, err)
			}
			continue
		}
		if after[table] != digest {
			t.Fatalf("migration changed %s", table)
		}
	}
	var count int
	var secured bool
	if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM child_growth_plan), relrowsecurity
		FROM pg_class WHERE oid='child_growth_plan'::regclass`).Scan(&count, &secured); err != nil || count != 0 || !secured {
		t.Fatalf("migration synthesized records or omitted access protection: %d %v %v", count, secured, err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO child_growth_plan(child_id,plan,recorded_by,source,updated_by)
		VALUES ('growth-plan-upgrade','Recorded plan only','Supplied author','Original note','migration-test')`); err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	appRole := pgx.Identifier{fmt.Sprintf("growth_plan_app_%d", time.Now().UnixNano())}.Sanitize()
	for _, query := range []string{"CREATE ROLE " + appRole + " NOLOGIN NOSUPERUSER NOBYPASSRLS", "GRANT USAGE ON SCHEMA public TO " + appRole, "ALTER TABLE child_growth_plan OWNER TO " + appRole} {
		if _, err := tx.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	app, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Exec(ctx, "SET LOCAL ROLE "+appRole); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Exec(ctx, `UPDATE child_growth_plan SET plan='Application owner update' WHERE child_id='growth-plan-upgrade'`); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := app.QueryRow(ctx, `SELECT plan FROM child_growth_plan WHERE child_id='growth-plan-upgrade'`).Scan(&plan); err != nil || plan != "Application owner update" {
		t.Fatalf("application owner access: %q %v", plan, err)
	}
	if err := app.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	migrationSQL(t, conn, "0055_recorded_growth_plan.down.sql")
	delete(after, (pgx.Identifier{"public", "child_growth_plan"}).Sanitize())
	if !reflect.DeepEqual(after, migrationRows(t, conn)) {
		t.Fatal("rollback changed existing profile or measurement data")
	}
}

func TestRecordedGrowthPlanMigrationBrowserAccess(t *testing.T) {
	_, conn := migrationScratch(t)
	ctx := context.Background()
	migrationBaseline(t, conn, 54)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	roles := []string{"anon", "authenticated"}
	for _, role := range roles {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)`, role).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			if _, err := tx.Exec(ctx, "CREATE ROLE "+pgx.Identifier{role}.Sanitize()+" NOLOGIN NOSUPERUSER NOBYPASSRLS"); err != nil {
				t.Fatal(err)
			}
		}
		var bypass bool
		if err := tx.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=$1`, role).Scan(&bypass); err != nil || bypass {
			t.Fatalf("browser fixture role %s must not bypass RLS: %v", role, err)
		}
		if _, err := tx.Exec(ctx, "GRANT USAGE ON SCHEMA public TO "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		`ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT ALL ON TABLES TO PUBLIC, anon, authenticated`,
		`CREATE TABLE growth_plan_acl_control (value text)`,
		`INSERT INTO child_profile(child_id,date_of_birth,created_by) VALUES ('growth-plan-access','2023-01-01','migration-test')`,
	} {
		if _, err := tx.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	data, err := migrationFS.ReadFile("migrations/0055_recorded_growth_plan.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, string(data)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO child_growth_plan(child_id,plan,recorded_by,source,updated_by)
		VALUES ('growth-plan-access','Protected wording','Recorded author','Recorded source','migration-test')`); err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			var control, protected bool
			if err := tx.QueryRow(ctx, `SELECT has_table_privilege($1,'growth_plan_acl_control',$2),
				has_table_privilege($1,'child_growth_plan',$2)`, role, privilege).Scan(&control, &protected); err != nil || !control || protected {
				t.Fatalf("%s %s default grant/revocation: control=%v protected=%v err=%v", role, privilege, control, protected, err)
			}
		}
		insert := `INSERT INTO child_growth_plan(child_id,plan,recorded_by,source,updated_by)
			VALUES ('growth-plan-access','Forbidden change','Recorded author','Recorded source','browser')`
		for _, query := range []string{`SELECT plan FROM child_growth_plan`, insert,
			`UPDATE child_growth_plan SET plan='Forbidden change'`, `DELETE FROM child_growth_plan`} {
			browser, err := tx.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := browser.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{role}.Sanitize()); err != nil {
				t.Fatal(err)
			}
			_, err = browser.Exec(ctx, query)
			var denied *pgconn.PgError
			if !errors.As(err, &denied) || denied.Code != "42501" || !strings.Contains(denied.Message, "permission denied for table child_growth_plan") {
				t.Fatalf("%s table privilege denial: %v", role, err)
			}
			if err := browser.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(ctx, "GRANT SELECT,INSERT,UPDATE,DELETE ON child_growth_plan TO "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		browser, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := browser.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := browser.QueryRow(ctx, `SELECT count(*) FROM child_growth_plan`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s RLS exposed %d rows: %v", role, count, err)
		}
		for _, query := range []string{`UPDATE child_growth_plan SET plan='Forbidden change'`, `DELETE FROM child_growth_plan`} {
			result, err := browser.Exec(ctx, query)
			if err != nil || result.RowsAffected() != 0 {
				t.Fatalf("%s RLS allowed a change: %v %v", role, result, err)
			}
		}
		_, err = browser.Exec(ctx, insert)
		var denied *pgconn.PgError
		if !errors.As(err, &denied) || denied.Code != "42501" || !strings.Contains(denied.Message, "row-level security policy") {
			t.Fatalf("%s RLS insert denial: %v", role, err)
		}
		if err := browser.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var plan string
	if err := tx.QueryRow(ctx, `SELECT plan FROM child_growth_plan WHERE child_id='growth-plan-access'`).Scan(&plan); err != nil || plan != "Protected wording" {
		t.Fatalf("denied browser operations changed the recorded plan: %q %v", plan, err)
	}
}
