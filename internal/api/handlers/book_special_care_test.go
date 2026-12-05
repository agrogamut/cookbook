package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
)

func specialCareRouteReader(t *testing.T, childID, id, class string) (func(context.Context, bookdocx.Request, book.ReaderOptions) (book.ReaderResult, error), *int) {
	t.Helper()
	label := map[string]string{
		"SC-DS": "Down syndrome", "SC-CP": "Cerebral palsy", "SC-CHD": "Congenital heart disease",
		"SC-CLP": "Cleft lip/palate", "SC-ASD": "Autism spectrum disorder", "SC-ID": "Intellectual disability",
	}[id]
	if label == "" {
		t.Fatalf("unexpected provider condition %q", id)
	}
	calls := 0
	return func(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		if options.ExpectedChildID == nil || *options.ExpectedChildID != childID {
			t.Fatal("reader lost its independent generation child identity")
		}
		before, _ := json.Marshal(request)
		result, err := bindingReader(ctx, request, options)
		if err != nil {
			return result, err
		}
		calls++
		after, _ := json.Marshal(request)
		if !bytes.Equal(before, after) {
			t.Fatal("label projection changed raw request")
		}
		if request.Book != 1 {
			return result, nil
		}
		if result.RawDocument == nil || result.PreparedDocument == nil {
			t.Fatal("special-care route lost raw or prepared observation")
		}
		for _, observation := range []struct {
			doc          *bookdocx.ReaderDocument
			field, value string
		}{
			{result.RawDocument, "Special_Care_Condition", id}, {result.PreparedDocument, "Condition", label},
		} {
			seen := map[string]int{}
			for _, node := range observation.doc.Nodes {
				if node.Module == nil {
					continue
				}
				code := node.Module.Code
				if code != "B1-05" && code != "B1-52" && code != "B1-60" {
					continue
				}
				seen[code]++
				if len(node.Module.Content.Blocks) == 0 || node.Module.Content.Blocks[0].Table == nil {
					t.Fatalf("clinical table missing at %s", code)
				}
				rows := node.Module.Content.Blocks[0].Table.Rows
				if len(rows) != 2 || !reflect.DeepEqual(rows[1], []string{observation.field, observation.value, class}) {
					t.Fatalf("recorded value/class changed at %s: %#v", code, rows)
				}
				if observation.value == id && !reflect.DeepEqual(rows[1], []string{"Special_Care_Condition", id, class}) {
					t.Fatal("raw clinical row changed")
				}
			}
			if !reflect.DeepEqual(seen, map[string]int{"B1-05": 1, "B1-52": 1, "B1-60": 1}) {
				t.Fatalf("clinical observation coverage changed: %v", seen)
			}
		}
		if !strings.Contains(string(result.HTML), label) || strings.Contains(string(result.HTML), id) {
			t.Fatal("public HTML lost verified condition label")
		}
		return result, nil
	}, &calls
}

const specialCareComponentBody = `{"display_name":"Synthetic clinical binding","date_of_birth":"2023-01-15","language_id":"en","toilet_training_selected":true,"conditions":[{"trigger_field":"Special_Care_Condition","flag_value":"SC-ASD","class":"chronic"}]}`

func TestSpecialCareRouteComponentAudits(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	reader, calls := specialCareRouteReader(t, "", "SC-ASD", "chronic")
	h.finalize = bindingFinalizer
	h.reader = func(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		result, err := reader(ctx, request, options)
		if err != nil || request.Book != 1 {
			return result, err
		}
		for _, doc := range []*bookdocx.ReaderDocument{result.RawDocument, result.PreparedDocument} {
			seen := map[string]int{}
			for _, node := range doc.Nodes {
				if node.Module == nil {
					continue
				}
				for _, block := range node.Module.Content.Blocks {
					if strings.HasPrefix(block.Source, "fixed-daily/") {
						seen[node.Module.Code]++
					}
				}
			}
			if len(seen) != 4 {
				t.Fatalf("fixed daily observation coverage changed: %v", seen)
			}
			for _, code := range []string{"B1-31", "B1-34", "B1-35", "B1-36"} {
				if seen[code] == 0 {
					t.Fatalf("fixed daily source missing at %s", code)
				}
			}
		}
		return result, nil
	}
	w := httptest.NewRecorder()
	h.BookGenerate(w, httptest.NewRequest(http.MethodPost, "/api/books/generate", strings.NewReader(specialCareComponentBody)))
	if w.Code != http.StatusOK || *calls != 2 {
		t.Fatalf("component route failed: status=%d calls=%d response=%s", w.Code, *calls, w.Body.String())
	}
	var response bookSetResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Audit == nil || response.Audit.ObservationSource == nil || response.Audit.ToiletSelection == nil {
		t.Fatal("component route lost source audits")
	}
	observation := response.Audit.ObservationSource
	if observation.Phase != "raw-and-prepared" || observation.Held || !reflect.DeepEqual(observation.Expected, []string{"B1-09", "B1-39"}) || !reflect.DeepEqual(observation.Effective, observation.Expected) {
		t.Fatalf("observation source audit changed: %+v", observation)
	}
	toilet := response.Audit.ToiletSelection
	if !toilet.Requested || !toilet.Effective || toilet.State != "selected" || !reflect.DeepEqual(toilet.ExpectedModules, []string{"B1-37", "B1-38", "B1-41"}) || !reflect.DeepEqual(toilet.PrintedModules, toilet.ExpectedModules) {
		t.Fatalf("selected toilet audit changed: %+v", toilet)
	}
}

func TestSpecialCareRouteRejectsChangedClinicalObservation(t *testing.T) {
	pool := testPool(t)
	for _, missing := range []bool{false, true} {
		name, expected := "altered", "special-care recorded source changed at B1-05/block/0"
		if missing {
			name, expected = "missing", "special-care recorded source coverage changed at B1-05"
		}
		t.Run(name, func(t *testing.T) {
			h := New(pool, aidraft.Disabled)
			h.finalize = bindingFinalizer
			h.reader = func(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
				if request.Book == 1 {
					module := request.Modules["B1-05"]
					if len(module.Blocks) == 0 || module.Blocks[0].Table == nil || len(module.Blocks[0].Table.Rows) != 2 {
						t.Fatal("negative route fixture lacks its actual clinical table")
					}
					if missing {
						module.Blocks = nil
						module.Gap = "No structured clinical history was supplied."
						request.Modules["B1-05"] = module
					} else {
						module.Blocks[0].Table.Rows[1][2] = "congenital"
					}
				}
				return bindingReader(ctx, request, options)
			}
			w := httptest.NewRecorder()
			h.BookGenerate(w, httptest.NewRequest(http.MethodPost, "/api/books/generate", strings.NewReader(specialCareComponentBody)))
			var response map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			var message string
			if err := json.Unmarshal(response["error"], &message); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusInternalServerError || len(response) != 1 || message != "book1 reader render failed: "+expected {
				t.Fatalf("wrong rejection or partial output: status=%d response=%s", w.Code, w.Body.String())
			}
		})
	}
}
