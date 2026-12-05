package profile

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/madamgy/recipie/internal/growth"
)

func TestCalculateGrowthPreservesVisitSnapshot(t *testing.T) {
	no := false
	s := Stored{DateOfBirth: date("2020-01-01"), Sex: "female", Growth: []GrowthMeasurement{{
		MeasuredOn: date("2022-01-01"), WeightKg: ptr(12.0), HeightCm: ptr(87.0), WeightForAgeZ: ptr(9.123456),
		MeasurementPosition: "standing", Edema: &no, Interpretation: "Original note",
	}}}
	before, _ := json.Marshal(s)
	got := CalculateGrowth(s)
	after, _ := json.Marshal(s)
	if string(before) != string(after) || len(got) != 1 {
		t.Fatal("recorded input changed")
	}
	if !reflect.DeepEqual(got[0].Result, growth.Calculate(got[0].Input)) || got[0].Result.Scores[0].ZScore == nil {
		t.Fatal("adapter differs from direct input")
	}
	encoded, _ := json.Marshal(got[0])
	var decoded GrowthCalculation
	if err := json.Unmarshal(encoded, &decoded); err != nil || !decoded.Valid() {
		t.Fatal("calculation JSON snapshot failed validation", err)
	}
	hash := got[0].Result.InputSHA256
	*s.Growth[0].WeightKg = 22
	*s.Growth[0].Edema = true
	if *got[0].Input.WeightKg != 12 || *got[0].Input.Edema || CalculateGrowth(s)[0].Result.InputSHA256 == hash {
		t.Fatal("snapshot aliases original or fails invalidation")
	}
	s.Growth[0].Edema = nil
	s.Growth[0].MeasurementPosition = ""
	if result := CalculateGrowth(s)[0].Result; result.Scores[0].Reason != "edema_unknown" || result.Scores[1].Reason != "measurement_position_unknown" {
		t.Fatal("historical unknown inferred")
	}
}

func TestGrowthMetadataStoragePreservesOtherColumns(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := Stored{ChildID: "TEST-GROWTH-METADATA", DateOfBirth: date("2020-01-01"), Sex: "male", CreatedBy: "test", Growth: []GrowthMeasurement{{MeasuredOn: date("2022-01-01"), WeightKg: ptr(12.345), WeightForAgeZ: ptr(-1.234), MeasuredBy: "original", Interpretation: "verbatim"}}}
	if err := Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, s.ChildID) })
	var before string
	if err := pool.QueryRow(ctx, `SELECT (to_jsonb(g)-'measurement_position'-'edema')::text FROM child_growth_measurement g WHERE child_id=$1`, s.ChildID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ctx, pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Growth[0].Edema != nil || loaded.Growth[0].MeasurementPosition != "" {
		t.Fatal("historical unknown defaulted")
	}
	no := false
	updates := []GrowthMetadata{{MeasuredOn: "2022-01-01", MeasurementPosition: "standing", Edema: &no}}
	revision, err := SaveGrowthMetadata(ctx, pool, s.ChildID, loaded.GrowthRevision, updates)
	if err != nil || revision == loaded.GrowthRevision {
		t.Fatalf("save %s %v", revision, err)
	}
	if _, err := SaveGrowthMetadata(ctx, pool, s.ChildID, loaded.GrowthRevision, updates); !errors.Is(err, ErrGrowthConflict) {
		t.Fatal("stale update accepted", err)
	}
	loaded, err = Load(ctx, pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Growth[0].Edema == nil || *loaded.Growth[0].Edema || loaded.Growth[0].MeasurementPosition != "standing" {
		t.Fatal("explicit metadata not retained")
	}
	if CalculateGrowth(loaded)[0].Result.Scores[0].ZScore == nil {
		t.Fatal("saved metadata not used")
	}
	yes := true
	updates = []GrowthMetadata{
		{MeasuredOn: "2022-01-01", MeasurementPosition: "recumbent", Edema: &yes},
		{MeasuredOn: "2022-02-01"},
	}
	if _, err := SaveGrowthMetadata(ctx, pool, s.ChildID, revision, updates); !errors.Is(err, ErrGrowthConflict) {
		t.Fatal("nonexistent visit accepted")
	}
	rolledBack, err := Load(ctx, pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	if rolledBack.GrowthRevision != revision || !reflect.DeepEqual(rolledBack.Growth, loaded.Growth) {
		t.Fatal("rejected metadata update changed the visit or revision")
	}
	if _, err := SaveGrowthMetadata(ctx, pool, s.ChildID, revision, []GrowthMetadata{{MeasuredOn: "2022-01-01"}}); err != nil {
		t.Fatal(err)
	}
	var after string
	if err := pool.QueryRow(ctx, `SELECT (to_jsonb(g)-'measurement_position'-'edema')::text FROM child_growth_measurement g WHERE child_id=$1`, s.ChildID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("metadata save rewrote values or source fields")
	}
	loaded, err = Load(ctx, pool, s.ChildID)
	if err != nil || loaded.Growth[0].Edema != nil || loaded.Growth[0].MeasurementPosition != "" {
		t.Fatal("explicit unknown not retained", err)
	}
}

func TestPreserveOmittedMetadata(t *testing.T) {
	no := false
	old := []GrowthMeasurement{{MeasuredOn: date("2022-01-01"), Edema: &no, MeasurementPosition: "standing"}}
	in := []GrowthMeasurement{{MeasuredOn: old[0].MeasuredOn}}
	preserveGrowthMetadata(in, old)
	if in[0].Edema == nil || in[0].MeasurementPosition != "standing" {
		t.Fatal("omitted metadata lost")
	}
	in[0] = GrowthMeasurement{MeasuredOn: old[0].MeasuredOn, MetadataPresent: map[string]bool{"edema": true, "measurement_position": true}}
	preserveGrowthMetadata(in, old)
	if in[0].Edema != nil || in[0].MeasurementPosition != "" {
		t.Fatal("explicit unknown overwritten")
	}
}
