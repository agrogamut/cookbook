package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/net/html"
)

func TestRecipeListDisplayRetainsGuidanceAndExactOccurrences(t *testing.T) {
	for _, state := range []string{"available", "none_selected", "held"} {
		t.Run(state, func(t *testing.T) {
			stored, set := navigationPreparationFixture(t, state)
			if state == "available" {
				card := set.Book2.MealSections[0].Recipes[0]
				set.Book2.MealSections[0].Recipes = nil
				set.Book2.SelectionRuns[0].Result.Recipes = nil
				for number := 1; number <= 30; number++ {
					item := card
					item.Number, item.RecipeID, item.Title = number, fmt.Sprintf("SYNTHETIC-%03d", number), fmt.Sprintf("Synthetic selected dish %02d", number)
					texture := fmt.Sprintf("Recorded test texture %02d", number)
					item.Serving, item.TextureServing = fmt.Sprintf("%d g", number+100), &texture
					item.Meta = recipeMeta(0, 0, number+100, "", texture)
					set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, item)
					set.Book2.SelectionRuns[0].Result.Recipes = append(set.Book2.SelectionRuns[0].Result.Recipes, models.RankedRecipe{RecipeID: item.RecipeID, RecipeName: item.Title, Source: item.Source})
				}
				set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
				set.Book1.Sections = []Section{recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections))}
			}
			before := nativeObjectHash(set)
			prepared, expected := navigationPrepareCurrentPair(t, stored, set)
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &expected}
			for i, result := range prepared {
				raw := nativeObjectHash(result.RawDocument)
				nav, err := nativeNavigation(*result.PreparedDocument, options)
				if err != nil {
					t.Fatal(err)
				}
				nav, err = bindNativeNavigationPurposes(result.HTML, nav, *result.PreparedDocument, options)
				if err != nil {
					t.Fatal(err)
				}
				body, err := applyNavigationOccurrences(result.HTML, *result.PreparedDocument, true, options)
				if err != nil {
					t.Fatal(err)
				}
				body, err = applyNativeNavigation(body, nav)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(nav.References, expected.References) || raw != nativeObjectHash(result.RawDocument) {
					t.Fatal("display changed selected occurrences or audit source")
				}
				assertRecipeListDisplay(t, body, i+1, state, expected.References)
				if i == 1 && state == "available" {
					for _, code := range []string{"B2-03", "B2-05", "B2-28"} {
						found := false
						for _, node := range result.RawDocument.Nodes {
							if node.Module != nil && node.Module.Code == code {
								count := 0
								for _, block := range node.Module.Content.Blocks {
									count += len(block.RecipeOccurrences)
								}
								found = count == 30
							}
						}
						if !found {
							t.Fatalf("raw %s lost selected occurrences", code)
						}
					}
				}
				var legacy bytes.Buffer
				kind, meta, model := Kind1, set.Book1.Metadata, any(set.Book1)
				if i == 1 {
					kind, meta, model = Kind2, set.Book2.Metadata, set.Book2
				}
				if err := RenderHTML(&legacy, kind, meta, model); err != nil {
					t.Fatal(err)
				}
				body, legacyNav, err := applyLegacyNavigation(legacy.Bytes(), i+1, expected.References)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(legacyNav.References, expected.References) {
					t.Fatal("legacy display changed selected occurrence identity")
				}
				assertRecipeListDisplay(t, body, i+1, state, expected.References)
			}
			if before != nativeObjectHash(set) {
				t.Fatal("rendering changed the assembled source")
			}
		})
	}
}

func assertRecipeListDisplay(t *testing.T, body []byte, book int, state string, refs []bookdocx.RecipeReference) {
	t.Helper()
	forbiddenValues := []string{`id="recipe-link-`, navigationID(1, "section", "B1-RECIPEINDEX-01")}
	if state != "held" {
		forbiddenValues = append(forbiddenValues, `data-module="B2-03"`, `data-module="B2-05"`)
	}
	for _, forbidden := range forbiddenValues {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("removed display list remains: %s", forbidden)
		}
	}
	text := readerVisibleText(t, string(body))
	if state == "held" && (!strings.Contains(text, models.SwallowingReviewMessage) || strings.Contains(string(body), `data-recipe-return=`) || strings.Contains(string(body), `data-navigation-occurrences=`)) {
		t.Fatal("held display lost its safety notice or gained selected recipe returns")
	}
	if strings.Contains(text, "Return to Book 1, Recipe links") || strings.Contains(text, "meal entries and Portion and texture") {
		t.Fatal("removed list retained a printed locator")
	}
	if book == 1 {
		for _, value := range []string{fixedGuidanceSource[15].Text, fixedGuidanceSource[26].Text, fixedGuidanceSource[27].Text} {
			if !strings.Contains(text, value) {
				t.Fatalf("reading guidance lost %q", value)
			}
		}
		if state == "available" && strings.Count(string(body), `id="`+navigationReadingGuideID()+`"`) != 1 {
			t.Fatal("reading guide lacks one visible return destination")
		}
	} else if state == "available" {
		returns := compactHTMLNodes(t, string(body), func(n *html.Node) bool { return compactClass(n, "recipe-return") })
		if len(returns) != len(refs) || len(refs) != 30 {
			t.Fatalf("return links: got %d, want 30", len(returns))
		}
		for i, ref := range refs {
			if navigationAttr(returns[i], "data-recipe-return") != navigationRecipeID(2, ref) || !strings.Contains(renderTestHTMLNode(returns[i]), navigationReadingGuideID()) {
				t.Fatal("return link lost occurrence identity or its guide destination")
			}
			card := navigationTestElement(t, body, "id", navigationRecipeID(2, ref))
			article := navigationAncestor(card, "article")
			if article == nil {
				article = card
			}
			for _, value := range []string{ref.Title, fmt.Sprintf("%d g", i+101), fmt.Sprintf("Recorded test texture %02d", i+1)} {
				if !strings.Contains(navigationNodeText(article), value) {
					t.Fatalf("recipe lost %q", value)
				}
			}
		}
	}
}

