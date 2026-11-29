package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestSourceRejectionDoesNotReturnPartialBookSet(t *testing.T) {
	pool := testPool(t)
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			h := New(pool, aidraft.Disabled)
			calls := 0
			h.reader = func(_ context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
				calls++
				if request.Book != 1 || options.ExpectedBook != 1 || options.ExpectedLanguage != language {
					t.Fatalf("unexpected reader identity: book=%d expected=%d language=%q", request.Book, options.ExpectedBook, options.ExpectedLanguage)
				}
				return book.ReaderResult{}, fmt.Errorf("Book 1 source is unavailable in %s", language)
			}
			s := profile.Stored{DisplayName: "Synthetic source rejection", DateOfBirth: time.Now().UTC().AddDate(0, -36, 0), LanguageID: language}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/books/generate", nil)
			recordInlineBookInput(req, s)
			response, _, ok := h.renderSetWithPhotos(rec, req, s, nil, nil, nil)
			if ok || calls != 1 || rec.Code != http.StatusInternalServerError {
				t.Fatalf("rejection accepted: success=%t calls=%d status=%d", ok, calls, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "Book 1 source is unavailable in "+language) || strings.Contains(rec.Body.String(), "data:application/pdf") {
				t.Fatalf("unexpected response: %s", rec.Body.String())
			}
			if response.Audit != nil || len(response.pdfs[0]) != 0 || len(response.pdfs[1]) != 0 || len(response.docx[0]) != 0 || len(response.docx[1]) != 0 {
				t.Fatal("rejected render returned documents or a success audit")
			}
		})
	}
}
