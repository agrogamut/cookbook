package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func migrationScratch(t *testing.T) (string, *pgx.Conn) {
	t.Helper()
	dsn := os.Getenv("BOOK_MIGRATION_TEST_DATABASE_URL")
	base := "/recipe_migration_test"
	if dsn == "" {
		dsn, base = os.Getenv("CASE_SOURCE_TEST_DATABASE_URL"), "/ci_cases"
	}
	if dsn == "" {
		t.Skip("BOOK_MIGRATION_TEST_DATABASE_URL and CASE_SOURCE_TEST_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || u.Path != base || u.RawQuery != "sslmode=disable" {
		t.Fatal("migration tests require an explicit loopback recipe_migration_test database")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	name := fmt.Sprintf("recipe_upgrade_%d_%d", os.Getpid(), time.Now().UnixNano())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u.Path = "/" + name
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	return u.String(), conn
}

func migrationBaseline(t *testing.T, conn *pgx.Conn, version int) {
	t.Helper()
	files, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		n, err := strconv.Atoi(strings.SplitN(f.Name(), "_", 2)[0])
		if err != nil || n > version || !strings.HasSuffix(f.Name(), ".up.sql") {
			continue
		}
		migrationSQL(t, conn, f.Name())
	}
	_, err = conn.Exec(context.Background(), fmt.Sprintf("CREATE TABLE schema_migrations(version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL); INSERT INTO schema_migrations VALUES(%d,false)", version))
	if err != nil {
		t.Fatal(err)
	}
}

func migrationSQL(t *testing.T, conn *pgx.Conn, name string) {
	t.Helper()
	data, err := migrationFS.ReadFile("migrations/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(context.Background(), string(data)); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func migrationRows(t *testing.T, conn *pgx.Conn) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := conn.Query(ctx, `SELECT schemaname,tablename FROM pg_tables WHERE schemaname IN ('public','app_private') AND tablename <> 'schema_migrations' ORDER BY 1,2`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var schema, table string
		if err := rows.Scan(&schema, &table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, pgx.Identifier{schema, table}.Sanitize())
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	out := map[string]string{}
	for _, table := range tables {
		var digest string
		if err := conn.QueryRow(ctx, `SELECT count(*)::text || ':' || md5(COALESCE(string_agg(row_to_json(t)::text,'' ORDER BY row_to_json(t)::text),'')) FROM `+table+` t`).Scan(&digest); err != nil {
			t.Fatal(err)
		}
		out[table] = digest
	}
	return out
}

func TestBookMigrationUpgrade(t *testing.T) {
	latest := 0
	files, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".up.sql") {
			continue
		}
		version, err := strconv.Atoi(strings.SplitN(file.Name(), "_", 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		latest = max(latest, version)
	}
	for _, mode := range []string{"clean", "populated-main"} {
		t.Run(mode, func(t *testing.T) {
			dsn, conn := migrationScratch(t)
			before := map[string]string{}
			var otherGaps string
			if mode == "populated-main" {
				migrationBaseline(t, conn, 48)
				if _, err := conn.Exec(context.Background(), migrationPortalFixture); err != nil {
					t.Fatal(err)
				}
				before = migrationRows(t, conn)
				otherGaps = migrationOtherGapRows(t, conn)
			}
			for range 2 {
				if err := Migrate(dsn); err != nil {
					t.Fatal(err)
				}
			}
			after := migrationRows(t, conn)
			for table, digest := range before {
				if table == (pgx.Identifier{"public", "gap_register"}).Sanitize() {
					if got := migrationOtherGapRows(t, conn); got != otherGaps {
						t.Error("upgrade changed gaps other than GAP-017")
					}
					continue
				}
				if after[table] != digest {
					t.Errorf("upgrade changed existing rows in %s", table)
				}
			}
			for _, table := range []string{"case_source_archive", "case_source_recipe_revision", "case_source_locale_text", "case_source_recipe_policy"} {
				if _, ok := after[pgx.Identifier{"public", table}.Sanitize()]; !ok {
					t.Errorf("missing integrated table %s", table)
				}
			}
			for _, table := range []string{"family_access_grant", "doctor_ledger", "payment_refund", "refund_decision"} {
				if _, ok := after[pgx.Identifier{"app_private", table}.Sanitize()]; !ok {
					t.Errorf("missing private table %s", table)
				}
			}
			var version int
			var dirty bool
			if err := conn.QueryRow(context.Background(), "SELECT version,dirty FROM schema_migrations").Scan(&version, &dirty); err != nil || version != latest || dirty {
				t.Fatalf("migration state=%d dirty=%v: %v", version, dirty, err)
			}
			var description string
			var count *int
			if err := conn.QueryRow(context.Background(), `SELECT description,affected_rows FROM gap_register WHERE gap_id='GAP-017'`).Scan(&description, &count); err != nil || count == nil || *count != 0 || !strings.Contains(description, "Catalogue-only tags, fallback ingredient matches and current case-source policies are reported separately") {
				t.Fatalf("GAP-017 metadata on empty provider fixture: %q %v %v", description, count, err)
			}
			t.Logf("version=%d dirty=%v existing tables preserved=%d", version, dirty, len(before))
		})
	}
}

func migrationOtherGapRows(t *testing.T, conn *pgx.Conn) string {
	t.Helper()
	var digest string
	if err := conn.QueryRow(context.Background(), `SELECT count(*)::text || ':' || md5(COALESCE(string_agg(row_to_json(t)::text,'' ORDER BY gap_id),'')) FROM gap_register t WHERE gap_id <> 'GAP-017'`).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestBookGenerationMigrationLegacy(t *testing.T) {
	dsn, conn := migrationScratch(t)
	ctx := context.Background()
	migrationBaseline(t, conn, 53)
	if _, err := conn.Exec(ctx, migrationPortalFixture); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO public.child_profile(child_id,date_of_birth,created_by)
		VALUES ('legacy-child','2022-05-01','migration-test');
		UPDATE app_private.consultation_registration SET child_id='legacy-child'
		WHERE id='00000000-0000-0000-0000-000000000002';
		INSERT INTO app_private.book_release(registration_id,child_id,book,pdf,status,generated_by,approved_by,decided_at)
		VALUES ('00000000-0000-0000-0000-000000000002','legacy-child','book1',convert_to('legacy-pdf','UTF8'),'approved',
		'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001',now())`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	var unpaired bool
	var pdf, status string
	if err := conn.QueryRow(ctx, `SELECT generation_id IS NULL,convert_from(pdf,'UTF8'),status FROM app_private.book_release
		WHERE child_id='legacy-child'`).Scan(&unpaired, &pdf, &status); err != nil {
		t.Fatal(err)
	}
	if !unpaired || pdf != "legacy-pdf" || status != "approved" {
		t.Fatalf("legacy row changed: unpaired=%v pdf=%q status=%q", unpaired, pdf, status)
	}
	var generationID string
	if err := conn.QueryRow(ctx, `INSERT INTO app_private.book_generation(registration_id,child_id)
		VALUES ('00000000-0000-0000-0000-000000000002','legacy-child') RETURNING id`).Scan(&generationID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `UPDATE app_private.book_release SET generation_id=$1 WHERE child_id='legacy-child'`, generationID); err == nil {
		t.Fatal("legacy release was silently assigned a generation")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO app_private.book_release(registration_id,child_id,book,pdf,generated_by,generation_id)
		VALUES ('00000000-0000-0000-0000-000000000002','legacy-child','book1',convert_to('new-book1','UTF8'),'00000000-0000-0000-0000-000000000001',$1),
		('00000000-0000-0000-0000-000000000002','legacy-child','book2',convert_to('new-book2','UTF8'),'00000000-0000-0000-0000-000000000001',$1)`, generationID); err != nil {
		t.Fatal(err)
	}
	migrationSQL(t, conn, "0054_book_release_generation.down.sql")
	if err := conn.QueryRow(ctx, `SELECT convert_from(pdf,'UTF8'),status FROM app_private.book_release
		WHERE child_id='legacy-child' AND pdf=convert_to('legacy-pdf','UTF8')`).Scan(&pdf, &status); err != nil {
		t.Fatal(err)
	}
	if pdf != "legacy-pdf" || status != "approved" {
		t.Fatalf("rollback changed legacy release: pdf=%q status=%q", pdf, status)
	}
	var releaseCount int
	var generationTableGone bool
	if err := conn.QueryRow(ctx, `SELECT count(*),to_regclass('app_private.book_generation') IS NULL
		FROM app_private.book_release WHERE child_id='legacy-child'`).Scan(&releaseCount, &generationTableGone); err != nil {
		t.Fatal(err)
	}
	if releaseCount != 3 || !generationTableGone {
		t.Fatalf("rollback retained %d releases; generation table removed=%v", releaseCount, generationTableGone)
	}
}

func TestBookMigrationRefusesOldHistory(t *testing.T) {
	for version := 45; version <= 49; version++ {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			dsn, conn := migrationScratch(t)
			migrationBaseline(t, conn, 44)
			files, err := migrationFS.ReadDir("migrations")
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, file := range files {
				n, _ := strconv.Atoi(strings.SplitN(file.Name(), "_", 2)[0])
				if n >= 49 && n <= version+4 && strings.HasSuffix(file.Name(), ".up.sql") {
					names = append(names, file.Name())
				}
			}
			sort.Strings(names)
			for _, name := range names {
				migrationSQL(t, conn, name)
			}
			if _, err := conn.Exec(context.Background(), `UPDATE schema_migrations SET version=$1`, version); err != nil {
				t.Fatal(err)
			}
			before := migrationRows(t, conn)
			if err := Migrate(dsn); err == nil || !strings.Contains(err.Error(), "conflicting book-only migration history") {
				t.Fatalf("old history not refused: %v", err)
			}
			if !reflect.DeepEqual(before, migrationRows(t, conn)) {
				t.Fatal("refused upgrade changed tables or rows")
			}
			var got int
			var dirty bool
			if err := conn.QueryRow(context.Background(), "SELECT version,dirty FROM schema_migrations").Scan(&got, &dirty); err != nil || got != version || dirty {
				t.Fatal("refused upgrade changed migration history")
			}
		})
	}
}

