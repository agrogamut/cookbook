package book

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/net/html"
)

func formattingText(n *html.Node) string {
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return text.String()
}

func formattingClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, value := range strings.Fields(a.Val) {
				if value == class {
					return true
				}
			}
		}
	}
	return false
}

func TestReaderFormattingWarningRoles(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			set := paritySet(t, language)
			_, after := parityHTML(t, set)
			warnings := compactHTMLNodes(t, after, func(n *html.Node) bool {
				return n.Data == "div" && formattingClass(n, "warning")
			})
			for _, section := range set.Book1.Sections {
				trackers := append([]TrackerSpec(nil), section.Trackers...)
				for _, domain := range section.Domains {
					if domain.Tracker != nil {
						trackers = append(trackers, *domain.Tracker)
					}
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: when to seek advice") && strings.Contains(text, domain.RedFlag)
					}
					if !found {
						t.Errorf("%s red flag lost its own warning role", section.BlockID)
					}
					referrals := compactHTMLNodes(t, after, func(n *html.Node) bool {
						return n.Data == "p" && formattingClass(n, "domain-referral")
					})
					found = false
					for _, referral := range referrals {
						text := formattingText(referral)
						found = found || strings.Contains(text, "Who to approach:") && strings.Contains(text, domain.Referral)
					}
					if !found {
						t.Errorf("%s referral lost its own label", section.BlockID)
					}
				}
				for _, tracker := range trackers {
					if tracker.Alarm == "" {
						continue
					}
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: when this needs attention") && strings.Contains(text, tracker.Alarm)
					}
					if !found {
						t.Errorf("%s tracker alarm separated from warning heading", section.BlockID)
					}
				}
				if callout := section.Callout; callout != nil {
					found := false
					for _, warning := range warnings {
						text := formattingText(warning)
						found = found || strings.Contains(text, "Warning: "+callout.Heading) && strings.Contains(text, callout.Body)
					}
					if !found {
						t.Errorf("%s callout severity lost", section.BlockID)
					}
				}
			}
		})
	}
	var body strings.Builder
	readerBlocks(&body, nativeSection(Section{BlockID: "source", Callout: &Callout{Severity: "info", Heading: "Exact heading", Body: "Exact <source> body"}}), "B1-01", nil)
	if !strings.Contains(body.String(), "Note: Exact heading") || strings.Contains(body.String(), `class="callout warning"`) || !strings.Contains(body.String(), "Exact &lt;source&gt; body") {
		t.Fatal("informational or escaped source text changed its role")
	}
}

func TestReaderFormattingSafetyReferenceIdentity(t *testing.T) {
	for _, long := range []bool{false, true} {
		rule := "Exact source rule"
		if long {
			rule = strings.Repeat("Exact source rule. ", 100)
		}
		var body strings.Builder
		readerBlocks(&body, nativeSafety(Book2{SafetySOP: []SafetyGuideline{{SOPID: "SOP-001", Area: "Source area", Rule: rule, Status: "Source status", EvidenceTitle: "Exact evidence", EvidenceAuthority: "Source authority", EvidenceYear: "2026", SourceURL: "https://example.org/synthetic"}}}), "B2-07", nil)
		tables := compactHTMLNodes(t, body.String(), func(n *html.Node) bool { return n.Data == "table" })
		if len(tables) == 0 {
			t.Fatal("no safety record tables")
		}
		for _, table := range tables {
			headers := compactHTMLNodes(t, nodeHTML(table), func(n *html.Node) bool { return n.Data == "thead" })
			if len(headers) != 1 || !strings.Contains(formattingText(headers[0]), "SOP-001") {
				t.Fatal("safety evidence or long rule has no repeating source identity")
			}
		}
		for _, value := range []string{rule, "Exact evidence", "Source authority", "2026", "https://example.org/synthetic"} {
			if strings.Count(body.String(), value) != 1 {
				t.Fatalf("source value was lost or duplicated: %q", value)
			}
		}
	}
}

func nodeHTML(n *html.Node) string {
	var b strings.Builder
	_ = html.Render(&b, n)
	return b.String()
}

func TestReaderFormattingPreservesContentOwnership(t *testing.T) {
	set := paritySet(t, "en")
	n := NativeBindings(profile.Stored{}, set)
	before, _ := json.Marshal(n.Books[0])
	doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	roles := 0
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		original := n.Books[0].Modules[node.Module.Code].Blocks
		copied := node.Module.Content.Blocks
		for i := range original {
			if copied[i].Role != original[i].Role {
				t.Fatal("Reader lost presentation role")
			}
			if copied[i].Role != "" {
				roles++
			}
		}
		plain := append([]bookdocx.Block(nil), original...)
		for i := range plain {
			plain[i].Role = ""
		}
		if nativeContentHash(original) != nativeObjectHash(plain) {
			t.Fatal("presentation changed source-content revision")
		}
		for i := range plain {
			if plain[i].Paragraph != nil {
				p := *plain[i].Paragraph
				p.Runs = append([]bookdocx.Run(nil), p.Runs...)
				p.Runs[0].Text += " changed source"
				plain[i].Paragraph = &p
				if nativeContentHash(original) == nativeContentHash(plain) {
					t.Fatal("real source change did not change revision")
				}
				break
			}
		}
	}
	if roles < 3 {
		t.Fatal("role round trip not exercised")
	}
	after, _ := json.Marshal(n.Books[0])
	if string(before) != string(after) {
		t.Fatal("content hashing or Reader changed the caller")
	}
}
