package book

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func navigationLegacyPrescriptionFixture(t *testing.T, caption string) (Set, PairedReferenceExpectation) {
	t.Helper()
	_, set := navigationPreparationFixture(t, "available")
	_, _, source := navigationPrescriptionFixture(t)
	photo, err := ParsePhoto(string(source.Metadata.PrescriptionPhoto.DataURI), caption)
	if err != nil {
		t.Fatal(err)
	}
	set.Book1.Metadata.PrescriptionPhoto = photo
	set.Book1.Sections = []Section{recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections))}
	set.Book1.SignoffCredits = []CreditRow{{Role: "Recorded reviewer", Name: "Synthetic reviewer"}}
	set.Book2.SignoffCredits = append([]CreditRow(nil), set.Book1.SignoffCredits...)
	expected := PairedReferenceExpectation{State: "available"}
	for _, ref := range set.RecipeReferences {
		expected.References = append(expected.References, ref.Pointer)
	}
	return set, expected
}

func TestNavigationLegacyPrescriptionPublicHTML(t *testing.T) {
	for _, caption := range []string{"Scan #123 & original", "Scan #123 <recorded> & R-9", "Scan #123\r\nRecorded label", "parent_reported #123", ""} {
		t.Run(caption, func(t *testing.T) {
			set, expected := navigationLegacyPrescriptionFixture(t, caption)
			before, err := json.Marshal(set)
			if err != nil {
				t.Fatal(err)
			}
			labels, err := newParentLabels(ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
			if err != nil {
				t.Fatal(err)
			}
			for _, model := range []any{set.Book1, &set.Book1} {
				var out bytes.Buffer
				if err := RenderHTML(&out, Kind1, set.Book1.Metadata, model); err != nil {
					t.Fatal(err)
				}
				root := parseParentHTML(t, out.String())
				node, err := legacyPrescriptionCaption(root, set.Book1.Metadata.PrescriptionPhoto)
				if err != nil || caption != "" && node == nil || caption == "" && node != nil {
					t.Fatalf("accepted caption boundary: %v", err)
				}
				if caption != "" {
					var text strings.Builder
					for child := node.FirstChild; child != nil; child = child.NextSibling {
						text.WriteString(child.Data)
					}
					if text.String() != strings.ReplaceAll(caption, "\r\n", "\n") {
						t.Fatal("accepted caption was cleaned, truncated or rewritten")
					}
					if validateParentHTML(out.Bytes(), labels) == nil {
						t.Fatal("caption did not exercise the ordinary prose guard")
					}
				}
				body, _, err := applyLegacyNavigation(out.Bytes(), 1, expected.References)
				if err != nil {
					t.Fatal(err)
				}
				original := bytes.Clone(body)
				if err := validateLegacyParentHTML(body, labels, set.Book1.Metadata.PrescriptionPhoto); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(original, body) || !bytes.Contains(body, []byte(set.Book1.Metadata.PrescriptionPhoto.DataURI)) {
					t.Fatal("validation changed the delivered document or uploaded image")
				}
			}
			after, err := json.Marshal(set)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("public rendering changed the source model")
			}
		})
	}
}

func TestNavigationLegacyPrescriptionPublicPairBeforeBrowser(t *testing.T) {
	for _, caption := range []string{"Scan #123 & original", "parent_reported #123"} {
		t.Run(caption, func(t *testing.T) {
			set, expected := navigationLegacyPrescriptionFixture(t, caption)
			set.AsOf = set.AsOf.Add(time.Hour)
			out, err := RenderLegacyPair(context.Background(), set, expected)
			if err == nil || err.Error() != "navigation generation identity is inconsistent" || !reflect.DeepEqual(out, [2]LegacyPairResult{}) {
				t.Fatalf("accepted upload did not reach the pre-browser generation guard: %v", err)
			}
		})
	}
}

