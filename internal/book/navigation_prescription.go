package book

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strings"

	"github.com/madamgy/recipie/internal/aidraft"
	"golang.org/x/net/html"
)

const navigationPrescriptionScope = "The supplied prescription scan follows the template pages as a separately numbered annex in this Book1. Its clinical content is retained as uploaded."

func appendNavigationPrescription(ctx context.Context, document []byte, nav navigationDocument, b Book1, drafter aidraft.Drafter) ([]byte, navigationDocument, []string, error) {
	fail := func(err error) ([]byte, navigationDocument, []string, error) {
		return nil, navigationDocument{}, nil, err
	}
	if nav.Book != 1 || len(nav.Contents) == 0 {
		return fail(fmt.Errorf("prescription navigation requires Book 1 contents"))
	}
	annex, _, omissions, err := prescriptionDocumentWithPagination(ctx, b, drafter, true)
	if err != nil {
		return fail(err)
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return fail(err)
	}
	wrapper, err := html.Parse(bytes.NewReader(annex))
	if err != nil {
		return fail(err)
	}
	target := navigationID(1, "annex", "prescription-image")
	var body, head, contentsRow, module *html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		switch {
		case navigationAttr(n, "id") == target:
			return fmt.Errorf("prescription annex destination already exists")
		case n.Type == html.ElementNode && n.Data == "body":
			body = n
		case n.Type == html.ElementNode && n.Data == "head":
			head = n
		case navigationAttr(n, "id") == nav.Contents[0].RowSlot+"/c1/p1":
			contentsRow = navigationAncestor(n, "tr")
		case navigationAttr(n, "data-module") == "B1-60":
			if module != nil {
				return fmt.Errorf("prescription source module is ambiguous")
			}
			module = n
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	if body == nil || head == nil || contentsRow == nil || module == nil {
		return fail(fmt.Errorf("prescription navigation source boundary is missing"))
	}
	changed := 0
	if err := navigationWalk(module, func(n *html.Node) error {
		if n.Type == html.TextNode && strings.Contains(n.Data, "separately numbered annex") {
			if n.Data != navigationPrescriptionScope {
				return fmt.Errorf("prescription pagination source text changed")
			}
			n.Data = strings.Replace(n.Data, "a separately numbered annex", "an annex", 1)
			changed++
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	if changed != 1 {
		return fail(fmt.Errorf("prescription pagination source text is missing or ambiguous"))
	}
	var wrapperBody, heading, purpose *html.Node
	if err := navigationWalk(wrapper, func(n *html.Node) error {
		if n.Type == html.ElementNode && n.Data == "body" {
			wrapperBody = n
		}
		if n.Type == html.ElementNode && n.Data == "h2" {
			if heading != nil {
				return fmt.Errorf("prescription wrapper heading is ambiguous")
			}
			heading = n
		}
		if purpose == nil && navigationAttr(n, "class") == "block-purpose" {
			purpose = n
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	if wrapperBody == nil || heading == nil || purpose == nil || navigationNodeText(heading) == "" || navigationNodeText(purpose) == "" {
		return fail(fmt.Errorf("prescription wrapper source text is incomplete"))
	}
	entry := navigationContents{RowSlot: "annex/prescription-image", Target: target, Title: navigationNodeText(heading), Purpose: navigationNodeText(purpose), PurposeSlots: []string{"prescriptionDocument/labels/3"}}
	section := navigationElement("section", "id", target, "class", "navigation-prescription")
	for wrapperBody.FirstChild != nil {
		n := wrapperBody.FirstChild
		wrapperBody.RemoveChild(n)
		section.AppendChild(n)
	}
	body.AppendChild(section)
	style := navigationElement("style")
	navigationText(style, `.navigation-prescription{break-before:page;--font-serif:"Poppins",var(--font-indic);--font-sans:"Poppins",var(--font-indic-sans)}.navigation-prescription .page-head{margin-bottom:2mm}.navigation-prescription .page-head h2{font-size:16pt}.navigation-prescription .page-head .kicker{margin-bottom:1mm}.navigation-prescription .page-head::after{margin-top:1mm}.navigation-prescription .block-purpose{margin:1mm 0}.navigation-prescription .prescription-photo{margin-top:2mm}.navigation-prescription .prescription-photo img{max-height:200mm;object-fit:contain}.navigation-prescription .annex-note{margin:0 0 2mm}`)
	head.AppendChild(style)
	row := navigationElement("tr")
	for _, value := range []string{"", entry.Title, entry.Purpose} {
		cell := navigationElement("td")
		navigationText(cell, value)
		row.AppendChild(cell)
	}
	cell := navigationElement("td", "class", "navigation-page-cell")
	cell.AppendChild(navigationPage(1, target, true))
	row.AppendChild(cell)
	contentsRow.Parent.AppendChild(row)
	nav = cloneNavigationDocument(nav)
	nav.Contents = append(nav.Contents, entry)
	nav.Targets = append(nav.Targets, navigationTarget{ID: target, Slot: entry.RowSlot, Kind: "annex"})
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return fail(err)
	}
	return out.Bytes(), nav, omissions, nil
}

func validateNavigationPrescriptionHTML(document []byte, labels *parentLabels, photo *ChildPhoto) error {
	if photo == nil {
		return fmt.Errorf("navigation prescription upload is unavailable")
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return err
	}
	var annex *html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "id") == navigationID(1, "annex", "prescription-image") {
			if annex != nil || n.Type != html.ElementNode || n.Data != "section" || !navigationHasClass(n, "navigation-prescription") {
				return fmt.Errorf("navigation prescription boundary is ambiguous")
			}
			annex = n
		}
		return nil
	}); err != nil {
		return err
	}
	if annex == nil {
		return fmt.Errorf("navigation prescription boundary is missing")
	}
	var figures, images, captions []*html.Node
	if err := navigationWalk(annex, func(n *html.Node) error {
		if n.Type != html.ElementNode {
			return nil
		}
		switch n.Data {
		case "figure":
			figures = append(figures, n)
		case "img":
			images = append(images, n)
		case "figcaption":
			captions = append(captions, n)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(figures) != 1 || !navigationHasClass(figures[0], "prescription-photo") || len(images) != 1 || images[0].Parent != figures[0] || navigationAttr(images[0], "src") != string(photo.DataURI) || navigationAttr(images[0], "alt") != "" || len(images[0].Attr) != 2 {
		return fmt.Errorf("navigation prescription image changed after validation")
	}
	if photo.Caption == "" {
		if len(captions) != 0 {
			return fmt.Errorf("navigation prescription gained a caption")
		}
	} else {
		if len(captions) != 1 || captions[0].Parent != figures[0] || len(captions[0].Attr) != 0 {
			return fmt.Errorf("navigation prescription caption boundary changed")
		}
		var escaped bytes.Buffer
		template.HTMLEscape(&escaped, []byte(photo.Caption))
		expected, err := html.Parse(strings.NewReader("<html><body><figcaption>" + escaped.String() + "</figcaption></body></html>"))
		if err != nil {
			return err
		}
		var wanted string
		_ = navigationWalk(expected, func(n *html.Node) error {
			if n.Type == html.ElementNode && n.Data == "figcaption" {
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					wanted += c.Data
				}
			}
			return nil
		})
		var actual strings.Builder
		for n := captions[0].FirstChild; n != nil; n = n.NextSibling {
			if n.Type != html.TextNode {
				return fmt.Errorf("navigation prescription caption contains unexpected markup")
			}
			actual.WriteString(n.Data)
		}
		if actual.String() != wanted {
			return fmt.Errorf("navigation prescription caption changed after validation")
		}
		// Only the exact upload caption is outside the parent prose contract.
		navigationClear(captions[0])
	}
	var checked bytes.Buffer
	if err := html.Render(&checked, root); err != nil {
		return err
	}
	return validateParentHTML(checked.Bytes(), labels)
}
