package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestParentTechnicalMasterSlotsKeepParentInstructions(t *testing.T) {
	var sources []parentTechnicalSource
	if err := json.Unmarshal(parentTechnicalJSON, &sources); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, source := range sources {
		t.Run(fmt.Sprintf("%d/%s", source.Book, source.Language), func(t *testing.T) {
			doc := readerFixture(t, source.Book, source.Language)
			before, _ := json.Marshal(doc)
			original := claimParagraphs(doc)
			if doc.TemplateSHA256 != source.SHA256 {
				t.Fatal("master hash changed")
			}
			for slot, rule := range source.Slots {
				if original[slot] != rule.Text {
					t.Fatalf("source differs at %s", slot)
				}
				count++
			}
			var isolated bookdocx.ReaderDocument
			if err := json.Unmarshal(before, &isolated); err != nil {
				t.Fatal(err)
			}
			if err := prepareParentTechnical(&isolated); err != nil {
				t.Fatal(err)
			}
			after := claimParagraphs(isolated)
			for slot, text := range original {
				rule, ok := source.Slots[slot]
				if !ok {
					if after[slot] != text {
						t.Fatalf("unrelated source instruction changed at %s", slot)
					}
					continue
				}
				want := strings.Replace(text, rule.Omit, "", 1)
				if after[slot] != want {
					t.Fatalf("unexpected omission at %s: %q", slot, after[slot])
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &Book1{}, Book2: &Book2{}}); err != nil {
				t.Fatal(err)
			}
			visible := compactNodeText(parseParentHTML(t, output.String()))
			for _, rule := range source.Slots {
				if rule.Text == rule.Omit && strings.Contains(visible, rule.Omit) {
					t.Fatalf("technical wrapper still printed: %s", rule.Omit)
				}
				if rule.Text != rule.Omit && !strings.Contains(visible, strings.Replace(rule.Text, rule.Omit, "", 1)) {
					t.Fatal("retained parent purpose or contents title missing")
				}
			}
			unchanged, _ := json.Marshal(doc)
			if !bytes.Equal(before, unchanged) || !bytes.Equal(doc.DOCX, isolated.DOCX) {
				t.Fatal("raw document or master bytes changed")
			}
		})
	}
	if count != 40 {
		t.Fatalf("checked %d technical source slots", count)
	}
}

func TestParentTechnicalOmissionsGuardExactSourceAndRuns(t *testing.T) {
	const slot = "master/book1/en/v1/p16"
	const retained = "Book 1 is the child-specific assessment, target, guidance and monitoring companion. It explains what the child needs, what the family should monitor and when professional review is required."
	for _, changed := range []string{"hash", "text"} {
		doc := readerFixture(t, 1, "en")
		if changed == "hash" {
			doc.TemplateSHA256 = "changed"
		} else {
			for _, node := range doc.Nodes {
				if node.Paragraph != nil && node.Paragraph.SourceSlot == slot {
					node.Paragraph.Runs[0].Text += " changed"
				}
			}
		}
		var output bytes.Buffer
		if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &Book1{}}); err == nil || output.Len() != 0 {
			t.Fatalf("changed %s accepted: %v", changed, err)
		}
	}
	doc := readerFixture(t, 1, "en")
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil && p.SourceSlot == slot {
			text := claimParagraphs(doc)[slot]
			cut := len(retained) + 15
			p.Runs = []bookdocx.Run{{Text: text[:cut], Bold: true}, {Text: text[cut:], Italic: true}}
		}
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "unrelated/source", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Generation principles"}}}}})
	if err := prepareParentTechnical(&doc); err != nil {
		t.Fatal(err)
	}
	if claimParagraphs(doc)[slot] != retained || claimParagraphs(doc)["unrelated/source"] != "Generation principles" {
		t.Fatal("partial omission changed retained or unrelated words")
	}
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil && p.SourceSlot == slot && (!p.Runs[0].Bold || !p.Runs[1].Italic) {
			t.Fatal("retained run formatting changed")
		}
	}
}

func TestParentTechnicalMealSummaryAndLegacyPreserveRecordedContent(t *testing.T) {
	b1, b2 := recordedParentBooks()
	b1.Letter.Body = []string{"Recorded amount: 12.50 g. Suspected concerns do not establish a diagnosis."}
	b2.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{{RecipeID: "MG-R-00285", Title: "Source recipe", Ingredients: []IngredientLine{{Name: "Amaranth grain", Quantity: "0.30 g"}}}}}}
	before, _ := json.Marshal([]any{b1, b2})
	bindings := NativeBindings(profile.Stored{}, Set{Book1: b1, Book2: b2})
	doc := readerFixture(t, 1, "en")
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-19" {
			node.Module.Content = bindings.Books[0].Modules["B1-19"]
		}
	}
	var native, legacy1, legacy2 bytes.Buffer
	if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &b1, Book2: &b2}); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy1, Kind1, b1.Metadata, b1); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy2, Kind2, b2.Metadata, b2); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, native.String()))
	for _, want := range []string{"Breakfast: 1 selected recipes.", "No clock times were recorded."} {
		if !strings.Contains(text, want) {
			t.Fatalf("lost meal fact or schedule limitation: %s", want)
		}
	}
	for _, output := range []string{native.String(), legacy1.String(), legacy2.String()} {
		if strings.Contains(output, "original IDs") || strings.Contains(output, "stable recipe and beverage codes") || strings.Contains(output, "Editable content and layout framework") {
			t.Fatal("technical navigation printed")
		}
	}
	if !strings.Contains(compactNodeText(parseParentHTML(t, legacy1.String())), b1.Letter.Body[0]) || !strings.Contains(compactNodeText(parseParentHTML(t, legacy2.String())), "0.30 g") {
		t.Fatal("legacy recorded instructions or amounts changed")
	}
	after, _ := json.Marshal([]any{b1, b2})
	if !bytes.Equal(before, after) {
		t.Fatal("source model or recipe IDs changed")
	}
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-19" {
			node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("See B2-99."))
		}
	}
	native.Reset()
	if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &b1, Book2: &b2}); err == nil || native.Len() != 0 {
		t.Fatal("unknown navigation escaped")
	}
}
