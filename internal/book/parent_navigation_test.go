package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestParentPairedMasterNavigationUsesExactTitles(t *testing.T) {
	for _, number := range []int{1, 2} {
		doc := readerFixture(t, number, "en")
		text, want := "See B2-01 and B2-03.", "See Cover and identity and Contents and indexes."
		if number == 2 {
			text, want = "See B1-03.", "See How to use both books."
		}
		doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: text}}}, SourceSlot: "test/navigation"}})
		before, _ := json.Marshal(doc)
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, ReaderOptions{Book1: &Book1{}, Book2: &Book2{}, Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(compactNodeText(parseParentHTML(t, out.String())), want) {
			t.Fatalf("missing paired source title: %s", want)
		}
		after, _ := json.Marshal(doc)
		if !bytes.Equal(before, after) {
			t.Fatal("navigation projection changed source document")
		}
	}
}

func TestParentObsoleteNavigationOmissionIsExactAndScoped(t *testing.T) {
	doc := readerFixture(t, 1, "en")
	native := NativeBindings(profile.Stored{}, Set{})
	var navigation *bookdocx.ReaderModule
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-04" {
			navigation = node.Module
		}
	}
	if navigation == nil {
		t.Fatal("navigation module missing")
	}
	navigation.Content = native.Books[0].Modules["B1-04"]
	warning := "Do not force feeding. Suspected concerns do not establish a diagnosis."
	navigation.Content.Blocks = append(navigation.Content.Blocks, nativeText(warning))
	before, _ := json.Marshal(doc)
	prepared, err := PrepareParentReader(doc, ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range prepared.Nodes {
		if node.Module != nil && node.Module.Code == "B1-04" {
			blocks := node.Module.Content.Blocks
			if len(blocks) != 1 || blocks[0].Paragraph.Runs[0].Text != warning {
				t.Fatal("obsolete instructions survived or unrelated warning changed")
			}
		}
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) {
		t.Fatal("navigation omission changed source document")
	}
	for _, unknown := range []string{"See B2-99.", "Clinical context: CLD-01 | CLR-001; CLR-002."} {
		navigation.Content.Blocks = []bookdocx.Block{nativeText(unknown)}
		var out bytes.Buffer
		if err := RenderReaderHTML(&out, doc, ReaderOptions{Book1: &Book1{}, Book1SourceContract: Book1SourceLegacyUnbound}); err == nil || out.Len() != 0 {
			t.Fatalf("unknown reference or clinical identifier escaped: %q (%v)", unknown, err)
		}
	}
	source := native.Books[0].Modules["B1-04"].Blocks[0]
	source.Source = "original-word/navigation"
	navigation.Content.Blocks = []bookdocx.Block{source}
	if _, err := PrepareParentReader(doc, ReaderOptions{}); err == nil {
		t.Fatal("source-tagged body was omitted or rewritten")
	}
}

func TestParentNavigationUsesPinnedTitlesForMissingModules(t *testing.T) {
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1"}}
	labels := &parentLabels{aliases: map[string]string{}, known: map[string]bool{}}
	if err := prepareParentNavigation(&doc, labels, true); err != nil {
		t.Fatal(err)
	}
	for _, book := range []int{1, 2} {
		titles, err := bookdocx.ModuleTitles(book, "en", "v1")
		if err != nil {
			t.Fatal(err)
		}
		if len(titles) == 0 {
			t.Fatalf("book %d has no pinned module titles", book)
		}
		for code := range titles {
			if !labels.known[code] {
				t.Fatalf("book %d missing pinned title identity %s", book, code)
			}
		}
	}
}
