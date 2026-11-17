package book

import (
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func TestNativeSignoffRoleTableOwnership(t *testing.T) {
	credits := []CreditRow{{Role: "Role <one>", Name: "Recorded & name"}, {Role: "Role two"}}
	blocks := nativeSignoff(ChildSummary{}, Metadata{}, credits)
	plain := append([]bookdocx.Block(nil), blocks...)
	for i := range plain {
		plain[i].Role = ""
	}
	if nativeContentHash(blocks) != nativeObjectHash(plain) {
		t.Fatal("sign-off presentation changed source ownership")
	}
	for i, credit := range credits {
		heading, row := blocks[2+i*2], blocks[3+i*2]
		if heading.Role != "signoff-heading" || row.Role != "signoff-table" || heading.Paragraph.Runs[0].Text != credit.Role || row.Table.Rows[1][0] != credit.Name {
			t.Fatalf("role/name association changed: %+v", credit)
		}
		if row.Table.Rows[1][1] != "" || row.Table.Rows[1][2] != "" {
			t.Fatal("signature or date was filled")
		}
	}
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/book%d", language, number), func(t *testing.T) {
				set := paritySet(t, language)
				if number == 2 {
					set = parityBook2(t, language)
				}
				set.Book1.SignoffCredits, set.Book2.SignoffCredits = credits, credits
				forms := nativeSignoff(set.Book1.Child, set.Book1.Metadata, credits)
				key := "B1-63"
				if number == 2 {
					forms = nativeSignoff(set.Book2.Child, set.Book2.Metadata, credits)
					key = "B2-56"
				}
				native := NativeBindings(profile.Stored{}, set)
				owners := 0
				for path, binding := range native.fallback.Bindings {
					if strings.HasPrefix(path, nativeModulePath(number, key)+"/") && binding.Owner.Source == "assembled-form" {
						owners++
						if binding.Owner.Revision != nativeContentHash(forms) {
							t.Fatal("sign-off layout changed localization ownership")
						}
					}
				}
				if owners == 0 {
					t.Fatal("no assembled sign-off ownership exercised")
				}
				_, rendered := parityBookHTML(t, set, number)
				groups := compactHTMLNodes(t, rendered, func(n *html.Node) bool { return n.Data == "div" && formattingClass(n, "reader-signoff") })
				if len(groups) != len(credits) {
					t.Fatalf("got %d sign-off groups, want %d", len(groups), len(credits))
				}
				for i, group := range groups {
					text := formattingText(group)
					if !strings.Contains(text, credits[i].Role) || !strings.Contains(text, credits[i].Name) || strings.Contains(text, credits[1-i].Role) {
						t.Fatal("sign-off group lost or borrowed another role/name")
					}
					tables := compactHTMLNodes(t, nodeHTML(group), func(n *html.Node) bool { return n.Data == "table" })
					blanks := 2
					if credits[i].Name == "" {
						blanks++
					}
					if len(tables) != 1 || strings.Count(nodeHTML(group), `class="write-line"`) != blanks {
						t.Fatal("sign-off lost its own table or blank cells")
					}
				}
			})
		}
	}
}

func TestNativeSignoffPageBoundary(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			var body strings.Builder
			var credits []CreditRow
			for _, offset := range []int{170, 190, 210, 230} {
				fmt.Fprintf(&body, `<section style="break-before:page"><div style="height:%dmm"></div>`, offset)
				pair := []CreditRow{{Role: fmt.Sprintf("ROLE-%d-A", offset), Name: fmt.Sprintf("NAME-%d-A", offset)}, {Role: fmt.Sprintf("ROLE-%d-B", offset)}}
				credits = append(credits, pair...)
				readerContextStart(&body, "Synthetic sign-off boundary", "")
				readerBlocks(&body, nativeSignoff(ChildSummary{}, Metadata{}, pair), "B1-63", nil)
				body.WriteString("</tbody></table></section>")
			}
			_, pages := readerNativePDF(t, language, body.String())
			if len(pages) < 4 {
				t.Fatal("page boundaries were not exercised")
			}
			compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
			for _, credit := range credits {
				seen := 0
				for p, text := range pages {
					text = compact(text)
					if strings.Contains(text, credit.Role) {
						seen++
						if !strings.Contains(text, credit.Role+"PrintednameSignatureDate"+credit.Name) {
							t.Errorf("page %d separates %s from its own signature row", p+1, credit.Role)
						}
					}
				}
				if seen != 1 {
					t.Errorf("role %s occurred on %d pages", credit.Role, seen)
				}
			}
		})
	}
}
