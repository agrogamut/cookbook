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
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	var visit func(*html.Node) error
	visit = func(n *html.Node) error {
		if n.Type == html.ElementNode && (n.Data == "style" || n.Data == "script") {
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
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return err
	}
	return writeParentHTML(w, out.Bytes(), labels)
}