func TestNavigationLegacyPrescriptionPublicRejectsInvalidInput(t *testing.T) {
	for _, change := range []string{"invalid_image", "empty_image", "unnormalized_caption", "ordinary_prose", "cover_caption"} {
		t.Run(change, func(t *testing.T) {
			set, expected := navigationLegacyPrescriptionFixture(t, "Scan #123 & original")
			want := "legacy prescription upload"
			switch change {
			case "invalid_image":
				set.Book1.Metadata.PrescriptionPhoto.DataURI = template.URL("data:application/pdf;base64,JVBERi0=")
			case "empty_image":
				set.Book1.Metadata.PrescriptionPhoto.DataURI = ""
			case "unnormalized_caption":
				set.Book1.Metadata.PrescriptionPhoto.Caption = " Scan #123 "
			case "ordinary_prose":
				set.Book1.Letter.Body = []string{"Recorded note #123"}
				want = "parent page blocked"
			case "cover_caption":
				photo := *set.Book1.Metadata.PrescriptionPhoto
				set.Book1.Child.Photo = &photo
				want = "parent page blocked"
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("public HTML accepted changed upload or ordinary prose: %v", err)
			}
			pair, err := RenderLegacyPair(context.Background(), set, expected)
			if err == nil || !strings.Contains(err.Error(), want) || !reflect.DeepEqual(pair, [2]LegacyPairResult{}) {
				t.Fatalf("public pair did not reject before browser acquisition: %v", err)
			}
		})
	}
}

func TestNavigationLegacyPrescriptionRejectsChangedBoundary(t *testing.T) {
	set, expected := navigationLegacyPrescriptionFixture(t, "Scan #123 & original")
	var output bytes.Buffer
	if err := RenderHTML(&output, Kind1, set.Book1.Metadata, set.Book1); err != nil {
		t.Fatal(err)
	}
	body, _, err := applyLegacyNavigation(output.Bytes(), 1, expected.References)
	if err != nil {
		t.Fatal(err)
	}
	labels, err := newParentLabels(ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"caption", "duplicate_caption", "caption_markup", "image", "duplicate_image", "image_attributes", "figure", "duplicate_figure", "section", "duplicate_section", "section_attributes", "destination", "relocated_caption", "ordinary_prose", "other_caption", "wrapper_title"} {
		t.Run(change, func(t *testing.T) {
			root := parseParentHTML(t, string(body))
			caption, err := legacyPrescriptionCaption(root, set.Book1.Metadata.PrescriptionPhoto)
			if err != nil || caption == nil {
				t.Fatalf("positive boundary: %v", err)
			}
			figure, section := caption.Parent, caption.Parent.Parent
			var image *html.Node
			for n := figure.FirstChild; n != nil; n = n.NextSibling {
				if n.Type == html.ElementNode && n.Data == "img" {
					image = n
				}
			}
			switch change {
			case "caption":
				caption.FirstChild.Data += " changed"
			case "duplicate_caption":
				figure.AppendChild(navigationElement("figcaption"))
			case "caption_markup":
				caption.AppendChild(navigationElement("span"))
			case "image":
				image.Attr[0].Val = "data:image/png;base64,changed"
			case "duplicate_image":
				figure.AppendChild(navigationElement("img"))
			case "image_attributes":
				image.Attr = []html.Attribute{{Key: "src", Val: string(set.Book1.Metadata.PrescriptionPhoto.DataURI)}, {Key: "src", Val: string(set.Book1.Metadata.PrescriptionPhoto.DataURI)}}
			case "figure":
				figure.Attr = nil
			case "duplicate_figure":
				section.AppendChild(navigationElement("figure", "class", "prescription-photo"))
			case "section":
				section.Data = "div"
			case "duplicate_section":
				section.Parent.AppendChild(navigationElement("section", "class", "page-break", "data-navigation-fixed", "B1-PRESCRIPTION-01"))
			case "section_attributes":
				section.Attr = append(section.Attr, html.Attribute{Key: "class", Val: "page-break"})
				if _, err := legacyPrescriptionCaption(root, set.Book1.Metadata.PrescriptionPhoto); err == nil || !strings.Contains(err.Error(), "section attributes changed") {
					t.Fatalf("duplicate attribute passed the direct DOM guard: %v", err)
				}
				// Parsing discards later duplicate attributes before the public guard sees them.
				var duplicate bytes.Buffer
				if err := html.Render(&duplicate, root); err != nil {
					t.Fatal(err)
				}
				if err := validateLegacyParentHTML(duplicate.Bytes(), labels, set.Book1.Metadata.PrescriptionPhoto); err != nil {
					t.Fatalf("unchanged parsed boundary rejected: %v", err)
				}
				section.Attr = section.Attr[:len(section.Attr)-1]
				section.Attr = append(section.Attr, html.Attribute{Key: "data-unexpected", Val: "changed"})
			case "destination":
				for i := range section.Attr {
					if section.Attr[i].Key == "id" {
						section.Attr[i].Val = "changed"
					}
				}
			case "relocated_caption":
				figure.RemoveChild(caption)
				section.AppendChild(caption)
			case "ordinary_prose", "other_caption":
				tag := "p"
				if change == "other_caption" {
					tag = "figcaption"
				}
				n := navigationElement(tag)
				navigationText(n, "Unrelated #123")
				section.Parent.AppendChild(n)
			case "wrapper_title":
				figure.Attr = append(figure.Attr, html.Attribute{Key: "title", Val: "Unrelated #123"})
			}
			var altered bytes.Buffer
			if err := html.Render(&altered, root); err != nil {
				t.Fatal(err)
			}
			if err := validateLegacyParentHTML(altered.Bytes(), labels, set.Book1.Metadata.PrescriptionPhoto); err == nil {
				t.Fatal("changed boundary passed the final pair guard")
			}
			var cleaned bytes.Buffer
			if err := renderParentLegacy(&cleaned, altered.Bytes(), set.Book1); err == nil || cleaned.Len() != 0 || !strings.Contains(err.Error(), "legacy prescription") && !strings.Contains(err.Error(), "parent page blocked") {
				t.Fatalf("changed boundary passed cleaning: %v", err)
			}
			pdf, err := PrintPDF(context.Background(), altered.Bytes(), set.Book1.Metadata)
			if err == nil || len(pdf) != 0 || !strings.Contains(err.Error(), "legacy prescription") && !strings.Contains(err.Error(), "parent page blocked") {
				t.Fatalf("standalone printing did not reject before browser acquisition: %v", err)
			}
		})
	}
	for _, change := range []string{"caption", "image", "missing"} {
		t.Run("expected_"+change, func(t *testing.T) {
			photo := *set.Book1.Metadata.PrescriptionPhoto
			wanted := &photo
			switch change {
			case "caption":
				photo.Caption += " changed"
			case "image":
				photo.DataURI = "changed"
			case "missing":
				wanted = nil
			}
			if err := validateLegacyParentHTML(body, labels, wanted); err == nil {
				t.Fatal("document accepted a different upload expectation")
			}
		})
	}
}

