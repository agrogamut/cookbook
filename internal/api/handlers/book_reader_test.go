package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestReaderPreservesSharedSnapshotAndDocumentContract(t *testing.T) {
	pool := testPool(t)
	// The reader adapter must not require the old converter executable at initialization.
	t.Setenv("PATH", t.TempDir())
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			h := New(pool, aidraft.Disabled)
			if h.reader == nil {
				t.Fatal("reader not initialized")
			}
			s := profile.Stored{
				DisplayName: "Synthetic reader child",
				DateOfBirth: time.Now().UTC().AddDate(0, -36, 0), LanguageID: language,
			}
			photo, err := book.ParsePhoto("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAFklEQVR4nGOUC+hhYGBgYmBgYGBgAAALdAD+3y8XygAAAABJRU5ErkJggg==", "Synthetic portrait")
			if err != nil {
				t.Fatal(err)
			}
			type contextKey struct{}
			ctx := context.WithValue(context.Background(), contextKey{}, language)
			var options book.ReaderOptions
			var results [2]book.ReaderResult
			calls := 0
			h.finalize = bindingFinalizer
			h.reader = func(gotCtx context.Context, request bookdocx.Request, got book.ReaderOptions) (book.ReaderResult, error) {
				calls++
				if gotCtx.Value(contextKey{}) != language || request.Book != calls || request.Language != language {
					t.Fatalf("reader context/order/language changed: book=%d language=%s", request.Book, request.Language)
				}
				if got.Book1 == nil || got.Book2 == nil {
					t.Fatal("shared assembly missing")
				}
				if calls == 1 {
					options = got
				} else if options.Book1 != got.Book1 || options.Book2 != got.Book2 {
					t.Fatal("reader received a different assembly for Book2")
				}
				if got.Book1.Child.DisplayName != s.DisplayName || got.Book1.Child.Photo != photo || got.Book1.Metadata.ParentsPhoto != photo {
					t.Fatal("recorded identity or uploads changed")
				}
				wantModules := 63
				if request.Book == 2 {
					wantModules = 56
				}
				if len(request.Modules) != wantModules {
					t.Fatalf("book%d modules=%d want=%d", request.Book, len(request.Modules), wantModules)
				}
				if request.Book == 1 {
					for _, module := range []string{"B1-01", "B1-63"} {
						found := false
						for _, block := range request.Modules[module].Blocks {
							if block.Image != nil && len(block.Image.Data) > 0 && block.Image.Alt == photo.Caption {
								found = true
							}
						}
						if !found {
							t.Fatalf("full uploaded image missing from %s", module)
						}
					}
				}
				result, err := bindingReader(gotCtx, request, got)
				if err != nil {
					return result, err
				}
				result.PDF = []byte(fmt.Sprintf("%%PDF-1.4\n%% synthetic reader book%d %s\n%%%%EOF", request.Book, language))
				result.Omissions = append(result.Omissions, bookdocx.Omission{Module: fmt.Sprintf("B%d-01", request.Book), Reason: "Synthetic reader omission"})
				results[request.Book-1] = result
				return result, nil
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/books/generate", nil).WithContext(ctx)
			recordInlineBookInput(req, s)
			response, _, ok := h.renderSetWithPhotos(rec, req, s, photo, photo, nil)
			if language != "en" {
				if ok || calls != 0 || rec.Code != http.StatusInternalServerError || !reflect.DeepEqual(response, bookSetResponse{}) {
					t.Fatalf("unavailable source returned output: reader calls=%d success=%t status=%d", calls, ok, rec.Code)
				}
				var failure map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil {
					t.Fatal(err)
				}
				want := fmt.Sprintf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", language)
				if len(failure) != 1 || failure["error"] != want {
					t.Fatalf("unexpected source refusal: %s", rec.Body.String())
				}
				return
			}
			if !ok || calls != 2 {
				t.Fatalf("reader calls=%d success=%t response=%s", calls, ok, rec.Body.String())
			}
			if response.ChildID != "" || response.Audit == nil || response.Audit.InputMode != "free_inline" || response.Audit.AuthorizedChildID != "" || response.Audit.SavedProfileSHA256 != "" {
				t.Fatal("unlinked reader fixture acquired saved-record provenance")
			}
			for i, result := range results {
				if result.RawDocument == nil || result.PreparedDocument == nil || result.RawDocument == result.PreparedDocument || len(result.RawDocument.DOCX) != 0 {
					t.Fatalf("book%d lost distinct raw and prepared observations", i+1)
				}
				if response.Audit.Books[i].PreparedState != "prepared_document_observed" || response.Audit.Books[i].PDFSHA256 != bytesSHA256(result.PDF) {
					t.Fatalf("book%d observed document or returned bytes were not audited", i+1)
				}
				if !bytes.Equal(response.pdfs[i], result.PDF) || !bytes.Equal(response.docx[i], result.DOCX) {
					t.Fatalf("book%d PDF or DOCX changed after rendering", i+1)
				}
				preview := response.Book1
				omissions := response.Book1Omissions
				if i == 1 {
					preview, omissions = response.Book2, response.Book2Omissions
				}
				if !bytes.Equal(previewPDF(t, preview), result.PDF) {
					t.Fatalf("book%d preview does not contain final PDF bytes", i+1)
				}
				if !slices.Contains(omissions, fmt.Sprintf("B%d-01: Synthetic reader omission", i+1)) {
					t.Fatalf("book%d reader omission lost", i+1)
				}
			}
			encoded, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &wire); err != nil {
				t.Fatal(err)
			}
			for i, result := range results {
				for suffix, want := range map[string]string{"layout_version": book.ReaderLayoutVersion, "template_sha256": result.TemplateSHA256} {
					var got string
					if err := json.Unmarshal(wire[fmt.Sprintf("book%d_%s", i+1, suffix)], &got); err != nil || got != want || got == "" {
						t.Fatalf("book%d %s=%q want=%q error=%v", i+1, suffix, got, want, err)
					}
				}
			}
		})
	}
}

