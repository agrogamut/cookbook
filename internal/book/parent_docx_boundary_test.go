package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func TestParentDOCXBoundary(t *testing.T) {
	for _, book := range []int{1, 2} {
		for _, language := range []string{"en", "bn", "hi"} {
			t.Run(fmt.Sprintf("book%d-%s", book, language), func(t *testing.T) {
				content := readerFixture(t, book, language)
				source := append([]byte(nil), content.DOCX...)
				if len(source) == 0 || !strings.Contains(nativeDocumentXML(t, source), fmt.Sprintf("B%d-01", book)) {
					t.Fatal("positive control does not contain the master identifier")
				}
				nodes := nativeObjectHash(content.Nodes)
				identity := content.Document
				identity.DOCX = nil
				availability, hash, length, err := applyReaderDOCXBoundary(&content)
				if err != nil || hash != fmt.Sprintf("%x", sha256.Sum256(source)) || length != len(source) {
					t.Fatalf("source provenance mismatch: %s %d %v", hash, length, err)
				}
				if nativeObjectHash(content.Nodes) != nodes {
					t.Fatal("boundary modified reader content")
				}
				if book == 1 {
					if availability != ReaderDOCXUnavailableParentProjection || len(content.DOCX) != 0 {
						t.Fatal("Book 1 source bytes escaped the boundary")
					}
					if !reflect.DeepEqual(content.Document, identity) {
						t.Fatal("source identity or omissions changed")
					}
					if output, err := new(bookdocx.Converter).PDF(context.Background(), content.Document); err == nil || len(output) != 0 {
						t.Fatal("withheld DOCX was accepted for conversion")
					}
				} else if availability != ReaderDOCXAvailable || !bytes.Equal(content.DOCX, source) {
					t.Fatal("Book 2 source bytes changed")
				}
			})
		}
	}
}

func TestParentDOCXBoundaryRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  *bookdocx.ReaderDocument
	}{
		{"nil", nil},
		{"empty", &bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1}}},
		{"oversized", &bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, DOCX: make([]byte, bookdocx.MaxDOCXBytes+1)}}},
		{"unknown book", &bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 3, DOCX: []byte("test")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, digest, size, err := applyReaderDOCXBoundary(tc.doc)
			if err == nil || state != "" || digest != "" || size != 0 {
				t.Fatal("invalid source produced a successful availability or provenance")
			}
		})
	}
	for _, tc := range []struct {
		name    string
		request bookdocx.Request
		options ReaderOptions
		cancel  bool
	}{
		{"unknown master", bookdocx.Request{Book: 1, Language: "en", Version: "unknown"}, ReaderOptions{Book1: &Book1{}, ExpectedBook: 1, ExpectedLanguage: "en"}, false},
		{"identity mismatch", bookdocx.Request{Book: 1, Language: "en", Version: "v1"}, ReaderOptions{Book1: &Book1{}, ExpectedBook: 1, ExpectedLanguage: "hi"}, false},
		{"unknown contract", bookdocx.Request{Book: 1, Language: "en", Version: "v1"}, ReaderOptions{Book1: &Book1{}, ExpectedBook: 1, ExpectedLanguage: "en", Book1SourceContract: 255}, false},
		{"canceled", bookdocx.Request{Book: 1, Language: "en", Version: "v1"}, ReaderOptions{Book1: &Book1{}, ExpectedBook: 1, ExpectedLanguage: "en"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			result, err := RenderReader(ctx, tc.request, tc.options)
			if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
				t.Fatal("failed reader returned bytes or provenance")
			}
		})
	}
}

