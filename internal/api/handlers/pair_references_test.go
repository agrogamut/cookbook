package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
	dom "golang.org/x/net/html"
)

func assertSelectedPairOccurrence(t *testing.T, books [2]string, ref bookdocx.RecipeReference, present, measured bool) {
	t.Helper()
	navigationID := func(book int, kind, slot string) string {
		return fmt.Sprintf("nav-%x", sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", book, kind, slot))))
	}
	returnID := navigationID(2, "recipe", fmt.Sprintf("%s\x00%s\x00%d", ref.SourceKey, ref.RecipeID, ref.Number))
	guideID := navigationID(1, "reading-guide", "B1-03")
	attr := func(node *dom.Node, key string) string {
		for _, value := range node.Attr {
			if value.Key == key {
				return value.Val
			}
		}
		return ""
	}
	var text func(*dom.Node) string
	text = func(node *dom.Node) string {
		if node.Type == dom.TextNode {
			return node.Data
		}
		var value strings.Builder
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			value.WriteString(text(child))
		}
		return value.String()
	}
	guide, returns := 0, 0
	for index, markup := range books {
		root, err := dom.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatal(err)
		}
		var walk func(*dom.Node)
		walk = func(node *dom.Node) {
			if index == 0 && attr(node, "data-module") == "B1-03" {
				if !strings.Contains(text(node), "How to use both books") {
					t.Fatal("visible Book 1 guide lost its heading")
				}
				guide++
			}
			if attr(node, "data-recipe-return") == returnID {
				returns++
				if index != 1 || !strings.Contains(text(node), "Using this recipe with Book 1: see How to use both books.") {
					t.Fatal("selected return lost its current guide wording or book ownership")
				}
				card := node.Parent
				for card != nil && !(card.Type == dom.ElementNode && card.Data == "article" && attr(card, "data-recipe") == ref.RecipeID) {
					card = card.Parent
				}
				if card == nil || !strings.Contains(text(card), ref.Title) {
					t.Fatal("source-qualified return was detached from its selected card")
				}
				headingCount := 0
				var headings func(*dom.Node)
				headings = func(child *dom.Node) {
					if attr(child, "id") == fmt.Sprintf("selected-recipe-%d", ref.Number) {
						headingCount++
						titleCount := 0
						var titles func(*dom.Node)
						titles = func(title *dom.Node) {
							if title.Type == dom.ElementNode && title.Data == "h2" {
								titleCount++
								if text(title) != ref.Title {
									t.Fatal("numbered selected heading changed its exact recipe title")
								}
							}
							for next := title.FirstChild; next != nil; next = next.NextSibling {
								titles(next)
							}
						}
						titles(child)
						if titleCount != 1 {
							t.Fatalf("numbered card lost its unique title: titles=%d", titleCount)
						}
					}
					for next := child.FirstChild; next != nil; next = next.NextSibling {
						headings(next)
					}
				}
				headings(card)
				if headingCount != 1 {
					t.Fatalf("return belongs to the wrong or duplicated numbered card: headings=%d", headingCount)
				}
				if measured {
					var linked bool
					var target func(*dom.Node)
					target = func(child *dom.Node) {
						linked = linked || attr(child, "data-navigation-book") == "1" && attr(child, "data-navigation-target") == guideID
						for next := child.FirstChild; next != nil; next = next.NextSibling {
							target(next)
						}
					}
					target(node)
					if !linked {
						t.Fatal("measured return lost the Book 1 guide destination")
					}
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(root)
	}
	want := 0
	if present {
		want = 1
	}
	if guide != 1 || returns != want {
		t.Fatalf("selected occurrence coverage: guides=%d returns=%d want=%d", guide, returns, want)
	}
}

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
	h.finalize = bindingFinalizer
	if printPDF {
		h.finalize = func(ctx context.Context, set book.Set, prepared [2]book.ReaderResult, expected book.PairedReferenceExpectation, drafter aidraft.Drafter) ([2]book.ReaderResult, []string, error) {
			results, omissions, err := book.FinalizeReaderPair(ctx, set, prepared, expected, drafter)
			if err == nil {
				for i, result := range results {
					if err := book.ValidateNavigationAudit(result.PDF, result.Navigation); err != nil {
						t.Fatal(err)
					}
					htmlBooks[i], pdfBooks[i] = string(result.HTML), result.PDF
				}
			}
			return results, omissions, err
		}
	}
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
			result, err = book.PrepareReader(ctx, req, options)
		} else {
			result, err = bindingReader(ctx, req, options)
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
		if printPDF {
			if !bytes.Equal(reply.Book1PDF.PDF, pdfBooks[0]) || !bytes.Equal(reply.Book2PDF.PDF, pdfBooks[1]) || !bytes.Equal(previewPDF(t, reply.Book1), pdfBooks[0]) || !bytes.Equal(previewPDF(t, reply.Book2), pdfBooks[1]) {
				t.Fatal("returned PDF or preview changed after pair finalization")
			}
			if reply.Audit == nil || reply.Audit.Books[0].Navigation == nil || reply.Audit.Books[1].Navigation == nil {
				t.Fatal("returned generation lost measured navigation")
			}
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
	assertSelectedPairOccurrence(t, htmlBooks, pointer, true, printPDF)
	if printPDF {
		if !strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[0])), " "), "How to use both books") ||
			!strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[1])), " "), pointer.Title) {
			t.Fatal("actual PDFs lost the guide or selected card title")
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
	assertSelectedPairOccurrence(t, htmlBooks, pointer, false, printPDF)
	if printPDF && strings.Contains(strings.Join(strings.Fields(pdfText(t, pdfBooks[1])), " "), pointer.Title) {
		t.Fatal("deselected recipe card remains in actual PDF")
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
