package book

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func observationReadOnlyPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid paired observation database configuration")
	}
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	check := func(ctx context.Context, conn *pgx.Conn) error {
		var defaultMode, transactionMode string
		if err := conn.QueryRow(ctx, "SHOW default_transaction_read_only").Scan(&defaultMode); err != nil {
			return fmt.Errorf("check default read-only mode: %w", err)
		}
		if err := conn.QueryRow(ctx, "SHOW transaction_read_only").Scan(&transactionMode); err != nil {
			return fmt.Errorf("check transaction read-only mode: %w", err)
		}
		if defaultMode != "on" || transactionMode != "on" {
			return fmt.Errorf("paired observation connection is not read-only")
		}
		return nil
	}
	config.AfterConnect = check
	config.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		if err := check(ctx, conn); err != nil {
			return false, err
		}
		return true, nil
	}
	return config, nil
}

func TestObservationPairedReadOnlyPoolConfiguration(t *testing.T) {
	config, err := observationReadOnlyPoolConfig("postgres://fixture:example@localhost/fixture?default_transaction_read_only=off")
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.RuntimeParams["default_transaction_read_only"] != "on" || config.AfterConnect == nil || config.PrepareConn == nil {
		t.Fatal("paired observation pool is missing its read-only guards")
	}
}

