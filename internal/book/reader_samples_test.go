package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestReaderDesignPreservesGrowthForm(t *testing.T) {
	request, options := growthLogRequest(t)
	doc, err := bookdocx.ReadContent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(doc)
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	tables := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
		return n.Data == "table" && compactClass(n, "growth-log-table")
	})
	if len(tables) != 3 {
		t.Fatalf("growth tables = %d", len(tables))
	}
	blank := 0
	index := 0
	for _, source := range growthLogSource {
		if source.Kind != "tbl" {
			continue
		}
		rows := compactRows(tables[index])
		if len(rows) != len(source.Rows)-1 {
			t.Fatalf("growth table D%d lost rows", source.D)
		}
		for i, row := range rows {
			for j, value := range row {
				if value != source.Rows[i+1][j] {
					t.Fatalf("growth D%d row %d column %d changed", source.D, i+1, j+1)
				}
				if value == "" {
					blank++
				}
			}
		}
		index++
	}
	if len(compactRows(tables[0])) != 12 || blank != 89 {
		t.Fatalf("main rows or writing cells changed: %d/%d", len(compactRows(tables[0])), blank)
	}
	headers := compactHTMLNodes(t, out.String(), func(n *html.Node) bool {
		return n.Data == "th" && compactAttr(n, "scope") == "col"
	})
	if len(headers) < 13 {
		t.Fatal("growth column headers lost their semantic scope")
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) {
		t.Fatal("presentation changed the source document")
	}
}

func TestReaderDesignSamples(t *testing.T) {
	if os.Getenv("BOOK_DESIGN_SAMPLES") != "1" {
		t.Skip("set BOOK_DESIGN_SAMPLES=1 with an assembled source fixture")
	}
	path, output := os.Getenv("BOOK_DESIGN_FIXTURE"), os.Getenv("BOOK_DESIGN_OUTPUT")
	if path == "" || output == "" {
		t.Fatal("source fixture and persistent output directory required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Stored profile.Stored
		Set    Set
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Set.AsOf.IsZero() || len(fixture.Set.Book1.Sections) == 0 || len(fixture.Set.Book2.MealSections) == 0 {
		t.Fatal("complete assembled source fixture required")
	}
	if fixture.Set.Book1.Child.AgeMonths < 24 || fixture.Set.Book1.Child.AgeMonths > 47 {
		t.Fatal("illustrated source requires recorded age 24 through 47 months")
	}
	before, _ := json.Marshal(fixture)
	bindings := NativeBindings(fixture.Stored, fixture.Set)
	if err := NativePhotos(&bindings, fixture.Set); err != nil {
		t.Fatal(err)
	}
	localizePDFFixture(t, &bindings)
	if len(bindings.Books[1].RecipeReferences) == 0 {
		t.Fatal("sample recipe must have paired source-qualified references")
	}
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	defer ShutdownBrowser()
	for i, request := range bindings.Books {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		result, err := RenderReader(ctx, request, currentPDFFixtureOptions(t, fixture.Stored, fixture.Set, bindings, request.Book))
		cancel()
		if err != nil {
			t.Fatalf("book %d: %v", i+1, err)
		}
		if i == 0 {
			var visible strings.Builder
			for _, page := range pageBoxes(t, result.PDF) {
				var words []string
				for _, word := range page.Words {
					words = append(words, word.Text)
				}
				visible.WriteString(strings.Join(words, " "))
				visible.WriteByte(' ')
			}
			if strings.Contains(visible.String(), "Guide HOW parents feed, not just what") {
				t.Fatal("responsive authoring purpose printed")
			}
			for _, value := range []string{"Feeding Approach", "Hunger/satiety cues", "low-pressure feeding", "repeated exposure", "family mealtime approach"} {
				if !strings.Contains(visible.String(), value) {
					t.Fatalf("responsive source topic missing: %s", value)
				}
			}
		} else {
			for _, page := range pageBoxes(t, result.PDF) {
				var words []string
				for _, word := range page.Words {
					if word.YMin < 800 {
						words = append(words, word.Text)
					}
				}
				if strings.HasSuffix(strings.Join(words, " "), "Chosen because") {
					t.Fatal("recipe reason heading separated from its first explanation")
				}
			}
		}
		for ext, content := range map[string][]byte{"pdf": result.PDF, "html": result.HTML} {
			name := fmt.Sprintf("book%d.%s", i+1, ext)
			if err := os.WriteFile(filepath.Join(output, name), content, 0600); err != nil {
				t.Fatal(err)
			}
			t.Logf("SAMPLE_OUTPUT %s sha256=%x", name, sha256.Sum256(content))
		}
	}
	after, _ := json.Marshal(fixture)
	if !bytes.Equal(before, after) {
		t.Fatal("sample rendering changed the assembled source")
	}
	refs, _ := json.MarshalIndent(bindings.Books[1].RecipeReferences, "", "  ")
	if err := os.WriteFile(filepath.Join(output, "references.json"), refs, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("SAMPLE_FIXTURE sha256=%x", sha256.Sum256(data))
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.Stored.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
	fixture.Set = parentFixtureHeldSet(fixture.Stored, fixture.Set)
	bindings = NativeBindings(fixture.Stored, fixture.Set)
	localizePDFFixture(t, &bindings)
	if len(fixture.Set.Book2.MealSections) != 0 || len(fixture.Set.RecipeReferences) != 0 || len(fixture.Set.Book2.FallbackAttempts) != 0 {
		t.Fatal("controlled held projection retained recipe output")
	}
	for i, request := range bindings.Books {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		result, err := RenderReader(ctx, request, currentPDFFixtureOptions(t, fixture.Stored, fixture.Set, bindings, request.Book))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if len(request.RecipeReferences) != 0 || strings.Contains(string(result.HTML), `class="recipe reader-recipe"`) {
			t.Fatal("held projection retained cards or references")
		}
		var text []string
		for _, page := range pageBoxes(t, result.PDF) {
			for _, word := range page.Words {
				text = append(text, word.Text)
			}
		}
		if !strings.Contains(strings.Join(text, " "), models.SwallowingReviewMessage) {
			t.Fatal("printed hold notice missing")
		}
		if err := os.WriteFile(filepath.Join(output, fmt.Sprintf("held-control-book%d.pdf", i+1)), result.PDF, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReaderDesignLongCover(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: language}}
		name := strings.Repeat("Fictional Long Name ", 6)
		options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: language}, Child: ChildSummary{DisplayName: name}}, Book1SourceContract: Book1SourceLegacyUnbound}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, options); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), name) || !strings.Contains(out.String(), "reader-cover-longest-name") {
			t.Fatal("long identity lost its exact value or wrapping treatment")
		}
	}
}

