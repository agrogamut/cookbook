package book

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/profile"
)

func TestAssembledNavigationBirthDateIdentity(t *testing.T) {
	pool := testPool(t)
	asOf := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, state string
		ageYears    int
		held, empty bool
	}{
		{name: "selected", state: "available", ageYears: 3},
		{name: "completed_empty", state: "none_selected", ageYears: 1, empty: true},
		{name: "held", state: "held", ageYears: 3, held: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			assemblyPool := pool
			if tc.empty {
				config := pool.Config()
				config.MaxConns = 1
				config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
					// Connection-local input makes the real pipeline finish empty without changing stored rows.
					_, err := conn.Exec(ctx, `CREATE TEMP VIEW engine_candidate AS SELECT * FROM public.engine_candidate WHERE false`)
					if err != nil {
						return fmt.Errorf("empty selection fixture: %w", err)
					}
					return nil
				}
				var err error
				assemblyPool, err = pgxpool.NewWithConfig(ctx, config)
				if err != nil {
					t.Fatal(err)
				}
				defer assemblyPool.Close()
			}
			stored := profile.Stored{
				ChildID: "BOOK-TEST-NAVIGATION-DOB", DisplayName: "Fictional Navigation Child",
				DateOfBirth: time.Date(2026-tc.ageYears, 11, 30, 1, 0, 0, 0, time.FixedZone("IST", 5*3600+30*60)),
				LanguageID:  "en", RegionCulture: "West Bengal / East India", DietType: "Vegetarian",
				LinkedSwallowingConcern: tc.held,
			}
			set, err := AssembleSet(ctx, assemblyPool, stored, asOf)
			if err != nil {
				t.Fatalf("fresh assembly: %v", err)
			}
			wantDOB := stored.DateOfBirth.UTC().Format("2006-01-02")
			if set.Book1.Child.DateOfBirth != wantDOB || set.Book2.Child.DateOfBirth != wantDOB {
				t.Fatalf("assembled birth dates: book1=%q book2=%q want=%q", set.Book1.Child.DateOfBirth, set.Book2.Child.DateOfBirth, wantDOB)
			}
			expectation := NativeBindings(stored, set).PairedReferenceExpectation()
			if expectation.State != tc.state {
				t.Fatalf("assembly outcome=%s want=%s: %s", expectation.State, tc.state, expectation.Reason)
			}
			before, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			prepared, expected := navigationPrepareCurrentPair(t, stored, set)
			var documents [2][]byte
			var manifests [2]navigationDocument
			for i, result := range prepared {
				documents[i] = result.HTML
				manifests[i] = navigationDocument{Book: i + 1, References: result.PreparedDocument.RecipeReferences}
			}
			if err := freezeNavigationPair(set, documents, &manifests, expected); err != nil {
				t.Fatalf("assembled pair identity: %v", err)
			}
			if manifests[0].PairKey == "" || manifests[0].PairKey != manifests[1].PairKey {
				t.Fatal("assembled pair has no shared identity")
			}
			after, err := json.Marshal(set)
			if err != nil || string(before) != string(after) {
				t.Fatalf("preparation or identity binding changed assembled input: %v", err)
			}
			changed := set
			changed.Book2.Child.DateOfBirth = stored.DateOfBirth.UTC().AddDate(0, 0, -1).Format("2006-01-02")
			for i := range manifests {
				manifests[i].PairKey = ""
			}
			if err := freezeNavigationPair(changed, documents, &manifests, expected); err == nil || !strings.Contains(err.Error(), "child identity") {
				t.Fatalf("mismatched birth date accepted: %v", err)
			}
		})
	}
}
