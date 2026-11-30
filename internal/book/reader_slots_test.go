package book

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"golang.org/x/net/html"
)

func TestReaderSlotsPreservePlacementAcrossContentLengths(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				r, options := compactFixture(t, number, language)
				if number == 2 {
					options.Book2.Child.DisplayName = "Recorded child"
					m := r.Modules["B2-56"]
					m.Blocks = append(m.Blocks, nativeSignoff(ChildSummary{DisplayName: "Recorded child"}, Metadata{}, []CreditRow{{Role: "Recorded reviewer", Name: "Recorded name"}})...)
					r.Modules["B2-56"] = m
				}
				code := fmt.Sprintf("B%d-01", number)
				entryID := `R/001 <exact & "value">`
				r.Modules[code] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("SHORT-VALUE 0.005 g")}, Entries: []bookdocx.Entry{{ID: entryID, Blocks: []bookdocx.Block{nativeText("EXACT-ENTRY-TEXT")}}}}
				var fixedBefore map[string]string
				var slotsBefore map[string]bool
				for _, longer := range []bool{false, true} {
					if longer {
						m := r.Modules[code]
						m.Blocks = []bookdocx.Block{nativeText(strings.Repeat("দীর্ঘ বিবরণ विस्तृत विवरण 12.50 mL ", 100))}
						r.Modules[code] = m
					}
					d, err := bookdocx.ReadContent(context.Background(), r)
					if err != nil {
						t.Fatal(err)
					}
					body := string(readerBody(d, readerTestLocale(t, language), options))
					nodes := compactHTMLNodes(t, body, func(n *html.Node) bool { return compactAttr(n, "data-slot") != "" })
					bySlot := map[string]*html.Node{}
					fixed, slots := map[string]string{}, map[string]bool{}
					for _, node := range nodes {
						slot := compactAttr(node, "data-slot")
						if slots[slot] || compactAttr(node, "id") != slot {
							t.Fatalf("duplicate or unaddressable slot %q", slot)
						}
						bySlot[slot], slots[slot] = node, true
						if region := compactAttr(node, "data-region"); region == "fixed" || region == "module-title" {
							fixed[slot] = compactNodeText(node)
						}
					}
					for _, node := range d.Nodes {
						if p := node.Paragraph; p != nil {
							var text strings.Builder
							for _, run := range p.Runs {
								text.WriteString(run.Text)
							}
							if got, ok := fixed[p.SourceSlot]; !ok || got != text.String() {
								t.Fatalf("fixed paragraph lost its exact source slot: %s", p.SourceSlot)
							}
						}
						if m := node.Module; m != nil {
							if number == 2 && m.Code == "B2-56" {
								if bySlot[m.Code] == nil || bySlot[m.Code+".output.blocks"] == nil || bySlot[m.Code+".title"] != nil {
									t.Fatal("signoff lost its section or output slot")
								}
								text := compactNodeText(bySlot[m.Code])
								for _, want := range []string{map[string]string{"en": "Sign-off", "bn": "স্বাক্ষর", "hi": "हस्ताक्षर"}[language], "Recorded child", "Recorded reviewer", "Recorded name", "Signature", "Date"} {
									if !strings.Contains(text, want) {
										t.Fatalf("signoff lost %q", want)
									}
								}
								continue
							}
							var title strings.Builder
							for _, p := range m.Title {
								for _, run := range p.Runs {
									title.WriteString(run.Text)
								}
							}
							if fixed[m.Code+".title"] != title.String() || bySlot[m.Code] == nil || bySlot[m.Code+".output.blocks"] == nil {
								t.Fatalf("missing section or changed fixed title: %s", m.Code)
							}
						}
					}
					entry := bySlot[code+".output.entry/"+url.PathEscape(entryID)]
					if entry == nil || compactAttr(entry, "data-recipe") != entryID || !strings.Contains(compactNodeText(entry), "EXACT-ENTRY-TEXT") {
						t.Fatal("entry lost its scoped original identity or exact content")
					}
					for _, block := range r.Modules[code].Blocks {
						if !strings.Contains(compactNodeText(bySlot[code+".output.blocks"]), block.Paragraph.Runs[0].Text) {
							t.Fatal("variable text escaped its designated output region")
						}
					}
					if longer && (!reflect.DeepEqual(fixedBefore, fixed) || !reflect.DeepEqual(slotsBefore, slots)) {
						t.Fatal("variable length changed fixed content or slot assignments")
					}
					fixedBefore, slotsBefore = fixed, slots
				}
			})
		}
	}
}

func compactAttr(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
