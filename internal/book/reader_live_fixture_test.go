package book

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/profile"
)

func readerFixtureWrite(live bool, path string, data []byte) error {
	if !live {
		return os.WriteFile(path, data, 0600)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return errors.Join(writeErr, file.Close())
}

func TestReaderLiveOutputExclusive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output")
	if err := readerFixtureWrite(true, path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := readerFixtureWrite(true, path, []byte("changed")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing output accepted: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := readerFixtureWrite(true, link, []byte("changed")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("output symlink accepted: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "first" {
		t.Fatal("existing output changed")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("output is not private")
	}
}

func readerLiveRequested(t *testing.T) bool {
	t.Helper()
	switch os.Getenv("BOOK_READER_ASSEMBLY_DB") {
	case "":
		return false
	case "1":
		return true
	default:
		t.Fatal("invalid reader assembly opt-in")
		return false
	}
}

func readerLiveFixture(t *testing.T) (profile.Stored, Set, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("BOOK_READER_ASSEMBLY_DSN")
	database := os.Getenv("BOOK_READER_ASSEMBLY_DATABASE")
	cluster := os.Getenv("BOOK_READER_ASSEMBLY_SYSTEM_ID")
	if database == "" || cluster == "" || strings.Trim(cluster, "0123456789") != "" {
		t.Fatal("identified disposable reader assembly database required")
	}
	config, err := observationReadOnlyPoolConfig(dsn)
	if err != nil || config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != database || len(config.ConnConfig.Fallbacks) != 0 {
		t.Fatal("reader assembly target is not the identified loopback database")
	}
	readOnly := config.PrepareConn
	config.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		if ok, err := readOnly(ctx, conn); !ok || err != nil {
			return false, err
		}
		var actualDatabase, actualCluster string
		var superuser, member, writable bool
		err := conn.QueryRow(ctx, `SELECT current_database(), (SELECT system_identifier::text FROM pg_control_system()), current_setting('is_superuser') = 'on',
			EXISTS (SELECT 1 FROM pg_auth_members WHERE member = current_user::regrole),
			has_database_privilege(current_user, current_database(), 'CREATE,TEMP') OR
			EXISTS (SELECT 1 FROM pg_namespace n WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema'
				AND has_schema_privilege(current_user, n.oid, 'CREATE')) OR EXISTS (
				SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
				AND (has_table_privilege(current_user, c.oid, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER,MAINTAIN')
					OR has_any_column_privilege(current_user, c.oid, 'INSERT,UPDATE,REFERENCES'))) OR EXISTS (
				SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema' AND c.relkind = 'S'
				AND has_sequence_privilege(current_user, c.oid, 'USAGE,UPDATE'))`).Scan(&actualDatabase, &actualCluster, &superuser, &member, &writable)
		if err != nil || actualDatabase != database || actualCluster != cluster || superuser || member || writable {
			return false, fmt.Errorf("reader assembly identity or role differs")
		}
		return true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("unable to open reader assembly database")
	}
	t.Cleanup(pool.Close)
	var actualDatabase, actualCluster, superuser string
	if err := pool.QueryRow(ctx, `SELECT current_database(), (SELECT system_identifier::text FROM pg_control_system()), current_setting('is_superuser')`).Scan(&actualDatabase, &actualCluster, &superuser); err != nil || actualDatabase != database || actualCluster != cluster || superuser != "off" {
		t.Fatal("reader assembly database identity or read-only role differs")
	}
	var recipes, ingredients, blocks int
	var version int64
	var dirty bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM recipe_master), (SELECT count(*) FROM ingredient_master), (SELECT count(*) FROM book1_content_block), version, dirty FROM schema_migrations`).Scan(&recipes, &ingredients, &blocks, &version, &dirty); err != nil || recipes != 940 || ingredients != 406 || blocks != 32 || version != 54 || dirty {
		t.Fatal("reader assembly provider fixture differs")
	}
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	s := profile.Stored{ChildID: "BOOK-READER-ASSEMBLY", DisplayName: "Fictional Reader Fixture", DateOfBirth: asOf.AddDate(-3, 0, 0), LanguageID: "en", RegionCulture: "West Bengal / East India", DietType: "Vegetarian"}
	set, err := AssembleSet(ctx, pool, s, asOf)
	if err != nil {
		t.Fatalf("reader source assembly: %v", err)
	}
	if set.ChildID != s.ChildID || !set.AsOf.Equal(asOf) || set.Book1.Metadata.Language != "en" || set.Book2.Metadata.Language != "en" || !set.Book1.Metadata.GenerationDate.Equal(asOf) || !set.Book2.Metadata.GenerationDate.Equal(asOf) || set.Book1.Child.DisplayName != s.DisplayName || set.Book2.Child.DisplayName != s.DisplayName || set.Book1.Child.AgeMonths != 36 || set.Book2.Child.AgeMonths != 36 || set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil || len(set.Book1.Sections) == 0 || len(set.Book2.MealSections) == 0 || len(set.RecipeReferences) == 0 || set.Book1.specialCare != nil || set.Book1.specialCareSeal != "" || set.Book1.Child.Photo != nil || set.Book2.Child.Photo != nil || set.Book1.Metadata.ParentsPhoto != nil || set.Book1.Metadata.PrescriptionPhoto != nil || set.Book2.Metadata.ParentsPhoto != nil || set.Book2.Metadata.PrescriptionPhoto != nil {
		t.Fatal("reader source assembly is not the expected ordinary paired fixture")
	}
	refs, _ := buildRecipeReferences(set.Book2)
	if !reflect.DeepEqual(refs, set.RecipeReferences) {
		t.Fatal("reader source assembly references differ from the selected Book 2")
	}
	foundStage := false
	for _, section := range set.Book1.Sections {
		if section.Stage != nil && section.Stage.Current != nil && section.Stage.Current.StageCode == "AF05" && section.Stage.Current.StageName == "Preschool" {
			foundStage = true
		}
	}
	if !foundStage {
		t.Fatal("reader source assembly lacks the expected preschool source stage")
	}
	return s, set, pool
}

func readerLiveState(s profile.Stored, set Set) string {
	type planner struct {
		Index      int
		Gap        string
		BlocksHash string
	}
	var planners []planner
	for i, section := range set.Book1.Sections {
		if section.Planner != nil {
			planners = append(planners, planner{i, section.Planner.gap, nativeObjectHash(section.Planner.blocks)})
		}
	}
	return nativeObjectHash(struct {
		Linked            bool
		HasContext        bool
		HasSeal           bool
		Book1Logo         string
		Book2Logo         string
		Book1ParentsPhoto bool
		Book1Prescription bool
		Book2ParentsPhoto bool
		Book2Prescription bool
		Planners          []planner
	}{s.LinkedSwallowingConcern, set.Book1.specialCare != nil, set.Book1.specialCareSeal != "", string(set.Book1.Metadata.Logo), string(set.Book2.Metadata.Logo), set.Book1.Metadata.ParentsPhoto != nil, set.Book1.Metadata.PrescriptionPhoto != nil, set.Book2.Metadata.ParentsPhoto != nil, set.Book2.Metadata.PrescriptionPhoto != nil, planners})
}

func readerLiveBindings(t *testing.T, pool *pgxpool.Pool, set Set, bindings *NativeSet) {
	t.Helper()
	if pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := NativeIndices(ctx, pool, set, bindings); err != nil {
		t.Fatalf("reader source indices: %v", err)
	}
	if err := LocalizeNative(ctx, bindings, aidraft.Disabled); err != nil {
		t.Fatalf("reader source localization: %v", err)
	}
	if state := bindings.PairedReferenceExpectation().State; state != "available" && state != "held" {
		t.Fatalf("reader paired source is %s", state)
	}
}