func TestObservationSourceFreshPairedAssembly(t *testing.T) {
	if os.Getenv("BOOK_OBSERVATION_PAIRED_DB") != "1" {
		t.Skip("admitted isolated paired-assembly database required")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("admitted isolated database URL required")
	}
	config, err := observationReadOnlyPoolConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal("unable to open paired observation pool")
	}
	t.Cleanup(pool.Close)
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			s := storedProfileAged(36)
			s.ChildID = "BOOK-TEST-OBSERVATION-PAIR"
			s.DisplayName = "Fictional Pair Test"
			s.DateOfBirth = asOf.AddDate(-3, 0, 0)
			s.LanguageID = "en"
			s.RegionCulture = "West Bengal / East India"
			s.DietType = "Vegetarian"
			s.LinkedSwallowingConcern = held
			inputBefore, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			set, err := AssembleSet(ctx, pool, s, asOf)
			if err != nil {
				t.Fatalf("fresh paired assembly: %v", err)
			}
			if len(set.Book1.Sections) == 0 || set.Book1.Metadata.Language != "en" || set.Book2.Metadata.Language != "en" || !set.AsOf.Equal(asOf) || set.Book1.Child.AgeMonths != set.Book2.Child.AgeMonths {
				t.Fatal("fresh pair lacks matching assembled books")
			}
			if held {
				if set.Book1.RecipeHold == nil || set.Book2.RecipeHold == nil || len(set.Book2.MealSections) != 0 || len(set.RecipeReferences) != 0 {
					t.Fatal("fresh held pair lost its hold or retained recipe references")
				}
			} else if set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil || len(set.Book2.MealSections) == 0 || len(set.RecipeReferences) == 0 {
				t.Fatal("ordinary assembly did not exercise a paired recipe selection")
			}
			refs, _ := buildRecipeReferences(set.Book2)
			if !reflect.DeepEqual(refs, set.RecipeReferences) {
				t.Fatal("paired references differ from assembled Book 2")
			}
			setBefore, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			n := NativeBindings(s, set)
			var pointers []bookdocx.RecipeReference
			for _, ref := range refs {
				pointers = append(pointers, ref.Pointer)
			}
			for i := range n.Books {
				if !reflect.DeepEqual(n.Books[i].RecipeReferences, pointers) {
					t.Fatalf("book %d paired reference bindings differ", i+1)
				}
			}
			b1, err := bookdocx.ReadContent(ctx, n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			b2, err := bookdocx.ReadContent(ctx, n.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			paired := n.PairedReferenceExpectation()
			opts := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &paired}
			if err := validatePairedReferences(b1.RecipeReferences, opts); err != nil {
				t.Fatalf("fresh Book 1 paired references: %v", err)
			}
			if err := validatePairedReferences(b2.RecipeReferences, opts); err != nil {
				t.Fatalf("fresh Book 2 paired references: %v", err)
			}
			if err := validateObservationSource(b1, opts); err != nil {
				t.Fatalf("fresh paired raw audit: %v", err)
			}
			prepared, err := PrepareParentReader(b1, opts)
			if err != nil {
				t.Fatalf("fresh paired preparation: %v", err)
			}
			if err := validatePairedReferences(prepared.RecipeReferences, opts); err != nil {
				t.Fatalf("fresh prepared paired references: %v", err)
			}
			raw := b1
			raw.DOCX = nil
			audit, err := PreparedObservationSourceFromRaw(raw, prepared, opts)
			if err != nil || audit.Phase != "raw-and-prepared" || audit.Held != held || !reflect.DeepEqual(audit.Expected, []string{"B1-09", "B1-39"}) || !reflect.DeepEqual(audit.Expected, audit.Effective) {
				t.Fatalf("fresh paired prepared audit: %+v, %v", audit, err)
			}
			for book, doc := range []bookdocx.ReaderDocument{b1, b2} {
				titles, err := bookdocx.ModuleTitleParagraphs(book+1, "en", "v1")
				if err != nil {
					t.Fatal(err)
				}
				codes := []string{"B2-01"}
				if book == 0 {
					codes = []string{"B1-08", "B1-09", "B1-10", "B1-38", "B1-39", "B1-40"}
				}
				for _, code := range codes {
					wantSuppressed := code == "B1-10" || code == "B1-38" || code == "B1-40"
					module, exists := n.Books[book].Modules[code]
					if !exists || module.Suppressed != wantSuppressed || wantSuppressed && module.Gap == "" {
						t.Fatalf("fresh adjacent source suppression differs: %s %+v", code, module)
					}
					found := false
					for _, node := range doc.Nodes {
						if node.Module != nil && node.Module.Code == code {
							found = true
							if !reflect.DeepEqual(node.Module.Title, titles[code]) {
								t.Errorf("fresh adjacent title differs: %s", code)
							}
						}
					}
					if found == wantSuppressed {
						t.Errorf("fresh adjacent module presence differs: %s present=%t suppressed=%t", code, found, wantSuppressed)
					}
				}
			}
			probe := b1
			probe.Nodes = append(append([]bookdocx.ReaderNode(nil), b1.Nodes...), bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "See B1-08 and B2-01."}}}, SourceSlot: "test/paired-navigation"}})
			projected, err := PrepareParentReader(probe, opts)
			if err != nil {
				t.Fatalf("fresh paired navigation probe: %v", err)
			}
			one, err := bookdocx.ModuleTitles(1, "en", "v1")
			if err != nil {
				t.Fatal(err)
			}
			two, err := bookdocx.ModuleTitles(2, "en", "v1")
			if err != nil {
				t.Fatal(err)
			}
			last := projected.Nodes[len(projected.Nodes)-1].Paragraph
			if last == nil || len(last.Runs) != 1 || !strings.Contains(last.Runs[0].Text, one["B1-08"]) || !strings.Contains(last.Runs[0].Text, two["B2-01"]) {
				t.Fatal("fresh paired navigation probe lost pinned adjacent labels")
			}
			if _, err := PreparedObservationSource(projected, opts); err != nil {
				t.Fatalf("paired label probe changed source audit: %v", err)
			}
			inputAfter, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			setAfter, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(inputBefore, inputAfter) || !reflect.DeepEqual(setBefore, setAfter) {
				t.Fatal("paired source preparation changed input or assembled set")
			}
			hash := func(v any) string {
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return fmt.Sprintf("%x", sha256.Sum256(data))
			}
			t.Logf("held=%t as_of=%s input_sha256=%s set_sha256=%s references_sha256=%s raw_sha256=%s prepared_sha256=%s audit_sha256=%s master=%s word=%s asset=%s", held, asOf.Format("2006-01-02"), hash(s), hash(set), hash(refs), hash(b1.Nodes), hash(prepared.Nodes), hash(audit), b1.TemplateSHA256, audit.WordSHA, audit.AssetSHA)
		})
	}
}
