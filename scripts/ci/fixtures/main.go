package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/db"
	"github.com/madamgy/recipie/internal/enrich"
	"github.com/madamgy/recipie/internal/importer"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type fixture struct{ key, name, dsn string }

func targets(getenv func(string) string) ([]fixture, error) {
	for _, key := range []string{"GEMINI_API_KEY", "SUPABASE_SECRET_KEY", "RAZORPAY_KEY_ID", "RAZORPAY_KEY_SECRET", "RAZORPAY_WEBHOOK_SECRET"} {
		if getenv(key) != "" {
			return nil, fmt.Errorf("live credential must be absent: %s", key)
		}
	}
	items := []fixture{{key: "TEST_DATABASE_URL", name: "ci_legacy"}, {key: "CASE_SOURCE_TEST_DATABASE_URL", name: "ci_cases"}, {key: "PORTAL_TEST_DATABASE_URL", name: "ci_portal"}, {key: "BOOK_READER_ADMIN_DSN", name: "ci_reader"}}
	var port uint16
	var ownerPassword string
	for i := range items {
		item := &items[i]
		item.dsn = getenv(item.key)
		cfg, err := pgxpool.ParseConfig(item.dsn)
		if err != nil || item.dsn == "" {
			return nil, fmt.Errorf("missing or invalid fixture connection: %s", item.key)
		}
		if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != item.name || cfg.ConnConfig.User != "ci_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 || cfg.ConnConfig.Port == 0 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(cfg.ConnConfig.Password) {
			return nil, fmt.Errorf("unexpected fixture target: %s", item.key)
		}
		if port != 0 && (cfg.ConnConfig.Port != port || cfg.ConnConfig.Password != ownerPassword) {
			return nil, fmt.Errorf("fixture owner targets differ")
		}
		port = cfg.ConnConfig.Port
		ownerPassword = cfg.ConnConfig.Password
	}
	reader, err := pgxpool.ParseConfig(getenv("BOOK_READER_ASSEMBLY_DSN"))
	if err != nil || reader.ConnConfig.Host != "127.0.0.1" || reader.ConnConfig.Database != "ci_reader" ||
		reader.ConnConfig.User != "ci_book_reader" || reader.ConnConfig.Port != port || len(reader.ConnConfig.Fallbacks) != 0 ||
		!regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(reader.ConnConfig.Password) ||
		reader.ConnConfig.Password == ownerPassword ||
		getenv("BOOK_READER_ASSEMBLY_DATABASE") != "ci_reader" ||
		!regexp.MustCompile(`^[0-9]+$`).MatchString(getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")) {
		return nil, fmt.Errorf("unexpected reader target")
	}
	return items, nil
}

