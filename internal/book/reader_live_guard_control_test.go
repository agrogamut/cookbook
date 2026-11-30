//go:build readerguardcheck

package book

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReaderLiveCheckoutRejectsWriteGrants(t *testing.T) {
	if os.Getenv("BOOK_READER_GUARD_CONTROL") != "1" {
		t.Fatal("isolated reader guard control requires explicit opt-in")
	}
	readerConfig, err := pgxpool.ParseConfig(os.Getenv("BOOK_READER_ASSEMBLY_DSN"))
	if err != nil {
		t.Fatal("invalid reader target")
	}
	adminConfig, err := pgxpool.ParseConfig(os.Getenv("BOOK_READER_CONTROL_ADMIN_DSN"))
	if err != nil || adminConfig.ConnConfig.Host != "127.0.0.1" || adminConfig.ConnConfig.User != "ci_fixture" ||
		adminConfig.ConnConfig.Database != "ci_reader" || readerConfig.ConnConfig.Database != "ci_reader" ||
		os.Getenv("BOOK_READER_ASSEMBLY_DATABASE") != "ci_reader" || adminConfig.ConnConfig.Port != readerConfig.ConnConfig.Port ||
		len(adminConfig.ConnConfig.Fallbacks) != 0 || readerConfig.ConnConfig.User != "ci_book_reader" {
		t.Fatal("control owner target differs from reader target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Fatal("control owner unavailable")
	}
	defer admin.Close()
	var database, cluster, superuser string
	if err := admin.QueryRow(ctx, `SELECT current_database(), (SELECT system_identifier::text FROM pg_control_system()), current_setting('is_superuser')`).Scan(&database, &cluster, &superuser); err != nil ||
		database != os.Getenv("BOOK_READER_ASSEMBLY_DATABASE") || cluster != os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID") || superuser != "on" {
		t.Fatal("control owner identity differs")
	}
	_, _, reader := readerLiveFixture(t)
	var owners, readers, others int
	err = admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE usename = 'ci_fixture'),
		count(*) FILTER (WHERE usename = 'ci_book_reader'),
		count(*) FILTER (WHERE usename NOT IN ('ci_fixture', 'ci_book_reader'))
		FROM pg_stat_activity WHERE backend_type = 'client backend'`).Scan(&owners, &readers, &others)
	if err != nil || owners != 1 || readers != 1 || others != 0 {
		t.Fatal("control fixture has unexpected client sessions")
	}
	checkout := func() error {
		check, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		conn, err := reader.Acquire(check)
		if err == nil {
			conn.Release()
		}
		return err
	}
	if err := checkout(); err != nil {
		t.Fatal("initial reader checkout failed")
	}
	for _, control := range []struct{ privilege, grantee string }{
		{"UPDATE (recipe_id)", "ci_book_reader"},
		{"MAINTAIN", "PUBLIC"},
	} {
		t.Run(control.privilege+"/"+control.grantee, func(t *testing.T) {
			grant := "GRANT " + control.privilege + " ON TABLE public.recipe_master TO " + control.grantee
			revoke := "REVOKE " + control.privilege + " ON TABLE public.recipe_master FROM " + control.grantee
			if _, err := admin.Exec(ctx, grant); err != nil {
				t.Fatal("control grant failed")
			}
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if _, err := admin.Exec(cleanup, revoke); err != nil {
					t.Error("control grant removal failed; owner must destroy fixture")
				}
			}()
			var granted bool
			query := "SELECT has_any_column_privilege('ci_book_reader', 'public.recipe_master', 'UPDATE')"
			if control.privilege == "MAINTAIN" {
				query = "SELECT has_table_privilege('ci_book_reader', 'public.recipe_master', 'MAINTAIN')"
			}
			if err := admin.QueryRow(ctx, query).Scan(&granted); err != nil || !granted {
				t.Fatal("control grant not effective")
			}
			if err := checkout(); err == nil || !strings.Contains(err.Error(), "reader assembly identity or role differs") {
				t.Fatal("reader checkout did not reject the grant through the identity and role guard")
			}
			if _, err := admin.Exec(ctx, revoke); err != nil {
				t.Fatal("control grant removal failed; owner must destroy fixture")
			}
			if err := admin.QueryRow(ctx, query).Scan(&granted); err != nil || granted {
				t.Fatal("control grant remains effective")
			}
			if err := checkout(); err != nil {
				t.Fatalf("reader checkout did not recover after %s was revoked", control.privilege)
			}
		})
	}
}
