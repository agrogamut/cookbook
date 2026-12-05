package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestPresentationActualPairedBooks(t *testing.T) {
	if os.Getenv("BOOK_PRESENTATION_PAIR_PDF") != "1" {
		t.Skip("set BOOK_PRESENTATION_PAIR_PDF=1 for actual paired native and legacy PDFs")
	}
	root := os.Getenv("BOOK_PRESENTATION_OUTPUT")
	if root == "" {
		root = t.TempDir()
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	stored, _, _, _ := currentCalculatedFixture(t)
	stored.LanguageID, stored.DietType = "en", "Vegetarian"
	inputBefore := nativeObjectHash(stored)
	set, err := AssembleSet(ctx, testPool(t), stored, time.Date(2022, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	setBefore := nativeObjectHash(set)
	prepared, expected := navigationPrepareCurrentPair(t, stored, set)
	if expected.State != "available" || len(expected.References) == 0 {
		t.Fatal("actual pair requires selected provider recipes")
	}
	native, omissions, err := FinalizeReaderPair(ctx, set, prepared, expected, aidraft.Disabled)
	if err != nil || len(omissions) != 0 {
		t.Fatalf("native pair: %v, omissions %q", err, omissions)
	}
	legacy, err := RenderLegacyPair(ctx, set, expected)
	if err != nil {
		t.Fatal(err)
	}
	type savedBook struct {
		Name      string `json:"name"`
		PDF       string `json:"pdf"`
		PDFSHA256 string `json:"pdf_sha256"`
		Audit     string `json:"audit"`
	}
	receipt := struct {
		Scope          string                     `json:"scope"`
		InputSHA256    string                     `json:"input_sha256"`
		AssemblySHA256 string                     `json:"assembly_sha256"`
		References     []bookdocx.RecipeReference `json:"references"`
		Books          []savedBook                `json:"books"`
	}{Scope: "synthetic profile with real provider assembly", InputSHA256: inputBefore, AssemblySHA256: setBefore, References: expected.References}
	bindings := NativeBindings(stored, set)
	for _, renderer := range []string{"native", "legacy"} {
		var audits [2]*NavigationAudit
		if renderer == "native" {
			audits = [2]*NavigationAudit{native[0].Navigation, native[1].Navigation}
		} else {
			audits = [2]*NavigationAudit{legacy[0].Navigation, legacy[1].Navigation}
		}
		if audits[0] == nil || audits[1] == nil || audits[0].Manifest.PairKey == "" || audits[0].Manifest.PairKey != audits[1].Manifest.PairKey {
			t.Fatal("outputs are not one finalized pair")
		}
		for i := 0; i < 2; i++ {
			name := fmt.Sprintf("%s-book%d", renderer, i+1)
			body, pdf := native[i].HTML, native[i].PDF
			if renderer == "legacy" {
				body, pdf = legacy[i].HTML, legacy[i].PDF
			}
			auditData, err := json.MarshalIndent(audits[i], "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			for suffix, data := range map[string][]byte{".pdf": pdf, ".html": body, "-navigation.json": auditData} {
				if err := os.WriteFile(filepath.Join(root, name+suffix), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			receipt.Books = append(receipt.Books, savedBook{Name: name, PDF: name + ".pdf", PDFSHA256: fmt.Sprintf("%x", sha256.Sum256(pdf)), Audit: name + "-navigation.json"})
			t.Run(name, func(t *testing.T) {
				if err := ValidateNavigationAudit(pdf, audits[i]); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(audits[i].Manifest.References, expected.References) {
					t.Fatal("final PDF lost source-qualified recipe identity")
				}
				assertPresentationNavigation(t, body, i+1, renderer, expected.References, audits)
				path := filepath.Join(root, name+".pdf")
				_, pages := parityPDFText(t, path, pdf)
				parityPDFBounds(t, path)
				if pages != audits[i].Pages.Count {
					t.Fatal("physical page count differs from the navigation audit")
				}
				if i == 0 {
					assertCalculatedGrowthHTMLRecords(t, set.Book1, string(body), renderer == "native")
					assertWHOChartTitlePages(t, ctx, path, bindings.Books[0].Modules["B1-10"].Blocks)
				}
				t.Logf("PAIRED_BOOK name=%s pages=%d recipes=%d sha256=%x", name, pages, len(expected.References), sha256.Sum256(pdf))
			})
		}
	}
	if nativeObjectHash(stored) != inputBefore || nativeObjectHash(set) != setBefore {
		t.Fatal("rendering changed the child input or assembled source")
	}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "paired-books.json"), append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertPresentationNavigation(t *testing.T, body []byte, number int, renderer string, refs []bookdocx.RecipeReference, audits [2]*NavigationAudit) {
	t.Helper()
	for _, removed := range []string{`id="recipe-link-`, navigationID(1, "section", "B1-RECIPEINDEX-01"), `data-module="B2-03"`, `data-module="B2-05"`} {
		if bytes.Contains(body, []byte(removed)) {
			t.Fatalf("removed list remains in final output: %s", removed)
		}
	}
	text := readerVisibleText(t, string(body))
	if strings.Contains(text, "Return to Book 1, Recipe links") || strings.Contains(text, "meal entries and Portion and texture") {
		t.Fatal("final output refers to a removed list")
	}
	links := compactHTMLNodes(t, string(body), func(n *html.Node) bool { return navigationAttr(n, "data-navigation-target") != "" })
	if len(links) == 0 {
		t.Fatal("final output has no measured navigation")
	}
	for _, link := range links {
		book, err := strconv.Atoi(navigationAttr(link, "data-navigation-book"))
		if err != nil || book < 1 || book > 2 {
			t.Fatal("navigation link has invalid book identity")
		}
		page := audits[book-1].Pages.Targets[navigationAttr(link, "data-navigation-target")]
		if page < 1 || strings.TrimSpace(navigationNodeText(link)) != strconv.Itoa(page) {
			t.Fatal("printed reference differs from its measured PDF destination")
		}
	}
	watermarks := compactHTMLNodes(t, string(body), func(n *html.Node) bool { return n.Data == "img" && compactClass(n, "watermark") })
	if len(watermarks) != 1 || compactAttr(watermarks[0], "src") != string(watermarkDataURI) {
		t.Fatal("final book lost the original watermark")
	}
	if number == 1 {
		for _, source := range []string{fixedGuidanceSource[15].Text, fixedGuidanceSource[26].Text, fixedGuidanceSource[27].Text} {
			if !strings.Contains(text, source) {
				t.Fatalf("final reading guidance lost source text %q", source)
			}
		}
		if strings.Count(string(body), `id="`+navigationReadingGuideID()+`"`) != 1 {
			t.Fatal("final reading guide destination is missing or duplicated")
		}
		return
	}
	if renderer == "native" && !strings.Contains(text, "A source texture is not confirmation of this child's self-feeding or swallowing readiness.") {
		t.Fatal("retained readiness limitation missing")
	}
	returns := compactHTMLNodes(t, string(body), func(n *html.Node) bool { return compactClass(n, "recipe-return") })
	if len(returns) != len(refs) {
		t.Fatalf("got %d recipe returns for %d selected occurrences", len(returns), len(refs))
	}
	for i, ref := range refs {
		if navigationAttr(returns[i], "data-recipe-return") != navigationRecipeID(2, ref) || !strings.Contains(renderTestHTMLNode(returns[i]), navigationReadingGuideID()) {
			t.Fatal("recipe return changed its occurrence or destination")
		}
		card := navigationTestElement(t, body, "id", navigationRecipeID(2, ref))
		if !strings.Contains(navigationNodeText(card), ref.Title) {
			t.Fatalf("selected recipe card title missing: %s", ref.Title)
		}
	}
}