func TestReaderDesignRecipeSectionsPreserveSource(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			stored, set := pairReferenceFixture(t)
			stored.LanguageID = language
			set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
			card := &set.Book2.MealSections[0].Recipes[0]
			card.Ingredients = []IngredientLine{{Name: "Synthetic ingredient", Quantity: "0.30 g"}}
			card.Safety = "Synthetic warning for layout control."
			recorded := widestBook2().MealSections[0].Recipes[0]
			card.Nutrition, card.Serving = recorded.Nutrition, recorded.Serving
			card.StorageRule = "Synthetic storage text for a layout test only."
			set.Book2.SelectionRuns = []SelectionRun{selectionRun("", models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}})}
			if err := validateHeldAssembly(stored, set.Book1, set.Book2); err != nil {
				t.Fatalf("selected section fixture: %v", err)
			}
			before, _ := json.Marshal(set)
			native := NativeBindings(stored, set)
			pair := native.PairedReferenceExpectation()
			boundBefore, _ := json.Marshal(native.Books)
			req := native.Books[1]
			doc, err := bookdocx.ReadContent(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			rawBefore, _ := json.Marshal(doc)
			titles, err := bookdocx.ModuleTitles(2, language, req.Version)
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: language, PairedReferences: &pair}
			checkOutput := func(t *testing.T, output string) {
				t.Helper()
				headings := compactHTMLNodes(t, output, func(n *html.Node) bool { return compactClass(n, "reader-recipe-section") })
				if len(headings) != 5 {
					t.Fatalf("recipe sections=%d", len(headings))
				}
				for i, node := range headings {
					if compactNodeText(node) != titles[fmt.Sprintf("B2-%d", 44+i)] {
						t.Fatalf("section %d differs from master", i)
					}
				}
				visible := compactNodeText(parseParentHTML(t, output))
				for _, value := range []string{card.Title, card.Ingredients[0].Name, "0.30 g", card.MethodSteps[0], card.Safety} {
					if !strings.Contains(visible, value) {
						t.Fatalf("lost recipe value %q", value)
					}
				}
			}
			if language == "en" {
				t.Run("current-reader", func(t *testing.T) {
					if pair.State != "available" || len(pair.References) != 1 || pair.References[0] != set.RecipeReferences[0].Pointer {
						t.Fatalf("selected section pair: %+v", pair)
					}
					for _, request := range native.Books {
						if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
							t.Fatalf("book%d section pair: %v", request.Book, err)
						}
					}
					var rendered bytes.Buffer
					if err := RenderReaderHTML(&rendered, doc, options); err != nil {
						t.Fatal(err)
					}
					checkOutput(t, rendered.String())
				})
			} else {
				t.Run("current-pair-rejected", func(t *testing.T) {
					const reason = "Recipe pair references withheld: named reference wording is available only in English."
					if pair.State != "unavailable" || pair.Reason != reason || len(pair.References) != 0 {
						t.Fatalf("unsupported section pair: %+v", pair)
					}
					want := "paired recipe reference outcome is unavailable: " + reason
					for _, request := range native.Books {
						if len(request.RecipeReferences) != 0 {
							t.Fatal("unsupported language retained paired references")
						}
						if err := validatePairedReferences(request.RecipeReferences, options); err == nil || err.Error() != want {
							t.Fatalf("direct pair guard: got %v, want %q", err, want)
						}
					}
					var rejected bytes.Buffer
					if err := RenderReaderHTML(&rejected, doc, options); err == nil || err.Error() != want || rejected.Len() != 0 {
						t.Fatalf("public pair guard: got %v and %d bytes, want %q and zero bytes", err, rejected.Len(), want)
					}
				})
				t.Run("section-presentation-only", func(t *testing.T) {
					// The internal fragment checks source headings, not unavailable paired output.
					prepared, err := PrepareParentReader(doc, options)
					if err != nil {
						t.Fatal(err)
					}
					checkOutput(t, string(readerBody(prepared, readerTestLocale(t, language))))
				})
			}
			after, _ := json.Marshal(set)
			boundAfter, _ := json.Marshal(native.Books)
			rawAfter, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) || !bytes.Equal(boundBefore, boundAfter) || !bytes.Equal(rawBefore, rawAfter) {
				t.Fatal("presentation altered recipe source or binding")
			}
		})
	}
}

