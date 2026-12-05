package db

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestGrowthMetadataMigrationPreservesUnknownAndDecimals(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// A temporary shadow prevents the migration test from changing the public table.
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE child_growth_measurement(measurement_id bigint, weight_kg numeric, weight_for_age_z numeric, interpretation text, source text);
	INSERT INTO child_growth_measurement VALUES(1,12.345678901234567890,-1.234567890123456789,'verbatim','original source')`)
	if err != nil {
		t.Fatal(err)
	}
	var before, after string
	if err := tx.QueryRow(ctx, `SELECT to_jsonb(g)::text FROM child_growth_measurement g`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	sql, err := migrationFS.ReadFile("migrations/0057_growth_measurement_metadata.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	var position *string
	var edema *bool
	if err := tx.QueryRow(ctx, `SELECT (to_jsonb(g)-'measurement_position'-'edema')::text,measurement_position,edema FROM child_growth_measurement g`).Scan(&after, &position, &edema); err != nil {
		t.Fatal(err)
	}
	if before != after || position != nil || edema != nil {
		t.Fatal("migration changed original values or inferred metadata")
	}
}