func run() error {
	items, err := targets(os.Getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := verifyReaderBootstrap(ctx, items[len(items)-1].dsn, os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
		return err
	}
	receipt := map[string]any{}
	for _, item := range items {
		if item.name == "ci_reader" {
			if err := verifyReaderBootstrap(ctx, item.dsn, os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
				return err
			}
		}
		pool, err := db.Connect(ctx, item.dsn)
		if err != nil {
			return fmt.Errorf("fixture connection failed: %s", item.key)
		}
		if item.name == "ci_legacy" || item.name == "ci_reader" {
			if _, err := importer.Run(ctx, pool, "data/provider"); err != nil {
				pool.Close()
				return fmt.Errorf("provider fixture: %w", err)
			}
			if _, err := enrich.Run(ctx, pool, "data/external"); err != nil {
				pool.Close()
				return fmt.Errorf("enrichment fixture: %w", err)
			}
		}
		if item.name == "ci_reader" {
			reader, err := pgxpool.ParseConfig(os.Getenv("BOOK_READER_ASSEMBLY_DSN"))
			if err != nil {
				pool.Close()
				return fmt.Errorf("invalid reader credentials")
			}
			var exists bool
			if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ci_book_reader')").Scan(&exists); err != nil || exists {
				pool.Close()
				return fmt.Errorf("reader role already exists or cannot be checked")
			}
			if err := createReaderRole(ctx, pool, reader.ConnConfig.Password); err != nil {
				pool.Close()
				return err
			}
			if err := verifyReader(ctx, os.Getenv("BOOK_READER_ASSEMBLY_DSN"), os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
				pool.Close()
				return err
			}
			if err := verifyReaderDefaultControl(ctx, pool, os.Getenv("BOOK_READER_ASSEMBLY_DSN"), os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
				pool.Close()
				return err
			}
			if err := verifyReader(ctx, os.Getenv("BOOK_READER_ASSEMBLY_DSN"), os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
				pool.Close()
				return err
			}
			if err := verifyReaderPrivilegeControls(ctx, pool); err != nil {
				pool.Close()
				return err
			}
			if err := verifyReaderIsolation(ctx, pool, os.Getenv("BOOK_READER_ASSEMBLY_DSN"), os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")); err != nil {
				pool.Close()
				return err
			}
		}
		var version int64
		var dirty bool
		if err := pool.QueryRow(ctx, "SELECT version,dirty FROM schema_migrations").Scan(&version, &dirty); err != nil {
			pool.Close()
			return err
		}
		pool.Close()
		if dirty {
			return fmt.Errorf("dirty migration state: %s", item.name)
		}
		receipt[item.name] = map[string]any{"migration": version, "dirty": dirty, "provider_enriched": item.name == "ci_legacy" || item.name == "ci_reader"}
	}
	return json.NewEncoder(os.Stdout).Encode(receipt)
}