const migrationPortalFixture = `
INSERT INTO app_private.staff_account(id,name,email,role) VALUES ('00000000-0000-0000-0000-000000000001','Synthetic doctor','migration@example.invalid','doctor');
INSERT INTO app_private.consultation_registration(id,token_hash,guardian_name,child_name,date_of_birth,phone,assigned_doctor_id,guardian_description)
VALUES ('00000000-0000-0000-0000-000000000002','fixture','Synthetic guardian','Synthetic child','2024-01-01','+910000000001','00000000-0000-0000-0000-000000000001','Retain recorded description');
INSERT INTO app_private.family_access_grant(registration_id,token_hash,expires_at,issued_by)
VALUES ('00000000-0000-0000-0000-000000000002','access-fixture','2030-01-01','00000000-0000-0000-0000-000000000001');
INSERT INTO app_private.appointment(id,registration_id,doctor_id,starts_at,ends_at,mode,status,requested_by,meeting_url,earning_doctor_id,earning_paise,earning_policy)
VALUES ('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001','2026-01-01 10:00Z','2026-01-01 10:30Z','specific_doctor','confirmed','00000000-0000-0000-0000-000000000002','https://example.invalid/meeting','00000000-0000-0000-0000-000000000001',100000,'fixed-v1');
INSERT INTO app_private.consultation_order(id,registration_id,appointment_id,amount_paise,currency,payment_id,status,refunded_paise,base_paise,tax_paise,tax_bps,tax_policy)
VALUES ('order-fixture','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003',295000,'INR','payment-fixture','partially_refunded',10000,250000,45000,1800,'owner-18-v1');
INSERT INTO app_private.payment_refund(id,order_id,payment_id,amount_paise,provider_created_at) VALUES ('refund-fixture','order-fixture','payment-fixture',10000,now());
INSERT INTO app_private.refund_decision(refund_id,actor_id,adjustment_paise,earning_before_paise,explanation) VALUES ('refund-fixture','00000000-0000-0000-0000-000000000001',1000,100000,'Synthetic partial adjustment');
INSERT INTO app_private.doctor_ledger(doctor_id,kind,amount_paise,appointment_id,order_id,payment_id,reason,refund_id) VALUES
('00000000-0000-0000-0000-000000000001','earning',100000,'00000000-0000-0000-0000-000000000003','order-fixture','payment-fixture','Synthetic earning',NULL),
('00000000-0000-0000-0000-000000000001','refund_adjustment',-1000,'00000000-0000-0000-0000-000000000003','order-fixture','payment-fixture','Synthetic adjustment','refund-fixture');
UPDATE app_private.consultation_settings SET amount_paise=250000,doctor_earning_paise=100000;
`
