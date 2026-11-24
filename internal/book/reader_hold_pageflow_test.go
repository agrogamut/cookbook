package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"golang.org/x/text/unicode/norm"
)

func TestReaderPageFlowHeldNoticeJoinsFollowingChapter(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/held=%v", language, held), func(t *testing.T) {
				source := readerFixture(t, 1, language)
				request := bookdocx.Request{Book: 1, Language: language, Version: "v1", Modules: map[string]bookdocx.Module{}}
				for _, node := range source.Nodes {
					if node.Module != nil {
						request.Modules[node.Module.Code] = node.Module.Content
					}
				}
				opts := ReaderOptions{Book1: &Book1{}}
				if held {
					opts.Book1.RecipeHold = (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
					native := NativeSet{Books: [2]bookdocx.Request{request, {Modules: map[string]bookdocx.Module{}}}}
					applyNativeRecipeHold(Set{Book1: *opts.Book1}, &native)
					request = native.Books[0]
				}
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				doc, err = PrepareParentReader(doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				start, end := -1, -1
				var noticeTitle, chapter string
				for i, node := range doc.Nodes {
					if m := node.Module; m != nil {
						if m.Code == "B1-03" {
							start = i
							for _, p := range m.Title {
								for _, run := range p.Runs {
									noticeTitle += run.Text
								}
							}
						}
						if m.Code == "B1-05" {
							end = i + 1
							break
						}
					}
					if start >= 0 && node.Paragraph != nil && node.Paragraph.Style == "Heading1" {
						for _, run := range node.Paragraph.Runs {
							chapter += run.Text
						}
					}
				}
				if start < 0 || end <= start || noticeTitle == "" || chapter == "" {
					t.Fatal("source notice and following chapter boundary missing")
				}
				doc.Nodes = doc.Nodes[start:end]
				before, _ := json.Marshal(doc)
				body := string(readerBody(doc, readerTestLocale(t, language)))
				labels, err := newParentLabels(opts)
				if err != nil {
					t.Fatal(err)
				}
				if err := validateParentHTML([]byte(body), labels); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(body, `data-module="B1-04"`) == held {
					t.Fatal("navigation suppression does not match hold state")
				}
				_, pages := readerNativePDF(t, language, body)
				compact := func(s string) string { return norm.NFC.String(strings.Join(strings.Fields(s), "")) }
				pageOf := func(text string) int {
					for i, page := range pages {
						if strings.Contains(compact(page), compact(text)) {
							return i
						}
					}
					return -1
				}
				noticePage, chapterPage := pageOf(noticeTitle), pageOf(chapter)
				if noticePage < 0 || chapterPage < 0 || (noticePage == chapterPage) != held {
					t.Fatalf("held=%v notice page=%d chapter page=%d: %q", held, noticePage+1, chapterPage+1, pages)
				}
				if held && (strings.Count(compact(strings.Join(pages, "")), compact(models.SwallowingReviewMessage)) != 1 || strings.Contains(body, `class="recipe reader-recipe"`)) {
					t.Fatal("hold notice changed or recipe space introduced")
				}
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("pagination changed source nodes")
				}
			})
		}
	}
}
