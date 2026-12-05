package book

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"golang.org/x/net/html"
)

func legacyPrescriptionUpload(book *Book1) (*ChildPhoto, error) {
	if book == nil || book.Metadata.PrescriptionPhoto == nil {
		return nil, nil
	}
	photo := book.Metadata.PrescriptionPhoto
	validated, err := ParsePhoto(string(photo.DataURI), photo.Caption)
	if err != nil {
		return nil, fmt.Errorf("legacy prescription upload: %w", err)
	}
	if validated == nil || *validated != *photo {
		return nil, fmt.Errorf("legacy prescription upload differs from its validated value")
	}
	return validated, nil
}

func legacyPrintPrescriptionUpload(document []byte, meta Metadata) (*ChildPhoto, error) {
	if meta.PrescriptionPhoto == nil {
		return nil, nil
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, err
	}
	found := false
	_ = navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "data-navigation-fixed") == "B1-PRESCRIPTION-01" || navigationAttr(n, "id") == navigationID(1, "fixed", "B1-PRESCRIPTION-01") {
			found = true
		}
		return nil
	})
	if !found {
		return nil, nil
	}
	return legacyPrescriptionUpload(&Book1{Metadata: meta})
}

func legacyPrescriptionCaption(root *html.Node, photo *ChildPhoto) (*html.Node, error) {
	if photo == nil {
		return nil, nil
	}
	const slot = "B1-PRESCRIPTION-01"
	target := navigationID(1, "fixed", slot)
	var section, figure *html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "data-navigation-fixed") == slot || navigationAttr(n, "id") == target {
			if section != nil || n.Type != html.ElementNode || n.Data != "section" || navigationAttr(n, "data-navigation-fixed") != slot || !navigationHasClass(n, "page-break") || n.Parent == nil || n.Parent.Data != "body" {
				return fmt.Errorf("legacy prescription section is changed or ambiguous")
			}
			if id := navigationAttr(n, "id"); id != "" && id != target {
				return fmt.Errorf("legacy prescription destination changed")
			}
			attrs := map[string]string{"class": "page-break", "data-navigation-fixed": slot}
			if navigationAttr(n, "id") != "" {
				attrs["id"] = target
			}
			if !legacyPrescriptionAttributes(n, attrs) {
				return fmt.Errorf("legacy prescription section attributes changed")
			}
			section = n
		}
		if navigationHasClass(n, "prescription-photo") {
			if figure != nil || n.Type != html.ElementNode || n.Data != "figure" || !legacyPrescriptionAttributes(n, map[string]string{"class": "prescription-photo"}) {
				return fmt.Errorf("legacy prescription figure is changed or ambiguous")
			}
			figure = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if section == nil || figure == nil || figure.Parent != section {
		return nil, fmt.Errorf("legacy prescription upload boundary is missing")
	}
	var images, captions []*html.Node
	if err := navigationWalk(section, func(n *html.Node) error {
		if n.Type != html.ElementNode {
			return nil
		}
		switch n.Data {
		case "figure":
			if n != figure {
				return fmt.Errorf("legacy prescription has an unexpected figure")
			}
		case "img":
			images = append(images, n)
		case "figcaption":
			captions = append(captions, n)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(images) != 1 || images[0].Parent != figure || !legacyPrescriptionAttributes(images[0], map[string]string{"src": string(photo.DataURI), "alt": ""}) {
		return nil, fmt.Errorf("legacy prescription image changed after validation")
	}
	if photo.Caption == "" {
		if len(captions) != 0 {
			return nil, fmt.Errorf("legacy prescription gained a caption")
		}
		return nil, nil
	}
	if len(captions) != 1 || captions[0].Parent != figure || len(captions[0].Attr) != 0 {
		return nil, fmt.Errorf("legacy prescription caption boundary changed")
	}
	var escaped bytes.Buffer
	template.HTMLEscape(&escaped, []byte(photo.Caption))
	expected, err := html.Parse(strings.NewReader("<html><body><figcaption>" + escaped.String() + "</figcaption></body></html>"))
	if err != nil {
		return nil, err
	}
	var wanted, actual strings.Builder
	_ = navigationWalk(expected, func(n *html.Node) error {
		if n.Type == html.TextNode {
			wanted.WriteString(n.Data)
		}
		return nil
	})
	for n := captions[0].FirstChild; n != nil; n = n.NextSibling {
		if n.Type != html.TextNode {
			return nil, fmt.Errorf("legacy prescription caption contains unexpected markup")
		}
		actual.WriteString(n.Data)
	}
	if actual.String() != wanted.String() {
		return nil, fmt.Errorf("legacy prescription caption changed after validation")
	}
	return captions[0], nil
}

func legacyPrescriptionAttributes(node *html.Node, expected map[string]string) bool {
	if len(node.Attr) != len(expected) {
		return false
	}
	for _, attr := range node.Attr {
		value, ok := expected[attr.Key]
		if !ok || attr.Namespace != "" || attr.Val != value {
			return false
		}
		delete(expected, attr.Key)
	}
	return len(expected) == 0
}

func validateLegacyParentHTML(document []byte, labels *parentLabels, photo *ChildPhoto) error {
	if photo == nil {
		return validateParentHTML(document, labels)
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return err
	}
	caption, err := legacyPrescriptionCaption(root, photo)
	if err != nil {
		return err
	}
	if caption != nil {
		// Only the exact accepted upload caption is outside the parent prose contract.
		navigationClear(caption)
	}
	var checked bytes.Buffer
	if err := html.Render(&checked, root); err != nil {
		return err
	}
	return validateParentHTML(checked.Bytes(), labels)
}
