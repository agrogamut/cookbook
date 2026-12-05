package book

import (
	"bytes"
	"io"

	"golang.org/x/net/html"
)

func renderParentLegacy(w io.Writer, data []byte, model any) error {
	options := ReaderOptions{}
	switch b := model.(type) {
	case Book1:
		options.Book1 = &b
	case *Book1:
		options.Book1 = b
	case Book2:
		options.Book2 = &b
	case *Book2:
		options.Book2 = b
	}
	labels, err := newParentLabels(options)
	if err != nil {
		return err
	}
	photo, err := legacyPrescriptionUpload(options.Book1)
	if err != nil {
		return err
	}
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := bindLegacyIndexReferences(root, options.Book1); err != nil {
		return err
	}
	caption, err := legacyPrescriptionCaption(root, photo)
	if err != nil {
		return err
	}
	var visit func(*html.Node) error
	visit = func(n *html.Node) error {
		if n == caption || n.Type == html.ElementNode && (n.Data == "style" || n.Data == "script") {
			return nil
		}
		if n.Type == html.TextNode {
			var err error
			n.Data, err = labels.clean(n.Data, "legacy/"+n.Parent.Data)
			return err
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(root); err != nil {
		return err
	}
	if err := completeLegacyContentsPurposes(root); err != nil {
		return err
	}
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return err
	}
	if err := validateLegacyParentHTML(out.Bytes(), labels, photo); err != nil {
		return err
	}
	_, err = w.Write(out.Bytes())
	return err
}
