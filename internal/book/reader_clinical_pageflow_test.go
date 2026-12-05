package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestReaderClinicalHeaderKeepsFirstRow(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		native := NativeBindings(profile.Stored{Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}}, Set{})
		for _, code := range []string{"B1-05", "B1-52", "B1-60"} {
			doc := readerFixture(t, 1, language)
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == code {
					node.Module.Content = native.Books[0].Modules[code]
					doc.Nodes = []bookdocx.ReaderNode{node}
					break
				}
			}
			if len(doc.Nodes) != 1 {
				t.Fatalf("source module %s missing", code)
			}
			doc, err := PrepareParentReader(doc, ReaderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(doc)
			body := string(readerBody(doc, readerTestLocale(t, language)))
			for _, precedingMM := range []int{0, 215, 220, 225, 230} {
				t.Run(fmt.Sprintf("%s/%s/%dmm", language, code, precedingMM), func(t *testing.T) {
					prefix := ""
					if precedingMM > 0 {
						prefix = fmt.Sprintf(`<div style="height:%dmm">PRECEDING-CONTENT</div>`, precedingMM)
					}
					_, pages := readerNativePDF(t, language, prefix+body)
					headerPage, recordPage := -1, -1
					for i, page := range pages {
						if strings.Contains(page, "RECORDED FIELD") {
							headerPage = i
						}
						if strings.Contains(page, "Suspected") && strings.Contains(page, "Yes") {
							recordPage = i
						}
					}
					if headerPage < 0 || headerPage != recordPage {
						t.Fatalf("clinical header page %d, first record page %d: %q", headerPage+1, recordPage+1, pages)
					}
					all := strings.Join(pages, "\n")
					for _, value := range []string{"RECORDED FIELD", "RECORDED VALUE", "CLASS", "Suspected", "swallowing", "difficulty", "Yes"} {
						if strings.Count(all, value) != 1 {
							t.Errorf("clinical field changed or duplicated: %q", value)
						}
					}
				})
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("clinical source changed during pagination")
			}
		}
	}
}