func createReaderRole(ctx context.Context, admin *pgxpool.Pool, password string) error {
	tx, err := admin.Begin(ctx)
	if err != nil {
		return fmt.Errorf("reader role transaction unavailable")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if _, err := tx.Exec(ctx, "SELECT set_config('recipe.reader_password', $1, true)", password); err != nil {
		return fmt.Errorf("reader role credential setup failed")
	}
	if _, err := tx.Exec(ctx, `DO $role$ BEGIN EXECUTE format(
		'CREATE ROLE ci_book_reader LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION PASSWORD %L',
		current_setting('recipe.reader_password')); END $role$`); err != nil {
		return fmt.Errorf("reader role creation failed")
	}
	for _, statement := range []string{
		"ALTER ROLE ci_book_reader SET default_transaction_read_only = on",
		"REVOKE CREATE, TEMPORARY ON DATABASE ci_reader FROM PUBLIC",
		"REVOKE CREATE ON SCHEMA public FROM PUBLIC",
		"GRANT USAGE ON SCHEMA public TO ci_book_reader",
		"GRANT SELECT ON ALL TABLES IN SCHEMA public TO ci_book_reader",
		"GRANT EXECUTE ON FUNCTION pg_catalog.pg_control_system() TO ci_book_reader",
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("unable to establish restricted reader role")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("reader role transaction outcome uncertain; reconcile the owned cluster")
	}
	return nil
}

func verifyReaderBootstrap(ctx context.Context, dsn, expectedSystem string) error {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("reader identity connection failed")
	}
	defer pool.Close()
	var name, system, owner string
	var otherClients, objects, metadata int
	var roleExists bool
	err = pool.QueryRow(ctx, `SELECT current_database(), (SELECT system_identifier::text FROM pg_control_system()),
		(SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()),
		(SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()),
		(SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema' AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')),
		(SELECT count(*) FROM pg_namespace WHERE nspname NOT LIKE 'pg_%' AND nspname NOT IN ('information_schema', 'public')) +
		(SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_operator o JOIN pg_namespace n ON n.oid = o.oprnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_collation o JOIN pg_namespace n ON n.oid = o.collnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_conversion o JOIN pg_namespace n ON n.oid = o.connamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_opclass o JOIN pg_namespace n ON n.oid = o.opcnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_opfamily o JOIN pg_namespace n ON n.oid = o.opfnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_ts_config o JOIN pg_namespace n ON n.oid = o.cfgnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_ts_dict o JOIN pg_namespace n ON n.oid = o.dictnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_ts_parser o JOIN pg_namespace n ON n.oid = o.prsnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_ts_template o JOIN pg_namespace n ON n.oid = o.tmplnamespace WHERE n.nspname = 'public') +
		(SELECT count(*) FROM pg_extension WHERE extname <> 'plpgsql') +
		(SELECT CASE WHEN count(*) = 1 THEN 0 ELSE 1 END FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
		 WHERE e.extname = 'plpgsql' AND e.extversion = '1.0' AND n.nspname = 'pg_catalog' AND pg_get_userbyid(e.extowner) = 'ci_fixture') +
		(SELECT count(*) FROM pg_event_trigger) + (SELECT count(*) FROM pg_default_acl) +
		(SELECT count(*) FROM pg_foreign_server) + (SELECT count(*) FROM pg_foreign_data_wrapper) +
		(SELECT count(*) FROM pg_publication) + (SELECT count(*) FROM pg_subscription) +
		(SELECT count(*) FROM pg_largeobject_metadata) +
		(SELECT count(*) FROM pg_db_role_setting s JOIN pg_database d ON d.oid = s.setdatabase WHERE d.datname = current_database()) +
		(SELECT CASE WHEN count(*) = 1 THEN 0 ELSE 1 END FROM pg_namespace WHERE nspname = 'public') +
		(SELECT CASE WHEN nspowner = 'pg_database_owner'::regrole AND cardinality(nspacl) = 2 AND
		 nspacl @> ARRAY['pg_database_owner=UC/pg_database_owner'::aclitem, '=U/pg_database_owner'::aclitem] AND
		 nspacl <@ ARRAY['pg_database_owner=UC/pg_database_owner'::aclitem, '=U/pg_database_owner'::aclitem] THEN 0 ELSE 1 END
		 FROM pg_namespace WHERE nspname = 'public') +
		(SELECT CASE WHEN datacl IS NULL THEN 0 ELSE 1 END FROM pg_database WHERE datname = current_database()) +
		(SELECT count(*) FROM pg_stat_activity WHERE usename = 'ci_book_reader'),
		EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ci_book_reader')`).Scan(&name, &system, &owner, &otherClients, &objects, &metadata, &roleExists)
	if err != nil || name != "ci_reader" || system != expectedSystem || owner != "ci_fixture" || otherClients != 0 || objects != 0 || metadata != 0 || roleExists {
		return fmt.Errorf("reader bootstrap identity or empty fixture differs")
	}
	return nil
}

const readerWritePredicate = `has_database_privilege(current_user, current_database(), 'CREATE,TEMP') OR
	EXISTS (SELECT 1 FROM pg_namespace n WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema'
		AND has_schema_privilege(current_user, n.oid, 'CREATE')) OR
	EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
		AND (has_table_privilege(current_user, c.oid, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER,MAINTAIN')
			OR has_any_column_privilege(current_user, c.oid, 'INSERT,UPDATE,REFERENCES'))) OR
	EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema' AND c.relkind = 'S'
		AND has_sequence_privilege(current_user, c.oid, 'USAGE,UPDATE'))`

var errReaderDefaultMismatch = errors.New("reader role default is not read-only")

func readerDefault(ctx context.Context, dsn string) (string, string, bool, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return "", "", false, fmt.Errorf("reader connection configuration invalid")
	}
	plainConfig := config.ConnConfig.Copy()
	delete(plainConfig.RuntimeParams, "default_transaction_read_only")
	plain, err := pgx.ConnectConfig(ctx, plainConfig)
	if err != nil {
		return "", "", false, fmt.Errorf("reader default connection unavailable")
	}
	var defaultMode, mode string
	var configuredDefault bool
	err = plain.QueryRow(ctx, `SELECT current_setting('transaction_read_only'),
		current_setting('default_transaction_read_only'),
		EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user AND rolconfig @> ARRAY['default_transaction_read_only=on'])`).Scan(
		&mode, &defaultMode, &configuredDefault)
	closeErr := plain.Close(ctx)
	if err != nil || closeErr != nil {
		return "", "", false, fmt.Errorf("reader role default check unavailable")
	}
	return mode, defaultMode, configuredDefault, nil
}

