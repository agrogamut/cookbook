package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestGenerationAuditBindsRequestSnapshotAndReturnedBytes(t *testing.T) {
	body := "{ \"date_of_birth\": \"2023-11-15\", \"child_id\": \"SYN-AUDIT\", \"conditions\": [] }\n"
	r := httptest.NewRequest("POST", "/api/books/generate.printed", strings.NewReader(body))
	w := httptest.NewRecorder()
	var decoded generateRequest
	if err := decodeBookBody(w, r, maxGenerateBody, &decoded); err != nil {
		t.Fatal(err)
	}
	s, err := decoded.toStored()
	if err != nil {
		t.Fatal(err)
	}
	recordInlineBookInput(r, s)
	history := s
	history.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	s.LinkedSwallowingConcern = history.HasRecordedSwallowingConcern()
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	set := book.Set{AsOf: asOf, Book1: book.Book1{Child: book.ChildSummary{AgeMonths: 36}}, Book2: book.Book2{RecipeHold: hold}}
	n := book.NativeSet{Books: [2]bookdocx.Request{
		{Modules: map[string]bookdocx.Module{"B1-03": {Blocks: []bookdocx.Block{{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: hold.Message}}}}}}}},
		{Modules: map[string]bookdocx.Module{"B2-09": {Suppressed: true, Gap: hold.Message}}},
	}}
	resp := bookSetResponse{pdfs: [2][]byte{[]byte("synthetic returned book1 after annex"), []byte("synthetic returned book2")}}
	got, err := generationAudit(r, s, history, set, n, resp)
	if err != nil {
		t.Fatal(err)
	}
	if got.RequestBody.SHA256 != bytesSHA256([]byte(body)) || got.RequestBody.Bytes != len(body) {
		t.Fatal("accepted request bytes not retained")
	}
	wantSaved, _ := snapshotSHA256(history)
	wantProfile, _ := snapshotSHA256(s)
	if got.SavedProfileSHA256 != wantSaved || got.ProfileSHA256 != wantProfile || wantSaved == wantProfile {
		t.Fatal("decision snapshots conflated")
	}
	if !got.RequestProfileSupplied || got.RequestRecordedConcern || !got.NormalizedRecordedConcern || !got.SavedRecordedConcern || got.ActiveConcern || got.RecipeHold == nil {
		t.Fatal("raw versus active concern lost")
	}
	if got.InputMode != "child_linked_inline" || got.AuthorizedChildID != "SYN-AUDIT" || got.FallbackState != "not_run_due_to_hold" {
		t.Fatal("decision provenance lost")
	}
	if !strings.HasPrefix(got.PlanContract, "unsupported:") || len(got.SelectedRecipes) != 0 || len(got.Books[1].BindingEntries) != 0 {
		t.Fatal("unsupported plan or held selection misreported")
	}
	for i, pdf := range resp.pdfs {
		if got.Books[i].PDFSHA256 != bytesSHA256(pdf) || got.Books[i].PDFBytes != len(pdf) {
			t.Fatal("returned bytes mismatch")
		}
	}
	resp.pdfs[1] = nil
	if _, err := generationAudit(r, s, history, set, n, resp); err == nil {
		t.Fatal("missing PDF recorded as success")
	}
}

func TestBookBodyRejectsOversizeAndTrailingJSON(t *testing.T) {
	for _, body := range []string{`{"date_of_birth":"2023-11-15"} {}`, strings.Repeat(" ", 100)} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var out generateRequest
		if err := decodeBookBody(httptest.NewRecorder(), r, 64, &out); err == nil {
			t.Fatal("invalid bounded body accepted")
		}
		if _, ok := r.Context().Value(bookRequestDigestKey{}).(bookRequestDigest); ok {
			t.Fatal("failed decode recorded as accepted")
		}
	}
}

func TestGenerationAuditStoredOptionsAreNotInlineProfile(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			body := ""
			if method == "POST" {
				body = `{"clinical_marker":""}`
			}
			r := httptest.NewRequest(method, "/api/books/SYN-AUDIT/preview", strings.NewReader(body))
			if _, ok := decodeStoredBookOptions(httptest.NewRecorder(), r); !ok {
				t.Fatal("valid stored options rejected")
			}
			recordBookInput(r, bookInputProvenance{Mode: "stored_profile"})
			onset := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
			expiry := 7
			s := profile.Stored{ChildID: "SYN-AUDIT", DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC), Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}}
			set := book.Set{AsOf: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Book1: book.Book1{Child: book.ChildSummary{AgeMonths: 36}}, Book2: book.Book2{RecipeHold: (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()}}
			resp := bookSetResponse{pdfs: [2][]byte{[]byte("synthetic first returned bytes"), []byte("synthetic second returned bytes")}}
			got, err := generationAudit(r, s, s, set, book.NativeSet{}, resp)
			if err != nil {
				t.Fatal(err)
			}
			if got.InputMode != "stored_profile" || got.RequestProfileSupplied || got.RequestRecordedConcern || !got.NormalizedRecordedConcern || !got.SavedRecordedConcern || got.ActiveConcern {
				t.Fatal("stored concern attributed to options request")
			}
			if got.RequestBody.SHA256 != bytesSHA256([]byte(body)) {
				t.Fatal("options bytes lost")
			}
		})
	}
}
