package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func standaloneLegacyNavigation(document []byte) ([]byte, *navigationDocument, error) {
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, nil, err
	}
	book, found := 0, false
	if err := navigationWalk(root, func(n *html.Node) error {
		if n.Type == html.ElementNode && n.Data == "body" {
			for _, class := range strings.Fields(navigationAttr(n, "class")) {
				if class == "book1" {
					book = 1
				}
				if class == "book2" {
					book = 2
				}
			}
		}
		if navigationAttr(n, "data-navigation-target") != "" {
			found = true
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if !found {
		return document, nil, nil
	}
	body, nav, err := applyLegacyNavigation(document, book, nil)
	if err != nil {
		return nil, nil, err
	}
	root, err = html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var remote []*html.Node
	if err := navigationWalk(root, func(n *html.Node) error {
		if navigationAttr(n, "data-navigation-target") == "" {
			return nil
		}
		owner, err := strconv.Atoi(navigationAttr(n, "data-navigation-book"))
		if err != nil || owner < 1 || owner > 2 {
			return fmt.Errorf("standalone navigation has an invalid book identity")
		}
		if owner == book {
			return nil
		}
		parent := n.Parent
		if parent != nil && navigationAttr(parent, "class") == "navigation-locator" {
			parent = parent.Parent
		}
		if parent != nil && navigationAttr(parent, "data-navigation-remote") == strconv.Itoa(owner) {
			remote = append(remote, parent)
		} else {
			remote = append(remote, n)
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for _, n := range remote {
		navigationClear(n)
		var attrs []html.Attribute
		for _, attr := range n.Attr {
			if attr.Key != "data-navigation-book" && attr.Key != "data-navigation-target" && attr.Key != "data-navigation-remote" {
				attrs = append(attrs, attr)
			}
		}
		n.Attr = attrs
	}
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return nil, nil, err
	}
	body = out.Bytes()
	nav.PairKey = fmt.Sprintf("standalone-%x", sha256.Sum256(document))
	if err := validateSingleNavigation(body, nav); err != nil {
		return nil, nil, err
	}
	return body, &nav, nil
}

func validateSingleNavigation(document []byte, nav navigationDocument) error {
	if nav.CrossBookPages || nav.Book < 1 || nav.Book > 2 || len(nav.Targets) == 0 || len(nav.Targets) > bookdocx.MaxEntries+bookdocx.MaxBlocks {
		return fmt.Errorf("standalone navigation destination inventory is unavailable")
	}
	targets := map[string]bool{}
	for _, target := range nav.Targets {
		if target.ID == "" || targets[target.ID] {
			return fmt.Errorf("standalone navigation destination is ambiguous")
		}
		targets[target.ID] = true
	}
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return err
	}
	return navigationWalk(root, func(n *html.Node) error {
		target := navigationAttr(n, "data-navigation-target")
		if target == "" {
			return nil
		}
		if navigationAttr(n, "data-navigation-book") != strconv.Itoa(nav.Book) {
			return fmt.Errorf("cross-book page references require finalizing the same generated pair")
		}
		if !targets[target] {
			return fmt.Errorf("standalone navigation destination is missing: %s", target)
		}
		return nil
	})
}

func printSingleNavigation(ctx context.Context, document []byte, nav navigationDocument, print navigationPrint, measure navigationMeasure) ([]byte, *NavigationAudit, error) {
	if print == nil || measure == nil {
		return nil, nil, fmt.Errorf("navigation finalization requires printing and measurement")
	}
	if err := validateSingleNavigation(document, nav); err != nil {
		return nil, nil, err
	}
	document, nav = bytes.Clone(document), cloneNavigationDocument(nav)
	var previous [2]navigationPages
	for pass := 0; pass < navigationMaxPasses; pass++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		body, err := fillNavigationPages(document, previous, pass == 0)
		if err != nil {
			return nil, nil, err
		}
		pdf, err := print(ctx, nav.Book-1, body)
		if err != nil {
			return nil, nil, err
		}
		if len(pdf) == 0 || len(pdf) > bookdocx.MaxPDFBytes {
			return nil, nil, fmt.Errorf("navigation output is empty or oversized")
		}
		pdf = bytes.Clone(pdf)
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		pages, err := measure(ctx, bytes.Clone(pdf), cloneNavigationDocument(nav))
		if err != nil {
			return nil, nil, err
		}
		if err := validateNavigationPages(nav, pages); err != nil {
			return nil, nil, err
		}
		pages.Targets = maps.Clone(pages.Targets)
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		old := previous[nav.Book-1]
		if pass > 0 && old.Count == pages.Count && maps.Equal(old.Targets, pages.Targets) {
			return pdf, &NavigationAudit{Manifest: nav, ManifestSHA256: nav.digest(), PDFSHA256: fmt.Sprintf("%x", sha256.Sum256(pdf)), PagesSHA256: pages.digest(), Pages: pages}, nil
		}
		previous[nav.Book-1] = pages
	}
	return nil, nil, fmt.Errorf("navigation page map did not converge after %d passes", navigationMaxPasses)
}

type LegacyPairResult struct {
	HTML       []byte
	PDF        []byte
	Navigation *NavigationAudit
}

func RenderLegacyPair(ctx context.Context, set Set, expected PairedReferenceExpectation) ([2]LegacyPairResult, error) {
	fail := func(err error) ([2]LegacyPairResult, error) { return [2]LegacyPairResult{}, err }
	if err := validateLegacyRecipeProjections(set); err != nil {
		return fail(err)
	}
	metadata := [2]Metadata{set.Book1.Metadata, set.Book2.Metadata}
	models := [2]any{set.Book1, set.Book2}
	kinds := [2]Kind{Kind1, Kind2}
	var documents [2][]byte
	var manifests [2]navigationDocument
	for i := range documents {
		var out bytes.Buffer
		if err := RenderHTML(&out, kinds[i], metadata[i], models[i]); err != nil {
			return fail(err)
		}
		var err error
		documents[i], manifests[i], err = applyLegacyNavigation(out.Bytes(), i+1, expected.References)
		if err != nil {
			return fail(err)
		}
	}
	if err := freezeNavigationPair(set, documents, &manifests, expected); err != nil {
		return fail(err)
	}
	labels, err := newParentLabels(ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
	if err != nil {
		return fail(err)
	}
	photo, err := legacyPrescriptionUpload(&set.Book1)
	if err != nil {
		return fail(err)
	}
	validate := func(i int, body []byte) error {
		if i == 0 {
			return validateLegacyParentHTML(body, labels, photo)
		}
		return validateParentHTML(body, labels)
	}
	for i, document := range documents {
		if err := validate(i, document); err != nil {
			return fail(err)
		}
	}
	browser, err := sharedBrowser()
	if err != nil {
		return fail(err)
	}
	pdfs, audit, err := printNavigationPair(ctx, documents, manifests, func(ctx context.Context, i int, body []byte) ([]byte, error) {
		if err := validate(i, body); err != nil {
			return nil, err
		}
		return printIn(ctx, browser, body, metadata[i])
	}, measureNavigationPDF)
	if err != nil {
		return fail(err)
	}
	var results [2]LegacyPairResult
	for i := range results {
		body, err := fillNavigationPages(documents[i], [2]navigationPages{audit[0].Pages, audit[1].Pages}, false)
		if err != nil {
			return fail(err)
		}
		results[i] = LegacyPairResult{HTML: body, PDF: pdfs[i], Navigation: &audit[i]}
	}
	return results, nil
}