func renderTestHTMLNode(node *html.Node) string {
	var out bytes.Buffer
	_ = html.Render(&out, node)
	return out.String()
}

func TestRecipeListSourceMutationRejectedBeforeDisplay(t *testing.T) {
	for _, code := range []string{"B2-03", "B2-05"} {
		stored, set := navigationPreparationFixture(t, "available")
		native := NativeBindings(stored, set)
		if err := NativePhotos(&native, set); err != nil {
			t.Fatal(err)
		}
		if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
			t.Fatal(err)
		}
		request := native.Books[1]
		expected := native.PairedReferenceExpectation()
		signoff, err := native.Book2SignoffExpectation(set.Book2)
		if err != nil {
			t.Fatal(err)
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", ExpectedChildID: &stored.ChildID, PairedReferences: &expected, Book2Signoff: signoff}
		setBefore, requestBefore := nativeObjectHash(set), nativeObjectHash(request)
		doc, err := bookdocx.ReadContent(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		docBefore := nativeObjectHash(doc)
		var positive bytes.Buffer
		if err := RenderReaderHTML(&positive, doc, options); err != nil || positive.Len() == 0 {
			t.Fatalf("unchanged current list source failed: %v", err)
		}
		if nativeObjectHash(doc) != docBefore || nativeObjectHash(request) != requestBefore || nativeObjectHash(set) != setBefore {
			t.Fatal("positive rendering changed the source")
		}
		for _, damage := range []string{"text", "source", "number", "missing", "duplicate"} {
			t.Run(code+"/"+damage, func(t *testing.T) {
				changed := request
				changed.Modules = make(map[string]bookdocx.Module, len(request.Modules))
				for key, module := range request.Modules {
					changed.Modules[key] = module
				}
				module := changed.Modules[code]
				data, err := json.Marshal(module.Blocks)
				if err != nil {
					t.Fatal(err)
				}
				module.Blocks = nil
				if err := json.Unmarshal(data, &module.Blocks); err != nil {
					t.Fatal(err)
				}
				switch damage {
				case "text":
					module.Blocks[0].Paragraph.Runs[0].Text += " changed"
				case "source":
					module.Blocks[0].RecipeOccurrences[0].SourceKey += "changed"
				case "number":
					module.Blocks[0].RecipeOccurrences[0].Number++
				case "missing":
					module.Blocks = nil
				case "duplicate":
					module.Blocks = append(module.Blocks, module.Blocks[0])
				}
				changed.Modules[code] = module
				changedBefore := nativeObjectHash(changed)
				doc, err := bookdocx.ReadContent(context.Background(), changed)
				if damage == "missing" {
					want := "module " + code + ": module requires content or an explicit gap, exclusively"
					if err == nil || err.Error() != want || !reflect.DeepEqual(doc, bookdocx.ReaderDocument{}) {
						t.Fatalf("missing blocks reached the wrong structural boundary: %v", err)
					}
					if nativeObjectHash(changed) != changedBefore || nativeObjectHash(request) != requestBefore || nativeObjectHash(set) != setBefore {
						t.Fatal("structural rejection changed the source")
					}
					return
				}
				if err != nil {
					t.Fatalf("valid structure rejected before list-source validation: %v", err)
				}
				docBefore := nativeObjectHash(doc)
				var output bytes.Buffer
				err = RenderReaderHTML(&output, doc, options)
				if err == nil || err.Error() != "recipe list source changed at "+code || output.Len() != 0 {
					t.Fatalf("changed list source reached the wrong rejection boundary: %v", err)
				}
				if nativeObjectHash(doc) != docBefore || nativeObjectHash(changed) != changedBefore || nativeObjectHash(request) != requestBefore || nativeObjectHash(set) != setBefore {
					t.Fatal("source rejection changed the source")
				}
			})
		}
	}
}
