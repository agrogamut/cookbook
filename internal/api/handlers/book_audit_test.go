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

func auditPreparedBooks(refs []bookdocx.RecipeReference) [2]*bookdocx.ReaderDocument {
	return [2]*bookdocx.ReaderDocument{
		{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1", TemplateSHA256: "04ac1c951c0600fc77918a761b39314281822f08e889e96dcaa0ece333376dc7"}, RecipeReferences: append([]bookdocx.RecipeReference(nil), refs...), Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-49", Title: []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Complete daily planner"}}}}}, Content: bookdocx.Module{Gap: "No daily planner rows were selected for this generation."}}}}},
		{Document: bookdocx.Document{Book: 2, Language: "en"}, RecipeReferences: append([]bookdocx.RecipeReference(nil), refs...)},
	}
}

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
	set := book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{AgeMonths: 36}, RecipeHold: hold}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}, RecipeHold: hold}}
	n, raw, prepared, paired := auditSourceDocuments(t, s, set)
	resp := bookSetResponse{pdfs: [2][]byte{[]byte("synthetic returned book1 after annex"), []byte("synthetic returned book2")}, raw: raw, prepared: prepared, pairedReferences: paired}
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
		if got.Books[i].PreparedState != "prepared_document_observed" {
			t.Fatal("prepared output was not recorded")
		}
	}
	resp.pdfs[1] = nil
	if _, err := generationAudit(r, s, history, set, n, resp); err == nil {
		t.Fatal("missing PDF recorded as success")
	}
}

func TestGenerationAuditUsesExactPreparedDocument(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/books/generate", nil)
	s := profile.Stored{DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC)}
	recordInlineBookInput(r, s)
	set := book.Set{AsOf: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{AgeMonths: 36}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}, SelectionRuns: auditEmptySelection()}}
	image := []byte("synthetic picture metadata fixture")
	n, raw, prepared, paired := auditSourceDocuments(t, s, set)
	prepared[1].Nodes = append(prepared[1].Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "synthetic-picture", Content: bookdocx.Module{Blocks: []bookdocx.Block{{Source: "synthetic-source", Image: &bookdocx.Image{Data: image, MIMEType: "image/jpeg", WidthTwips: 200, HeightTwips: 100}}}}}})
	resp := bookSetResponse{pdfs: [2][]byte{[]byte("synthetic returned one"), []byte("synthetic returned two")}, raw: raw, prepared: prepared, pairedReferences: paired}
	got, err := generationAudit(r, s, profile.Stored{}, set, n, resp)
	if err != nil {
		t.Fatal(err)
	}
	b := got.Books[1]
	if b.PreparedState != "prepared_document_observed" || len(b.Modules) == 0 || b.Modules[len(b.Modules)-1].ID != "synthetic-picture" {
		t.Fatal("prepared module order not retained")
	}
	if len(b.BindingModules) == 0 || b.BindingModules[len(b.BindingModules)-1].ID == "synthetic-picture" || len(b.BindingEntries) != 0 {
		t.Fatal("binding and prepared states conflated")
	}
	if len(b.RenderedEntries) != 0 || len(b.RecipeReferences) != 0 {
		t.Fatal("empty paired outcome acquired entries")
	}
	if len(b.Pictures) != 1 || b.Pictures[0].SHA256 != bytesSHA256(image) || b.Pictures[0].Source != "synthetic-source" {
		t.Fatal("prepared picture provenance lost")
	}
}

func TestGenerationAuditSeparatesWithheldAndReturnedDOCX(t *testing.T) {
	s := profile.Stored{DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC)}
	set := book.Set{AsOf: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{AgeMonths: 36}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}, SelectionRuns: auditEmptySelection()}}
	n, raw, prepared, paired := auditSourceDocuments(t, s, set)
	resp := bookSetResponse{pdfs: [2][]byte{[]byte("pdf-one"), []byte("pdf-two")}, docx: [2][]byte{nil, []byte("returned document")}, raw: raw, prepared: prepared, pairedReferences: paired, docxAvailability: [2]book.ReaderDOCXAvailability{book.ReaderDOCXUnavailableParentProjection, book.ReaderDOCXAvailable}, sourceDOCXSHA256: [2]string{bytesSHA256([]byte("source document")), bytesSHA256([]byte("returned document"))}, sourceDOCXBytes: [2]int{len("source document"), len("returned document")}}
	r := httptest.NewRequest("POST", "/api/books/generate", nil)
	recordInlineBookInput(r, s)
	audit, err := generationAudit(r, s, profile.Stored{}, set, n, resp)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Books[1].RenderedDOCXSHA256 != bytesSHA256(resp.docx[1]) || audit.Books[1].RenderedDOCXBytes != len(resp.docx[1]) {
		t.Fatal("rendered document identity was lost")
	}
	if audit.Books[0].RenderedDOCXSHA256 != "" || audit.Books[0].RenderedDOCXBytes != 0 || audit.Books[0].DOCXAvailability != book.ReaderDOCXUnavailableParentProjection || audit.Books[0].SourceDOCXSHA256 != resp.sourceDOCXSHA256[0] || audit.Books[0].SourceDOCXBytes != resp.sourceDOCXBytes[0] {
		t.Fatal("withheld output or independent source identity was misreported")
	}
}

