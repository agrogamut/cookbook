package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/profile"
)

func TestPairReferencesRequestSelectedOnOff(t *testing.T) {
	pool := sourceAPIPool(t)
	h := New(pool, aidraft.Disabled)
	defer book.ShutdownBrowser()
	printPDF := os.Getenv("PAIR_REFERENCE_PDF") == "1"
	evidence := os.Getenv("PAIR_REFERENCE_EVIDENCE")
	var requestBooks [2]bookdocx.Request
	var selected book.Book2
	var htmlBooks [2]string
	var pdfBooks [2][]byte
	var calls int
	dob := time.Now().UTC().AddDate(0, -8, 0).Format(dateLayout)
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
	request := map[string]any{"child_id": "SYNTHETIC-PAIR-REQUEST", "display_name": "Synthetic pair child", "date_of_birth": dob, "language_id": "English"}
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
		if reply.ChildID != "SYNTHETIC-PAIR-REQUEST" || !reflect.DeepEqual(requestBooks[0].RecipeReferences, requestBooks[1].RecipeReferences) {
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
			if target.RecipeID != "" || card.SourceRevision == nil {
				continue
			}
			codes := strings.Split(card.SourceFields["Allergen_Tags"], ";")
			if card.SourcePolicy != nil {
				codes = card.SourcePolicy.AllergenCodes
			}
			for _, code := range codes {
				var group string
				err := pool.QueryRow(context.Background(), `SELECT allergen_group FROM allergen_mapping WHERE allergen_id=$1`, strings.TrimSpace(code)).Scan(&group)
				if err == nil {
					target, allergenGroup = card, group
					break
				}
			}
		}
	}
	if target.RecipeID == "" {
		t.Fatal("positive control absent: no selected source recipe with an exactly mapped allergen")
	}
	source, err := casesource.Recipes(context.Background(), pool, []string{target.SourceCandidateID})
	if err != nil || len(source) != 1 || !reflect.DeepEqual(source[0].Citation, *target.SourceRevision) || source[0].Fields["Recipe_Name"] != target.Title {
		t.Fatal("selected recipe identity/title did not match exact imported source row")
	}
	var pointer bookdocx.RecipeReference
	for _, ref := range requestBooks[0].RecipeReferences {
		if ref.Number == target.Number && ref.RecipeID == target.RecipeID {
			pointer = ref
		}
	}
	if pointer.SourceKey == "" {
		t.Fatal("selected positive control has no resolved pair pointer")
	}
	for i, text := range htmlBooks {
		want := fmt.Sprintf("Find in Book 2, %s: %s.", pointer.Meal, pointer.Title)
		if i == 1 {
			want = fmt.Sprintf("Return to Book 1, Recipe links: %s, %s.", pointer.Meal, pointer.Title)
		}
		if !strings.Contains(text, want) {
			t.Fatalf("book %d lost resolved named locator", i+1)
		}
		if printPDF && !strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[i])), " "), want) {
			t.Fatalf("book %d actual PDF lost resolved locator", i+1)
		}
	}
	request["allergens"] = []map[string]string{{"group": allergenGroup, "status": "confirmed", "source": "parent_reported"}}
	run("selected-off")
	for _, meal := range selected.MealSections {
		for _, card := range meal.Recipes {
			if card.SourceCandidateID == target.SourceCandidateID {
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
		if strings.Contains(text, old) {
			t.Fatal("deselected recipe locator remains in rendered output")
		}
		if printPDF && strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[i])), " "), old) {
			t.Fatal("deselected recipe locator remains in actual PDF")
		}
	}
	t.Logf("PAIR_REQUEST_OK candidate=%s source_row=%d allergen=%s actual_pdf=%t", target.SourceCandidateID, target.SourceRevision.Row, allergenGroup, printPDF)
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