func TestReaderDesignLongCoverNative(t *testing.T) {
	if os.Getenv("BOOK_READER_NATIVE") != "1" {
		t.Skip("set BOOK_READER_NATIVE=1 for long-cover PDF controls")
	}
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				name := strings.TrimSpace(strings.Repeat("Fictional Long Name ", 6))
				child := ChildSummary{DisplayName: name, AgeLabel: "3 years"}
				options := ReaderOptions{Book1: &Book1{Child: child}, Book2: &Book2{Child: child}, Book1SourceContract: Book1SourceLegacyUnbound, ExpectedBook: number, ExpectedLanguage: language}
				doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: number, Language: language}}
				var rendered bytes.Buffer
				if err := RenderReaderHTML(&rendered, doc, options); err != nil {
					t.Fatal(err)
				}
				browser, err := sharedBrowser()
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				pdf, err := printIn(ctx, browser, rendered.Bytes(), Metadata{Language: language}, "<span></span>")
				if err != nil {
					t.Fatal(err)
				}
				pages := pageBoxes(t, pdf)
				if len(pages) == 0 {
					t.Fatal("cover absent")
				}
				var words []string
				for _, word := range pages[0].Words {
					words = append(words, word.Text)
					if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
						t.Fatalf("cover text outside margins: %+v", word)
					}
				}
				if !strings.Contains(strings.Join(words, " "), name) {
					t.Fatal("long recorded name did not remain whole on cover")
				}
				if dir := os.Getenv("BOOK_READER_EVIDENCE_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("long-cover-%s-%d.pdf", language, number)), pdf, 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestReaderDesignReasonHeadingNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, precedingMM := range []int{225, 240} {
			t.Run(fmt.Sprintf("%s/%dmm", language, precedingMM), func(t *testing.T) {
				_, set := pairReferenceFixture(t)
				card := set.Book2.MealSections[0].Recipes[0]
				card.SelectionReasons = []string{"First recorded explanation.", strings.Repeat("Long recorded explanation. ", 60)}
				card.NutritionTags = nil
				blocks := nativeRecipe(card, "Breakfast", 47)[1:]
				before, _ := json.Marshal(blocks)
				var body strings.Builder
				readerBlocks(&body, blocks, "B2-09", readerTestLocale(t, language))
				_, pages := readerNativePDF(t, language, fmt.Sprintf(`<div style="height:%dmm">PRECEDING</div><table class="reader-context"><tbody>%s</tbody></table>`, precedingMM, body.String()))
				found := false
				for _, page := range pages {
					text := strings.Join(strings.Fields(page), " ")
					if strings.Contains(text, "Chosen because") {
						found = true
						if !strings.Contains(text, card.SelectionReasons[0]) {
							t.Fatal("reason heading separated from first explanation")
						}
					}
				}
				text := strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
				if !found || strings.Count(text, "Long recorded explanation.") != 60 {
					t.Fatal("reason label or continuation text changed")
				}
				after, _ := json.Marshal(blocks)
				if !bytes.Equal(before, after) {
					t.Fatal("reason source blocks changed")
				}
			})
		}
	}
}
