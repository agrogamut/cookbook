package book

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
)

func navigationPrescriptionFixture(t *testing.T) ([]byte, navigationDocument, Book1) {
	t.Helper()
	photo, err := ParsePhoto("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAFklEQVR4nGOUC+hhYGBgYmBgYGBgAAALdAD+3y8XygAAAABJRU5ErkJggg==", "Original caption 0.005 mg")
	if err != nil {
		t.Fatal(err)
	}
	book := Book1{Metadata: Metadata{Language: "en", PrescriptionPhoto: photo}, Child: ChildSummary{DisplayName: "Original <child>"}}
	nav := navigationDocument{Book: 1, Contents: []navigationContents{{RowSlot: "contents/row", Target: "first"}}, Targets: []navigationTarget{{ID: "first"}}}
	doc := []byte(fmt.Sprintf(`<html><head></head><body><table><tbody><tr><td><p id="contents/row/c1/p1">First</p></td><td>Title</td><td>Purpose</td><td>?</td></tr></tbody></table><section data-module="B1-60"><p>%s</p></section></body></html>`, html.EscapeString(navigationPrescriptionScope)))
	return doc, nav, book
}

func TestNavigationPrescriptionRetainsUploadAndScopesWrapper(t *testing.T) {
	doc, nav, book := navigationPrescriptionFixture(t)
	original := bytes.Clone(doc)
	body, got, omissions, err := appendNavigationPrescription(context.Background(), doc, nav, book, aidraft.Disabled)
	if err != nil {
		t.Fatal(err)
	}
	if len(omissions) != 0 || len(got.Targets) != 2 || len(got.Contents) != 2 || !bytes.Equal(doc, original) || len(nav.Targets) != 1 {
		t.Fatal("annex mutated original document or inventory")
	}
	for _, text := range []string{string(book.Metadata.PrescriptionPhoto.DataURI), html.EscapeString(book.Metadata.PrescriptionPhoto.Caption), "Original &lt;child&gt;", "break-before:page", "The doctor&#39;s own prescription, attached as provided."} {
		if !strings.Contains(string(body), text) {
			t.Fatalf("missing preserved wrapper value %q", text)
		}
	}
	if strings.Count(string(body), "<html") != 1 || strings.Count(string(body), "<body") != 1 || strings.Contains(string(body), "separately numbered") || strings.Contains(string(body), "Footer page numbers restart") {
		t.Fatal("nested document or obsolete numbering instruction")
	}
	standalone, _, _, err := prescriptionDocument(context.Background(), book, aidraft.Disabled)
	if err != nil || !strings.Contains(string(standalone), "Footer page numbers restart") {
		t.Fatal("standalone annex contract changed")
	}
}

func TestNavigationPrescriptionCurrentPreparationPreservesCaption(t *testing.T) {
	stored, set := navigationPreparationFixture(t, "available")
	_, _, source := navigationPrescriptionFixture(t)
	photo := *source.Metadata.PrescriptionPhoto
	photo.Caption = "Scan #123 <recorded> & R-9"
	set.Book1.Metadata.PrescriptionPhoto = &photo
	prepared, expected := navigationPrepareCurrentPair(t, stored, set)
	result := prepared[0]
	nav, err := nativeNavigation(*result.PreparedDocument)
	if err != nil {
		t.Fatal(err)
	}
	nav, err = bindNativeNavigationPurposes(result.HTML, nav, *result.PreparedDocument)
	if err != nil {
		t.Fatal(err)
	}
	body, err := applyNavigationOccurrences(result.HTML, *result.PreparedDocument, true)
	if err != nil {
		t.Fatal(err)
	}
	body, err = applyNativeNavigation(body, nav)
	if err != nil {
		t.Fatal(err)
	}
	body, _, omissions, err := appendNavigationPrescription(context.Background(), body, nav, set.Book1, aidraft.Disabled)
	if err != nil || len(omissions) != 0 {
		t.Fatalf("current-source prescription annex: %v, omissions=%v", err, omissions)
	}
	labels, err := newParentLabels(ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(body)
	if err := validateNavigationPrescriptionHTML(body, labels, &photo); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, body) || !strings.Contains(string(body), string(photo.DataURI)) || !strings.Contains(string(body), html.EscapeString(photo.Caption)) {
		t.Fatal("current-source annex changed the uploaded image or caption")
	}
	if validateParentHTML(body, labels) == nil {
		t.Fatal("caption did not exercise the ordinary prose guard")
	}
	if err := validateReaderPreparation(result, set, expected); err != nil {
		t.Fatalf("annex changed sealed source preparation: %v", err)
	}
	changed := []byte(strings.Replace(string(body), "Scan #123", "Scan #124", 1))
	if err := validateNavigationPrescriptionHTML(changed, labels, &photo); err == nil {
		t.Fatal("changed caption passed the current-source annex boundary")
	}
}

