package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

const navigationMaxPasses = 3
const navigationMaxPages = 9999

type navigationPages struct {
	Count   int            `json:"page_count"`
	Targets map[string]int `json:"targets"`
}

func (p navigationPages) digest() string {
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// NavigationAudit binds measured physical pages to the final bytes of one book.
type NavigationAudit struct {
	Manifest       navigationDocument `json:"manifest"`
	ManifestSHA256 string             `json:"manifest_sha256"`
	PDFSHA256      string             `json:"pdf_sha256"`
	PagesSHA256    string             `json:"pages_sha256"`
	Pages          navigationPages    `json:"pages"`
}

type navigationPrint func(context.Context, int, []byte) ([]byte, error)
type navigationMeasure func(context.Context, []byte, navigationDocument) (navigationPages, error)

func validateNavigationPages(nav navigationDocument, pages navigationPages) error {
	if nav.Book < 1 || nav.Book > 2 || len(nav.Targets) == 0 || pages.Count < 1 || pages.Count > navigationMaxPages || len(pages.Targets) != len(nav.Targets) {
		return fmt.Errorf("navigation page map is incomplete or out of bounds")
	}
	for _, target := range nav.Targets {
		page := pages.Targets[target.ID]
		if page < 1 || page > pages.Count {
			return fmt.Errorf("navigation destination %s has no valid physical page", target.ID)
		}
	}
	return nil
}

func cloneNavigationDocument(nav navigationDocument) navigationDocument {
	nav.Targets = slices.Clone(nav.Targets)
	nav.References = slices.Clone(nav.References)
	nav.Contents = slices.Clone(nav.Contents)
	for i := range nav.Contents {
		nav.Contents[i].PurposeSlots = slices.Clone(nav.Contents[i].PurposeSlots)
		nav.Contents[i].PurposeRenderedSlots = slices.Clone(nav.Contents[i].PurposeRenderedSlots)
	}
	return nav
}

func validateNavigationDocuments(documents [2][]byte, manifests [2]navigationDocument) error {
	var targets [2]map[string]bool
	for i, manifest := range manifests {
		targets[i] = map[string]bool{}
		if len(manifest.Targets) == 0 || len(manifest.Targets) > bookdocx.MaxEntries+bookdocx.MaxBlocks || len(documents[i]) == 0 {
			return fmt.Errorf("navigation document has no bounded destination inventory")
		}
		for _, target := range manifest.Targets {
			if target.ID == "" || targets[i][target.ID] {
				return fmt.Errorf("navigation document has an empty or duplicate destination")
			}
			targets[i][target.ID] = true
		}
	}
	for _, document := range documents {
		root, err := html.Parse(bytes.NewReader(document))
		if err != nil {
			return err
		}
		if err := navigationWalk(root, func(n *html.Node) error {
			target := navigationAttr(n, "data-navigation-target")
			if target == "" {
				return nil
			}
			book, err := strconv.Atoi(navigationAttr(n, "data-navigation-book"))
			if err != nil || book < 1 || book > 2 || !targets[book-1][target] {
				return fmt.Errorf("navigation reference is outside the frozen pair: %s", target)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func fillNavigationPages(document []byte, pages [2]navigationPages, draft bool) ([]byte, error) {
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, err
	}
	if err := navigationWalk(root, func(n *html.Node) error {
		target := navigationAttr(n, "data-navigation-target")
		if target == "" {
			return nil
		}
		book, err := strconv.Atoi(navigationAttr(n, "data-navigation-book"))
		if err != nil || book < 1 || book > 2 {
			return fmt.Errorf("navigation reference has invalid book identity")
		}
		page := pages[book-1].Targets[target]
		if page < 1 || page > pages[book-1].Count {
			if draft && pages[book-1].Count == 0 {
				return nil
			}
			return fmt.Errorf("navigation reference has no measured destination: book %d %s", book, target)
		}
		navigationClear(n)
		navigationText(n, strconv.Itoa(page))
		return nil
	}); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// printNavigationPair accepts only a map measured again from the bytes containing its numbers.
func printNavigationPair(ctx context.Context, documents [2][]byte, manifests [2]navigationDocument, print navigationPrint, measure navigationMeasure) ([2][]byte, [2]NavigationAudit, error) {
	fail := func(err error) ([2][]byte, [2]NavigationAudit, error) {
		return [2][]byte{}, [2]NavigationAudit{}, err
	}
	if manifests[0].Book != 1 || manifests[1].Book != 2 || manifests[0].PairKey == "" || manifests[0].PairKey != manifests[1].PairKey || !slices.Equal(manifests[0].References, manifests[1].References) {
		return fail(fmt.Errorf("navigation documents are not the same recipe pair"))
	}
	if print == nil || measure == nil {
		return fail(fmt.Errorf("navigation finalization requires printing and measurement"))
	}
	for i := range manifests {
		manifests[i] = cloneNavigationDocument(manifests[i])
		documents[i] = bytes.Clone(documents[i])
	}
	if err := validateNavigationDocuments(documents, manifests); err != nil {
		return fail(err)
	}
	var previous [2]navigationPages
	for pass := 0; pass < navigationMaxPasses; pass++ {
		var result [2][]byte
		var measured [2]navigationPages
		for i := range documents {
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			body, err := fillNavigationPages(documents[i], previous, pass == 0)
			if err != nil {
				return fail(err)
			}
			result[i], err = print(ctx, i, body)
			if err != nil {
				return fail(fmt.Errorf("navigation book %d print: %w", i+1, err))
			}
			if len(result[i]) == 0 || len(result[i]) > bookdocx.MaxPDFBytes {
				return fail(fmt.Errorf("navigation book %d output is empty or exceeds its byte limit", i+1))
			}
			result[i] = bytes.Clone(result[i])
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			measured[i], err = measure(ctx, bytes.Clone(result[i]), cloneNavigationDocument(manifests[i]))
			if err != nil {
				return fail(fmt.Errorf("navigation book %d measurement: %w", i+1, err))
			}
			if err := validateNavigationPages(manifests[i], measured[i]); err != nil {
				return fail(err)
			}
			measured[i].Targets = maps.Clone(measured[i].Targets)
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
		}
		stable := pass > 0
		for i := range measured {
			stable = stable && measured[i].Count == previous[i].Count && maps.Equal(measured[i].Targets, previous[i].Targets)
		}
		if stable {
			var audit [2]NavigationAudit
			for i := range result {
				audit[i] = NavigationAudit{Manifest: cloneNavigationDocument(manifests[i]), ManifestSHA256: manifests[i].digest(), PDFSHA256: fmt.Sprintf("%x", sha256.Sum256(result[i])), PagesSHA256: measured[i].digest(), Pages: measured[i]}
			}
			return result, audit, nil
		}
		previous = measured
	}
	return fail(fmt.Errorf("navigation page map did not converge after %d passes", navigationMaxPasses))
}

func ValidateNavigationAudit(pdf []byte, audit *NavigationAudit) error {
	if audit == nil || len(pdf) == 0 || len(pdf) > bookdocx.MaxPDFBytes || audit.Manifest.PairKey == "" || audit.ManifestSHA256 != audit.Manifest.digest() || audit.PDFSHA256 != fmt.Sprintf("%x", sha256.Sum256(pdf)) || audit.PagesSHA256 != audit.Pages.digest() {
		return fmt.Errorf("navigation audit does not match the delivered PDF")
	}
	return validateNavigationPages(audit.Manifest, audit.Pages)
}