func TestPairedReferenceAuditUsesTrustedSnapshot(t *testing.T) {
	ref := bookdocx.RecipeReference{SourceKey: "source", RecipeID: "recipe", Title: "Dish", Meal: "Breakfast", Module: "B2-09"}
	matching := auditPreparedBooks([]bookdocx.RecipeReference{ref})
	empty := auditPreparedBooks(nil)
	hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
	base := book.Set{Book1: book.Book1{Metadata: book.Metadata{Language: "en"}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}}
	held := base
	held.Book2.RecipeHold = hold
	wrongBook := auditPreparedBooks(nil)
	wrongBook[0].Book = 2
	wrongLanguage := auditPreparedBooks(nil)
	wrongLanguage[1].Language = "bn"
	for _, tc := range []struct {
		name     string
		expected *book.PairedReferenceExpectation
		prepared [2]*bookdocx.ReaderDocument
		set      book.Set
		wantErr  bool
	}{
		{"available with source omission", &book.PairedReferenceExpectation{State: "available", Reason: "A separate source title was unavailable.", References: []bookdocx.RecipeReference{ref}}, matching, base, false},
		{"intentionally empty", &book.PairedReferenceExpectation{State: "none_selected", Reason: "No recipes appear in the generated book."}, empty, base, false},
		{"held", &book.PairedReferenceExpectation{State: "held", Reason: hold.Message}, empty, held, false},
		{"missing expectation", nil, empty, base, true},
		{"source gap unavailable", &book.PairedReferenceExpectation{State: "unavailable", Reason: "Source outcome is unavailable."}, empty, base, true},
		{"deleted pointer", &book.PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{ref}}, [2]*bookdocx.ReaderDocument{empty[0], matching[1]}, base, true},
		{"hold with pointer", &book.PairedReferenceExpectation{State: "held", Reason: hold.Message}, [2]*bookdocx.ReaderDocument{matching[0], empty[1]}, held, true},
		{"missing reason", &book.PairedReferenceExpectation{State: "none_selected"}, empty, base, true},
		{"both missing", &book.PairedReferenceExpectation{State: "none_selected", Reason: "None selected."}, [2]*bookdocx.ReaderDocument{}, base, true},
		{"book one missing", &book.PairedReferenceExpectation{State: "none_selected", Reason: "None selected."}, [2]*bookdocx.ReaderDocument{nil, empty[1]}, base, true},
		{"book two missing", &book.PairedReferenceExpectation{State: "none_selected", Reason: "None selected."}, [2]*bookdocx.ReaderDocument{empty[0], nil}, base, true},
		{"wrong book", &book.PairedReferenceExpectation{State: "none_selected", Reason: "None selected."}, wrongBook, base, true},
		{"wrong language", &book.PairedReferenceExpectation{State: "none_selected", Reason: "None selected."}, wrongLanguage, base, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pairedReferenceAudit(tc.expected, tc.prepared, tc.set)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v", err)
			}
			if err == nil && (got.State != tc.expected.State || got.Reason != tc.expected.Reason || len(got.References) != len(tc.expected.References)) {
				t.Fatal("expectation or source reason changed")
			}
		})
	}
	expected := &book.PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{ref}}
	got, err := pairedReferenceAudit(expected, matching, base)
	if err != nil {
		t.Fatal(err)
	}
	expected.References[0].Title = "Changed after audit"
	if got.References[0].Title != ref.Title {
		t.Fatal("audit shares the mutable expectation slice")
	}
}

func TestGenerationAuditRejectsMissingOrWrongPreparedBook(t *testing.T) {
	asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	s := profile.Stored{DateOfBirth: asOf.AddDate(-3, 0, 0)}
	set := book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}}
	for _, tc := range []struct {
		name   string
		mutate func(*[2]*bookdocx.ReaderDocument)
	}{
		{"both missing", func(p *[2]*bookdocx.ReaderDocument) { p[0], p[1] = nil, nil }},
		{"book one missing", func(p *[2]*bookdocx.ReaderDocument) { p[0] = nil }},
		{"book two missing", func(p *[2]*bookdocx.ReaderDocument) { p[1] = nil }},
		{"wrong book", func(p *[2]*bookdocx.ReaderDocument) { p[0].Book = 2 }},
		{"wrong language", func(p *[2]*bookdocx.ReaderDocument) { p[1].Language = "bn" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared := auditPreparedBooks(nil)
			tc.mutate(&prepared)
			resp := bookSetResponse{prepared: prepared, pdfs: [2][]byte{[]byte("pdf-one"), []byte("pdf-two")}, pairedReferences: &book.PairedReferenceExpectation{State: "none_selected", Reason: "No recipes appear in the generated book."}}
			r := httptest.NewRequest("POST", "/api/books/generate.printed", nil)
			recordInlineBookInput(r, s)
			audit, err := generationAudit(r, s, profile.Stored{}, set, book.NativeSet{}, resp)
			if err == nil || audit.PairedReferences != nil || audit.GenerationID != "" {
				t.Fatal("missing or mismatched prepared document produced an audit")
			}
		})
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
			hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
			set := book.Set{AsOf: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{AgeMonths: 36}, RecipeHold: hold}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}, RecipeHold: hold}}
			n, raw, prepared, paired := auditSourceDocuments(t, s, set)
			resp := bookSetResponse{pdfs: [2][]byte{[]byte("synthetic first returned bytes"), []byte("synthetic second returned bytes")}, raw: raw, prepared: prepared, pairedReferences: paired}
			got, err := generationAudit(r, s, s, set, n, resp)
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
