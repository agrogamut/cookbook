package profile

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPartialProfileSaveWaitsForParentAndPreservesConcurrentHistory(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := Stored{ChildID: "TEST-PARTIAL-CONCURRENT", DateOfBirth: date("2023-11-18"), CreatedBy: "test"}
	if err := Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID)
	})
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM child_profile WHERE child_id=$1 FOR UPDATE`, s.ChildID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO child_growth_measurement(child_id,measured_on,weight_kg,measured_by) VALUES($1,'2026-11-17',12.345,'concurrent writer')`, s.ChildID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- SaveSelected(ctx, pool, s, Collections{}) }()
	for {
		var blocked bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("save completed before parent lock released: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := Load(ctx, pool, s.ChildID)
	if err != nil || len(got.Growth) != 1 || *got.Growth[0].WeightKg != 12.345 {
		t.Fatalf("concurrent history lost: %+v, %v", got.Growth, err)
	}
}

func TestPreciseGrowthReplacementRejectsConcurrentHistory(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := Stored{ChildID: "TEST-PRECISE-CONCURRENT", DisplayName: "Before", DateOfBirth: date("2023-11-18"), CreatedBy: "test", Growth: []GrowthMeasurement{{MeasuredOn: date("2026-11-17"), HeightCm: ptr(96.5), MeasuredBy: "original"}}}
	if err := Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID)
	})
	stale, err := Load(ctx, pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	stale.DisplayName = "Must roll back"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM child_profile WHERE child_id=$1 FOR UPDATE`, s.ChildID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE child_growth_measurement SET height_cm=96.543210987654321 WHERE child_id=$1`, s.ChildID); err != nil {
		t.Fatal(err)
	}
	var expected string
	if err := tx.QueryRow(ctx, `SELECT to_jsonb(g)::text FROM child_growth_measurement g WHERE child_id=$1`, s.ChildID).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- SaveSelectedWithGrowthRevision(ctx, pool, stale, Collections{Growth: true}) }()
	for {
		var blocked bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("replacement completed before lock release: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrGrowthConflict) {
		t.Fatalf("want conflict: %v", err)
	}
	var actual, name string
	if err := pool.QueryRow(ctx, `SELECT to_jsonb(g)::text,p.display_name FROM child_growth_measurement g JOIN child_profile p USING(child_id) WHERE child_id=$1`, s.ChildID).Scan(&actual, &name); err != nil {
		t.Fatal(err)
	}
	if actual != expected || name != "Before" {
		t.Fatalf("stale write changed row/parent: %s %s", actual, name)
	}
}

func TestProfileCollectionFailureRollsBackParentAndHistory(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := Stored{ChildID: "TEST-PARTIAL-ATOMIC", DisplayName: "Before", DateOfBirth: date("2023-11-18"), CreatedBy: "test", Growth: []GrowthMeasurement{{MeasuredOn: date("2026-11-17"), WeightKg: ptr(0.0), MeasuredBy: "test"}}}
	if err := Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID) })
	s.DisplayName = "After"
	s.Growth = nil
	s.Allergens = []DeclaredAllergen{{Group: "Peanut", Status: "invalid", Source: "parent_reported"}}
	if err := SaveSelected(ctx, pool, s, Collections{Growth: true, Allergens: true}); err == nil {
		t.Fatal("invalid status accepted")
	}
	got, err := Load(ctx, pool, s.ChildID)
	if err != nil || got.DisplayName != "Before" || len(got.Growth) != 1 || *got.Growth[0].WeightKg != 0 {
		t.Fatalf("failed write was not atomic: %+v, %v", got, err)
	}
}