func verifyReader(ctx context.Context, dsn, expectedSystem string) error {
	mode, defaultMode, configuredDefault, err := readerDefault(ctx, dsn)
	if err != nil {
		return fmt.Errorf("reader role default check unavailable: %w", err)
	}
	if mode != "on" || defaultMode != "on" || !configuredDefault {
		return errReaderDefaultMismatch
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("reader connection configuration invalid")
	}
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return fmt.Errorf("reader connection unavailable")
	}
	defer pool.Close()
	var name, system string
	var superuser, writable, member bool
	var recipes, ingredients, blocks int
	var version int64
	var dirty bool
	err = pool.QueryRow(ctx, `SELECT current_database(), (SELECT system_identifier::text FROM pg_control_system()),
		current_setting('transaction_read_only'), current_setting('default_transaction_read_only'),
		current_setting('is_superuser') = 'on',
		EXISTS (SELECT 1 FROM pg_auth_members WHERE member = current_user::regrole), `+readerWritePredicate+`,
		(SELECT count(*) FROM recipe_master), (SELECT count(*) FROM ingredient_master),
		(SELECT count(*) FROM book1_content_block), version, dirty FROM schema_migrations`).Scan(
		&name, &system, &mode, &defaultMode, &superuser, &member, &writable, &recipes, &ingredients, &blocks, &version, &dirty)
	if err != nil || name != "ci_reader" || system != expectedSystem || mode != "on" || defaultMode != "on" ||
		superuser || member || writable || recipes != 940 || ingredients != 406 || blocks != 32 || version != 54 || dirty {
		return fmt.Errorf("reader identity, privileges or source fixture differs")
	}
	return nil
}

func verifyReaderDefaultControl(ctx context.Context, admin *pgxpool.Pool, dsn, expectedSystem string) (result error) {
	if _, err := admin.Exec(ctx, "ALTER ROLE ci_book_reader RESET default_transaction_read_only"); err != nil {
		return fmt.Errorf("reader role default reset outcome uncertain; reconcile the owned cluster")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "ALTER ROLE ci_book_reader SET default_transaction_read_only = on"); err != nil {
			result = errors.Join(result, fmt.Errorf("reader role default restore outcome uncertain; reconcile the owned cluster"))
		}
	}()
	mode, defaultMode, configuredDefault, err := readerDefault(ctx, dsn)
	if err != nil || mode != "off" || defaultMode != "off" || configuredDefault {
		return fmt.Errorf("reader role default reset control did not take effect")
	}
	if err := verifyReader(ctx, dsn, expectedSystem); !errors.Is(err, errReaderDefaultMismatch) {
		return fmt.Errorf("reader role default reset was not rejected")
	}
	return nil
}

func verifyReaderPrivilegeControls(ctx context.Context, admin *pgxpool.Pool) error {
	tx, err := admin.Begin(ctx)
	if err != nil {
		return fmt.Errorf("reader privilege control transaction unavailable")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	for _, privilege := range []string{"MAINTAIN", "INSERT (recipe_id)", "UPDATE (recipe_id)", "REFERENCES (recipe_id)"} {
		for _, grantee := range []string{"ci_book_reader", "PUBLIC"} {
			if _, err := tx.Exec(ctx, "GRANT "+privilege+" ON TABLE public.recipe_master TO "+grantee); err != nil {
				return fmt.Errorf("reader privilege control grant failed")
			}
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE ci_book_reader"); err != nil {
				return fmt.Errorf("reader privilege control role failed")
			}
			var writable bool
			err := tx.QueryRow(ctx, "SELECT "+readerWritePredicate).Scan(&writable)
			if err != nil || !writable {
				return fmt.Errorf("reader privilege control did not refuse a write grant")
			}
			if _, err := tx.Exec(ctx, "RESET ROLE"); err != nil {
				return fmt.Errorf("reader privilege control role reset failed")
			}
			if _, err := tx.Exec(ctx, "REVOKE "+privilege+" ON TABLE public.recipe_master FROM "+grantee); err != nil {
				return fmt.Errorf("reader privilege control revoke failed")
			}
		}
	}
	if err := tx.Rollback(ctx); err != nil {
		return fmt.Errorf("reader privilege control rollback failed")
	}
	return nil
}