func TestNavigationLegacyPrescriptionEmptyCaptionRejectsAddition(t *testing.T) {
	set, _ := navigationLegacyPrescriptionFixture(t, "")
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err != nil {
		t.Fatal(err)
	}
	root := parseParentHTML(t, out.String())
	if err := navigationWalk(root, func(n *html.Node) error {
		if navigationHasClass(n, "prescription-photo") {
			caption := navigationElement("figcaption")
			navigationText(caption, "Unrecorded caption")
			n.AppendChild(caption)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var altered bytes.Buffer
	if err := html.Render(&altered, root); err != nil {
		t.Fatal(err)
	}
	pdf, err := PrintPDF(context.Background(), altered.Bytes(), set.Book1.Metadata)
	if err == nil || !strings.Contains(err.Error(), "legacy prescription gained a caption") || len(pdf) != 0 {
		t.Fatalf("unrecorded caption reached printing: %v", err)
	}
}

func TestNavigationLegacyPrescriptionGenericPrintBoundary(t *testing.T) {
	set, _ := navigationLegacyPrescriptionFixture(t, "Scan #123 & original")
	labels, err := newParentLabels(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("<html><body><p>Recorded text</p></body></html>")
	photo, err := legacyPrintPrescriptionUpload(plain, set.Book1.Metadata)
	if err != nil || photo != nil || validateLegacyParentHTML(plain, labels, photo) != nil {
		t.Fatalf("unused prescription metadata changed generic printing: %v", err)
	}
	unbound := []byte("<html><body><figure><figcaption>Scan #123 &amp; original</figcaption></figure></body></html>")
	photo, err = legacyPrintPrescriptionUpload(unbound, set.Book1.Metadata)
	if err != nil || photo != nil || validateLegacyParentHTML(unbound, labels, photo) == nil {
		t.Fatalf("generic caption acquired an upload exception: %v", err)
	}
	var out bytes.Buffer
	if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err != nil {
		t.Fatal(err)
	}
	photo, err = legacyPrintPrescriptionUpload(out.Bytes(), set.Book1.Metadata)
	if err != nil || photo == nil || *photo != *set.Book1.Metadata.PrescriptionPhoto || validateLegacyParentHTML(out.Bytes(), labels, photo) != nil {
		t.Fatalf("public legacy output lost its exact standalone upload: %v", err)
	}
}