func TestBindingReaderAuditRequiresObservedDocuments(t *testing.T) {
	h := New(testPool(t), aidraft.Disabled)
	body := fmt.Sprintf(`{"display_name":"Synthetic audit reader","date_of_birth":%q,"language_id":"en"}`, time.Now().UTC().AddDate(0, -36, 0).Format(dateLayout))
	run := func(t *testing.T) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.BookGenerate(w, httptest.NewRequest(http.MethodPost, "/api/books/generate", strings.NewReader(body)))
		return w
	}
	h.finalize = bindingFinalizer
	h.reader = bindingReader
	positive := run(t)
	if positive.Code != http.StatusOK {
		t.Fatalf("positive control status=%d: %s", positive.Code, positive.Body.String())
	}
	var accepted bookSetResponse
	if err := json.Unmarshal(positive.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.Audit == nil || accepted.Audit.PairedReferences == nil || accepted.Audit.PairedReferences.State != "available" || len(accepted.Audit.PairedReferences.References) == 0 {
		t.Fatal("positive control lacks observed selected recipe references")
	}
	for _, tc := range []struct {
		name    string
		mutate  func(*testing.T, *book.ReaderResult)
		wantErr string
	}{
		{"missing raw", func(_ *testing.T, result *book.ReaderResult) { result.RawDocument = nil }, "fixed guidance raw observation is unavailable or contains document bytes"},
		{"missing prepared", func(_ *testing.T, result *book.ReaderResult) { result.PreparedDocument = nil }, "book1 prepared paired reference observation is unavailable"},
		{"changed paired reference", func(t *testing.T, result *book.ReaderResult) {
			refs := result.PreparedDocument.RecipeReferences
			if len(refs) == 0 {
				t.Fatal("negative control lacks its selected reference")
			}
			refs[0].Title += " changed"
		}, "prepared paired recipe references do not match the generation snapshot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.finalize = bindingFinalizer
			h.reader = func(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
				result, err := bindingReader(ctx, request, options)
				if err == nil && request.Book == 1 {
					tc.mutate(t, &result)
				}
				return result, err
			}
			w := run(t)
			var response map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			var message string
			if err := json.Unmarshal(response["error"], &message); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusInternalServerError || len(response) != 1 || message != "generation audit failed: "+tc.wantErr {
				t.Fatalf("invalid observation escaped audit: status=%d response=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestReaderCancellationDoesNotReturnPartialSet(t *testing.T) {
	pool := testPool(t)
	for _, failBook := range []int{1, 2} {
		t.Run(fmt.Sprintf("book%d", failBook), func(t *testing.T) {
			h := New(pool, aidraft.Disabled)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			h.finalize = bindingFinalizer
			h.reader = func(gotCtx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
				calls++
				if request.Book == failBook {
					cancel()
					return book.ReaderResult{}, gotCtx.Err()
				}
				return bindingReader(gotCtx, request, options)
			}
			s := profile.Stored{DisplayName: "Synthetic cancellation", DateOfBirth: time.Now().UTC().AddDate(0, -36, 0)}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/books/generate", nil).WithContext(ctx)
			recordInlineBookInput(req, s)
			response, set, ok := h.renderSetWithPhotos(rec, req, s, nil, nil, nil)
			if ok || rec.Code != http.StatusInternalServerError || calls != failBook || set.ChildID != "" {
				t.Fatalf("partial render accepted: success=%t status=%d calls=%d child=%q", ok, rec.Code, calls, set.ChildID)
			}
			if !strings.Contains(rec.Body.String(), context.Canceled.Error()) || strings.Contains(rec.Body.String(), "data:application/pdf") {
				t.Fatalf("unexpected render error response: %s", rec.Body.String())
			}
			for i := range response.pdfs {
				if len(response.pdfs[i]) != 0 || len(response.docx[i]) != 0 {
					t.Fatal("partial document returned after cancellation")
				}
			}
		})
	}
}
