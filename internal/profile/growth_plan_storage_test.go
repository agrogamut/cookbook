package profile

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRecordedGrowthPlanStorageConflictsAndRollback(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := Stored{ChildID: "TEST-GROWTH-PLAN-CONFLICT", DateOfBirth: date("2023-01-01"), CreatedBy: "test",
		GrowthPlan: &GrowthPlan{Plan: "Original plan", RecordedBy: "Author", Source: "Source note"}}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID)
	})
	if err := SaveSelectedWithGrowthRevision(ctx, pool, s, Collections{}); err != nil {
		t.Fatal(err)
	}
	load := func() Stored {
		t.Helper()
		got, err := Load(ctx, pool, s.ChildID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := load()
	changed := before
	changed.GrowthPlan = &GrowthPlan{TargetDate: "2026-12-31", Plan: "Changed plan", RecordedBy: "Second author", Source: "Second note"}
	omitted := before
	omitted.GrowthPlan = nil
	concurrent := func(a, b Stored) []error {
		t.Helper()
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, input := range []Stored{a, b} {
			go func(input Stored) {
				<-start
				results <- SaveSelectedWithGrowthRevision(ctx, pool, input, Collections{})
			}(input)
		}
		close(start)
		return []error{<-results, <-results}
	}
	for _, err := range concurrent(omitted, changed) {
		if err != nil {
			t.Fatalf("omission/replacement race: %v", err)
		}
	}
	current := load()
	if !reflect.DeepEqual(current.GrowthPlan, changed.GrowthPlan) {
		t.Fatal("omission overwrote concurrent replacement")
	}
	if current.GrowthPlanRevision == before.GrowthPlanRevision {
		t.Fatal("changed plan retained old revision")
	}
	if err := SaveSelectedWithGrowthRevision(ctx, pool, before, Collections{}); !errors.Is(err, ErrGrowthPlanConflict) {
		t.Fatalf("stale write: %v", err)
	}
	first, second := current, current
	first.GrowthPlan = &GrowthPlan{Plan: "First concurrent plan", RecordedBy: "Author", Source: "Note"}
	second.GrowthPlan = &GrowthPlan{Plan: "Second concurrent plan", RecordedBy: "Author", Source: "Note"}
	errs := concurrent(first, second)
	success, conflict := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrGrowthPlanConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent replacements: success=%d conflict=%d", success, conflict)
	}
	current = load()
	broken := current
	broken.DisplayName = "Must roll back"
	broken.GrowthPlan = &GrowthPlan{Plan: "Must roll back", RecordedBy: "Author", Source: "Note"}
	broken.Preferences = []Preference{{IngredientID: "NO-SUCH-GROWTH-TEST-INGREDIENT", Kind: "invalid", EnteredBy: "test"}}
	err := SaveSelectedWithGrowthRevision(ctx, pool, broken, Collections{Preferences: true})
	var constraintErr *pgconn.PgError
	if !errors.As(err, &constraintErr) || constraintErr.Code != "23514" || constraintErr.ConstraintName != "child_preference_kind_check" {
		t.Fatalf("expected preference kind constraint failure: %v", err)
	}
	after := load()
	if after.DisplayName != current.DisplayName || after.GrowthPlanRevision != current.GrowthPlanRevision || !reflect.DeepEqual(after.GrowthPlan, current.GrowthPlan) {
		t.Fatal("failed collection partially saved the profile or plan")
	}
}

func TestRecordedGrowthPlanNonISODateStyle(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := Stored{ChildID: "TEST-GROWTH-PLAN-DATESTYLE", DateOfBirth: date("2023-01-01"), CreatedBy: "test",
		GrowthPlan: &GrowthPlan{TargetDate: "2026-12-31", RecordedBy: "Author", Source: "Source note"}}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID) })
	if err := SaveSelected(ctx, pool, s, Collections{}); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL DateStyle TO SQL, DMY`); err != nil {
		t.Fatal(err)
	}
	var display string
	if err := tx.QueryRow(ctx, `SELECT target_date::text FROM child_growth_plan WHERE child_id=$1`, s.ChildID).Scan(&display); err != nil || display != "31/12/2026" {
		t.Fatalf("non-ISO control: %q %v", display, err)
	}
	p, err := loadGrowthPlan(ctx, tx, s.ChildID)
	if err != nil || !reflect.DeepEqual(p, s.GrowthPlan) {
		t.Fatalf("date changed on load: %+v %v", p, err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}
