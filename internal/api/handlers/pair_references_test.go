package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestPairReferencesRequestSelectedOnOff(t *testing.T) {
	// This positive control uses the provider corpus; coded case-source titles stay blocked.
	pool := testPool(t)
	h := New(pool, aidraft.Disabled)
	defer book.ShutdownBrowser()
	printPDF := os.Getenv("PAIR_REFERENCE_PDF") == "1"
	evidence := os.Getenv("PAIR_REFERENCE_EVIDENCE")
	var requestBooks [2]bookdocx.Request
	var selected book.Book2
	var htmlBooks [2]string
	var pdfBooks [2][]byte
	var calls int
	dob := time.Now().UTC().AddDate(0, -36, 0).Format(dateLayout)
	h.reader = func(ctx context.Context, req bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		calls++
		if options.Book1.Child.DisplayName != "Synthetic pair child" || options.Book2.Child.DisplayName != "Synthetic pair child" ||
			options.Book1.Child.DateOfBirth != dob || options.Book2.Child.AgeMonths != options.Book1.Child.AgeMonths {
			t.Fatal("request child identity changed in assembly")
		}
		identity := req.Modules[fmt.Sprintf("B%d-01", req.Book)].Blocks[0].Table.Rows
		if len(identity) < 2 || identity[0][1] != "Synthetic pair child" || identity[1][1] != dob {
			t.Fatal("native request lost the same child name and date of birth")
		}
		if req.Book == 1 {
			selected = *options.Book2
		} else if !reflect.DeepEqual(selected, *options.Book2) {
			t.Fatal("books did not use the same selected snapshot")
		}
		requestBooks[req.Book-1] = req
		var result book.ReaderResult
		var err error
		if printPDF {
			result, err = book.RenderReader(ctx, req, options)
		} else {
			var doc bookdocx.ReaderDocument
			doc, err = bookdocx.ReadContent(ctx, req)
			if err == nil {
				var html bytes.Buffer
				err = book.RenderReaderHTML(&html, doc, options)
				result = book.ReaderResult{Result: bookdocx.Result{Document: doc.Document, PDF: []byte("%PDF-1.4\n% synthetic route test only\n%%EOF")}, HTML: html.Bytes()}
			}
		}
		htmlBooks[req.Book-1] = string(result.HTML)
		pdfBooks[req.Book-1] = result.PDF
		return result, err
	}
	// Inline generation has no saved history to authorize or child ID to return.
	request := map[string]any{"display_name": "Synthetic pair child", "date_of_birth": dob, "language_id": "English"}
	run := func(state string) {
		t.Helper()
		calls = 0
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		h.BookGeneratePrinted(response, httptest.NewRequest("POST", "/api/books/generate.printed", bytes.NewReader(body)))
		if response.Code != 200 || calls != 2 {
			t.Fatalf("%s request status=%d reader_calls=%d: %.500s", state, response.Code, calls, response.Body.String())
		}
		var reply printedSetResponse
		if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if reply.ChildID != "" || !reflect.DeepEqual(requestBooks[0].RecipeReferences, requestBooks[1].RecipeReferences) {
			t.Fatal("request identity or paired pointers changed")
		}
		if evidence != "" {
			dir := filepath.Join(evidence, state)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			receipt, err := json.MarshalIndent(struct {
				Input      json.RawMessage            `json:"input"`
				AsOf       time.Time                  `json:"as_of"`
				References []bookdocx.RecipeReference `json:"references"`
				Selected   book.Book2                 `json:"selected_book2"`
			}{body, reply.AsOf, requestBooks[0].RecipeReferences, selected}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "receipt.json"), receipt, 0600); err != nil {
				t.Fatal(err)
			}
			if printPDF {
				for i, pdf := range pdfBooks {
					if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("synthetic-book%d.pdf", i+1)), pdf, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	run("selected-on")
	var target book.RecipeCard
	var allergenGroup string
	for _, meal := range selected.MealSections {
		for _, card := range meal.Recipes {
			if card.Source != "provider" || card.SourceRevision != nil || card.SourceCandidateID != "" || card.RecipeVersion == "" {
				t.Fatal("positive control lost its exact provider source identity")
			}
			if target.RecipeID != "" {
				continue
			}
			var group string
			err := pool.QueryRow(context.Background(), `
				SELECT v.allergen_group FROM recipe_master r
				JOIN allergen_tag_vocabulary v ON r.allergen_tags ILIKE '%' || v.corpus_tag || '%'
				WHERE r.recipe_id=$1 AND v.corpus_tag IS NOT NULL
				  AND EXISTS (SELECT 1 FROM allergen_mapping m WHERE m.allergen_group=v.allergen_group)
				ORDER BY v.allergen_group LIMIT 1`, card.RecipeID).Scan(&group)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			target, allergenGroup = card, group
		}
	}
	if target.RecipeID == "" {
		t.Fatal("positive control absent: no selected source recipe with an exactly mapped allergen")
	}
	var sourceTitle, sourceVersion string
	err := pool.QueryRow(context.Background(), `
		SELECT r.recipe_name, s.content_hash FROM recipe_master r
		CROSS JOIN import_table_stat s
		WHERE r.recipe_id=$1 AND s.table_name='recipe_master'
		  AND s.run_id=(SELECT max(run_id) FROM import_table_stat WHERE table_name='recipe_master')`, target.RecipeID).Scan(&sourceTitle, &sourceVersion)
	if err != nil || sourceTitle != target.Title || sourceVersion != target.RecipeVersion {
		t.Fatalf("selected recipe identity/title did not match exact imported provider row: %v", err)
	}
	identity, err := json.Marshal(book.RecipeIdentity{Source: "provider", RecipeID: target.RecipeID, Version: sourceVersion})
	if err != nil {
		t.Fatal(err)
	}
	sourceKey := fmt.Sprintf("%x", sha256.Sum256(identity))
	var pointer bookdocx.RecipeReference
	for _, ref := range requestBooks[0].RecipeReferences {
		if ref.Number == target.Number && ref.RecipeID == target.RecipeID {
			pointer = ref
		}
	}
	if pointer.SourceKey != sourceKey || pointer.Title != sourceTitle {
		t.Fatal("selected positive control has no exact source-qualified named pair pointer")
	}
	for i, text := range htmlBooks {
		want := fmt.Sprintf("Find in Book 2, %s: %s.", pointer.Meal, pointer.Title)
		if i == 1 {
			want = fmt.Sprintf("Return to Book 1, Recipe links: %s, %s.", pointer.Meal, pointer.Title)
		}
		if !strings.Contains(text, html.EscapeString(want)) {
			t.Fatalf("book %d lost resolved named locator %q", i+1, want)
		}
		if printPDF && !strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[i])), " "), want) {
			t.Fatalf("book %d actual PDF lost resolved locator", i+1)
		}
	}
	request["allergens"] = []map[string]string{{"group": allergenGroup, "status": "confirmed", "source": "parent_reported"}}
	run("selected-off")
	for _, meal := range selected.MealSections {
		for _, card := range meal.Recipes {
			if card.Source == target.Source && card.RecipeVersion == target.RecipeVersion && card.RecipeID == target.RecipeID {
				t.Fatal("confirmed source allergen did not remove positive-control recipe")
			}
		}
	}
	for _, req := range requestBooks {
		for _, ref := range req.RecipeReferences {
			if ref.SourceKey == pointer.SourceKey {
				t.Fatal("deselected recipe still has a forward or return pointer")
			}
		}
	}
	for i, text := range htmlBooks {
		old := fmt.Sprintf("Find in Book 2, %s: %s.", pointer.Meal, pointer.Title)
		if i == 1 {
			old = fmt.Sprintf("Return to Book 1, Recipe links: %s, %s.", pointer.Meal, pointer.Title)
		}
		if strings.Contains(text, html.EscapeString(old)) {
			t.Fatal("deselected recipe locator remains in rendered output")
		}
		if printPDF && strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[i])), " "), old) {
			t.Fatal("deselected recipe locator remains in actual PDF")
		}
	}
	t.Logf("PAIR_REQUEST_OK source=%s recipe=%s version=%s allergen=%s actual_pdf=%t", target.Source, target.RecipeID, target.RecipeVersion, allergenGroup, printPDF)
	if path := os.Getenv("PAIR_REFERENCE_LAYOUT_FIXTURE"); path != "" {
		stored := profile.Stored{ChildID: "SYNTHETIC-PAIR-LAYOUT", DisplayName: "Fictional Pair Review Child", DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC), LanguageID: "English"}
		set, err := book.AssembleSet(context.Background(), pool, stored, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(struct {
			Stored profile.Stored `json:"stored"`
			Set    book.Set       `json:"set"`
		}{stored, set}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		t.Logf("PAIR_LAYOUT_FIXTURE path=%s as_of=%s", path, set.AsOf.Format(time.RFC3339))
	}
}