func TestRawReaderSnapshotIsolation(t *testing.T) {
	content := bookdocx.ReaderDocument{
		Document:         bookdocx.Document{DOCX: []byte("private"), Omissions: []bookdocx.Omission{{Module: "B1-01", Reason: "missing"}}},
		Nodes:            []bookdocx.ReaderNode{{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Original"}}}}}},
		RecipeReferences: []bookdocx.RecipeReference{{Title: "Original", Meal: "Lunch"}},
	}
	raw := rawReaderSnapshot(content)
	prepared, err := PrepareParentReader(content, ReaderOptions{Book1SourceContract: Book1SourceLegacyUnbound})
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.DOCX) != 0 || len(prepared.Nodes) != 1 || len(prepared.RecipeReferences) != 1 || len(prepared.Omissions) != 1 {
		t.Fatal("isolation controls were not present")
	}
	prepared.Nodes[0].Paragraph.Runs[0].Text = "Changed"
	prepared.RecipeReferences[0].Title = "Changed"
	prepared.Omissions[0].Reason = "Changed"
	if raw.Nodes[0].Paragraph.Runs[0].Text != "Original" || raw.RecipeReferences[0].Title != "Original" || raw.Omissions[0].Reason != "missing" {
		t.Fatal("prepared mutation changed the raw snapshot")
	}
}

func TestParentDOCXBoundaryRejectsSourceDrift(t *testing.T) {
	s, set := heldContextFixture(t)
	native := NativeBindings(s, set)
	request := native.Books[0]
	pair := native.PairedReferenceExpectation()
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
	original, err := bookdocx.ReadContent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	var valid bytes.Buffer
	if err := RenderReaderHTML(&valid, original, options); err != nil || valid.Len() == 0 {
		t.Fatalf("source drift positive control failed: %v", err)
	}
	module := request.Modules["B1-28"]
	found := false
	for i := range module.Blocks {
		if module.Blocks[i].Source != "" && module.Blocks[i].Paragraph != nil && len(module.Blocks[i].Paragraph.Runs) > 0 {
			module.Blocks[i].Paragraph.Runs[0].Text += " altered"
			found = true
			break
		}
	}
	if !found {
		t.Fatal("source drift control lacks a fixed paragraph")
	}
	request.Modules["B1-28"] = module
	result, err := RenderReader(context.Background(), request, options)
	if err == nil || !reflect.DeepEqual(result, ReaderResult{}) {
		t.Fatal("source drift returned bytes or provenance")
	}
}

func TestParentDOCXBoundaryPDF(t *testing.T) {
	if os.Getenv("BOOK_PARENT_DOCX_BOUNDARY_PDF") != "1" {
		t.Skip("requires the coordinated local PDF window")
	}
	defer ShutdownBrowser()
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			s, set := heldContextFixture(t)
			s.LinkedSwallowingConcern = held
			set = heldSet(s, set)
			native := NativeBindings(s, set)
			request := native.Books[0]
			pair := native.PairedReferenceExpectation()
			if held && (len(set.Book2.MealSections) != 0 || len(set.RecipeReferences) != 0 || len(request.RecipeReferences) != 0) {
				t.Fatal("held input retained recipes or paired references")
			}
			original, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			sourceHash := fmt.Sprintf("%x", sha256.Sum256(original.DOCX))
			if !strings.Contains(nativeDocumentXML(t, original.DOCX), "B1-01") {
				t.Fatal("positive control lost the original master identifier")
			}
			before := nativeObjectHash(set)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			result, err := RenderReader(ctx, request, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair})
			if err != nil {
				t.Fatal(err)
			}
			if result.DOCXAvailability != ReaderDOCXUnavailableParentProjection || result.SourceDOCXSHA256 != sourceHash || result.SourceDOCXBytes != len(original.DOCX) || len(result.DOCX) != 0 || result.RawDocument == nil || len(result.RawDocument.DOCX) != 0 || result.PreparedDocument == nil || len(result.PreparedDocument.DOCX) != 0 {
				t.Fatal("returned source identity or DOCX withholding differs")
			}
			if !reflect.DeepEqual(result.RawDocument.Nodes, original.Nodes) || !reflect.DeepEqual(result.RawDocument.RecipeReferences, original.RecipeReferences) {
				t.Fatal("preparation changed the retained raw source snapshot")
			}
			if held && len(result.PreparedDocument.RecipeReferences) != 0 {
				t.Fatal("held prepared document retained paired references")
			}
			if !bytes.HasPrefix(result.PDF, []byte("%PDF-")) || len(result.HTML) == 0 || nativeObjectHash(set) != before {
				t.Fatal("PDF, HTML or input preservation failed")
			}
			text, err := pdfText(t, result.PDF)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(text, "B1-01") || (held && !strings.Contains(strings.Join(strings.Fields(text), " "), models.SwallowingReviewMessage)) {
				t.Fatal("PDF lost its parent or held context")
			}
			var legacy bytes.Buffer
			if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil || legacy.Len() == 0 {
				t.Fatalf("legacy HTML failed: %v", err)
			}
			rawHash := nativeObjectHash(result.RawDocument)
			if len(result.PreparedDocument.Nodes) == 0 {
				t.Fatal("prepared document has no nodes for isolation control")
			}
			result.PreparedDocument.Nodes[0] = bookdocx.ReaderNode{}
			if len(result.PreparedDocument.RecipeReferences) > 0 {
				result.PreparedDocument.RecipeReferences[0].Title = "changed"
			}
			if len(result.PreparedDocument.Omissions) > 0 {
				result.PreparedDocument.Omissions[0].Reason = "changed"
			}
			if nativeObjectHash(result.RawDocument) != rawHash {
				t.Fatal("prepared mutations changed the raw snapshot")
			}
			t.Logf("held=%t source=%s source_bytes=%d returned_docx_bytes=%d pdf_sha256=%x pdf_bytes=%d", held, sourceHash, len(original.DOCX), len(result.DOCX), sha256.Sum256(result.PDF), len(result.PDF))
		})
	}
}