func verifyReaderIsolation(ctx context.Context, admin *pgxpool.Pool, dsn, expectedSystem string) (result error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("reader isolation probe identity unavailable")
	}
	name := "ci_reader_hba_" + hex.EncodeToString(random[:])
	var exists bool
	var cluster string
	var otherClients int
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1), (SELECT system_identifier::text FROM pg_control_system()), (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND pid <> pg_backend_pid())", name).Scan(&exists, &cluster, &otherClients); err != nil || exists || cluster != expectedSystem || otherClients != 0 {
		return fmt.Errorf("reader isolation probe database is not available")
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		return fmt.Errorf("unable to create reader isolation probe %s; reconcile the owned cluster", name)
	}
	var oid, owner string
	if err := admin.QueryRow(ctx, "SELECT oid::text, pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1", name).Scan(&oid, &owner); err != nil || owner != "ci_fixture" {
		return fmt.Errorf("unable to establish reader isolation probe %s identity; reconcile the owned cluster", name)
	}
	defer func() {
		inspection, cancelInspection := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelInspection()
		var actualOID, actualOwner, actualCluster string
		var clients int
		err := admin.QueryRow(inspection, "SELECT oid::text, pg_get_userbyid(datdba), (SELECT system_identifier::text FROM pg_control_system()), (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()) FROM pg_database WHERE datname = $1", name).Scan(&actualOID, &actualOwner, &actualCluster, &clients)
		if err != nil || actualOID != oid || actualOwner != owner || actualCluster != expectedSystem || clients != 0 {
			result = errors.Join(result, fmt.Errorf("reader isolation probe %s identity changed; reconcile the owned cluster", name))
			return
		}
		cleanup, cancelCleanup := context.WithTimeout(context.Background(), readerProbeDropTimeout)
		defer cancelCleanup()
		if _, err := admin.Exec(cleanup, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			result = errors.Join(result, readerProbeDropError(name, err))
		}
	}()
	for _, database := range []string{"postgres", "template1", "ci_legacy", "ci_cases", "ci_portal", name} {
		config, err := pgx.ParseConfig(dsn)
		if err != nil {
			return fmt.Errorf("reader isolation connection configuration invalid")
		}
		config.Database = database
		conn, err := pgx.ConnectConfig(ctx, config)
		if conn != nil {
			_ = conn.Close(ctx)
		}
		var pgError *pgconn.PgError
		if !errors.As(err, &pgError) || pgError.Code != "28000" || !strings.Contains(pgError.Message, "pg_hba.conf rejects connection") {
			return fmt.Errorf("reader isolation policy did not reject another fixture database")
		}
	}
	return nil
}

const readerProbeDropTimeout = 60 * time.Second

func readerProbeDropError(name string, err error) error {
	var timeout net.Error
	var pgError *pgconn.PgError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return fmt.Errorf("reader isolation probe %s removal timed out; reconcile the owned cluster", name)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("reader isolation probe %s removal was canceled; reconcile the owned cluster", name)
	case errors.As(err, &pgError) && regexp.MustCompile(`^[0-9A-Z]{5}$`).MatchString(pgError.Code):
		return fmt.Errorf("reader isolation probe %s removal failed with SQLSTATE %s; reconcile the owned cluster", name, pgError.Code)
	default:
		return fmt.Errorf("reader isolation probe %s removal failed with a connection or driver error; reconcile the owned cluster", name)
	}
}