func TestNavigationPrescriptionRejectsChangedSources(t *testing.T) {
	for _, change := range []string{"note", "module", "contents", "invalid_image", "duplicate"} {
		t.Run(change, func(t *testing.T) {
			doc, nav, book := navigationPrescriptionFixture(t)
			switch change {
			case "note":
				doc = []byte(strings.ReplaceAll(string(doc), "separately numbered annex", "different annex"))
			case "module":
				doc = []byte(strings.ReplaceAll(string(doc), "B1-60", "different"))
			case "contents":
				doc = []byte(strings.ReplaceAll(string(doc), "contents/row/c1/p1", "different"))
			case "invalid_image":
				book.Metadata.PrescriptionPhoto = &ChildPhoto{DataURI: "data:application/pdf;base64,JVBERi0="}
			case "duplicate":
				doc = []byte(strings.Replace(string(doc), "<body>", `<body><p id="`+navigationID(1, "annex", "prescription-image")+`">duplicate</p>`, 1))
			}
			if body, _, _, err := appendNavigationPrescription(context.Background(), doc, nav, book, aidraft.Disabled); err == nil || len(body) != 0 {
				t.Fatal("changed source accepted")
			}
		})
	}
}

func TestNavigationPrescriptionPreservesRecordedCaptionBoundary(t *testing.T) {
	for _, caption := range []string{"Scan #123", "Scan #123 <recorded> & R-9", "Scan #123\r\nRecorded label", ""} {
		t.Run(caption, func(t *testing.T) {
			doc, nav, book := navigationPrescriptionFixture(t)
			book.Metadata.PrescriptionPhoto.Caption = caption
			body, _, _, err := appendNavigationPrescription(context.Background(), doc, nav, book, aidraft.Disabled)
			if err != nil {
				t.Fatal(err)
			}
			labels, err := newParentLabels(ReaderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			before := bytes.Clone(body)
			if err := validateNavigationPrescriptionHTML(body, labels, book.Metadata.PrescriptionPhoto); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, body) {
				t.Fatal("caption validation changed delivered HTML")
			}
			if caption != "" && validateParentHTML(body, labels) == nil {
				t.Fatal("caption control does not exercise the ordinary prose guard")
			}
		})
	}
	for _, change := range []string{"caption", "duplicate", "markup", "image", "boundary", "surrounding", "wrapper"} {
		t.Run(change, func(t *testing.T) {
			doc, nav, book := navigationPrescriptionFixture(t)
			book.Metadata.PrescriptionPhoto.Caption = "Scan #123"
			body, _, _, err := appendNavigationPrescription(context.Background(), doc, nav, book, aidraft.Disabled)
			if err != nil {
				t.Fatal(err)
			}
			text := string(body)
			switch change {
			case "caption":
				text = strings.Replace(text, "Scan #123", "Scan #124", 1)
			case "duplicate":
				text = strings.Replace(text, "</figcaption>", "</figcaption><figcaption>Scan #123</figcaption>", 1)
			case "markup":
				text = strings.Replace(text, "Scan #123", "<span>Scan #123</span>", 1)
			case "image":
				text = strings.Replace(text, string(book.Metadata.PrescriptionPhoto.DataURI), "data:image/png;base64,changed", 1)
			case "boundary":
				text = strings.Replace(text, `id="`+navigationID(1, "annex", "prescription-image")+`"`, `id="changed"`, 1)
			case "surrounding":
				text = strings.Replace(text, "<body>", "<body><p>Scan #123</p>", 1)
			case "wrapper":
				text = strings.Replace(text, "Supplied prescription annex.", "Supplied prescription annex. MG-UNRESOLVED", 1)
			}
			if text == string(body) {
				t.Fatal("caption control did not change its intended target")
			}
			labels, err := newParentLabels(ReaderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := validateNavigationPrescriptionHTML([]byte(text), labels, book.Metadata.PrescriptionPhoto); err == nil {
				t.Fatal("changed caption boundary or unguarded surrounding text accepted")
			}
		})
	}
}
