package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func book1ProseFixture(t *testing.T, held bool) (Set, bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	set.Book1.Sections = append(set.Book1.Sections, Section{BlockID: "B1-015", Title: "Recorded illness guidance", Prose: []string{"Recorded urgent-care warning.", "Recorded source review status."}})
	if held {
		s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
		set = parentFixtureHeldSet(s, set)
	}
	native := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	return set, doc, parentFixtureOptions(t, s, set, native, 1)
}

func TestParentBook1ProseExactReaderSlots(t *testing.T) {
	_, doc, _ := book1ProseFixture(t, false)
	if doc.TemplateSHA256 != parentBook1MasterSHA {
		t.Fatal("source master changed")
	}
	slots := claimParagraphs(doc)
	for key, rule := range parentBook1MasterText {
		if slots["master/book1/en/v1/"+key] != rule.Source {
			t.Fatalf("runtime source differs at %s: %q", key, slots["master/book1/en/v1/"+key])
		}
		t.Logf("master/book1/en/v1/%s = %s", key, rule.Source)
	}
}

func TestParentBook1ProseOrdinaryAndHeld(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			set, doc, options := book1ProseFixture(t, held)
			before, _ := json.Marshal(set)
			raw, _ := json.Marshal(doc)
			original := claimParagraphs(doc)
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			shown := claimParagraphs(prepared)
			for key, rule := range parentBook1MasterText {
				if shown["master/book1/en/v1/"+key] != rule.Display {
					t.Fatalf("projection missing at %s", key)
				}
			}
			questions := 0
			for slot, text := range original {
				if strings.HasPrefix(slot, "master/book1/en/v1/t15/r") && strings.Contains(slot, "/c2/") && text != "FAQ topic" {
					questions++
					if rule, ok := parentBook1MasterText[strings.TrimPrefix(slot, "master/book1/en/v1/")]; ok {
						text = rule.Display
					}
					if shown[slot] != text {
						t.Fatalf("question changed at %s", slot)
					}
				}
			}
			if questions != 14 {
				t.Fatalf("questions=%d", questions)
			}
			for p := 72; p <= 89; p++ {
				slot := fmt.Sprintf("master/book1/en/v1/p%d", p)
				if _, projected := parentBook1MasterText[fmt.Sprintf("p%d", p)]; !projected && original[slot] != shown[slot] {
					t.Fatalf("writing/review field changed: %s", slot)
				}
			}
			for row := 1; row <= 5; row++ {
				for col := 1; col <= 2; col++ {
					slot := fmt.Sprintf("master/book1/en/v1/t16/r%d/c%d/p1", row, col)
					if original[slot] != shown[slot] || col == 2 && shown[slot] != "" {
						t.Fatalf("approval record changed: %s", slot)
					}
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err != nil {
				t.Fatal(err)
			}
			text := compactNodeText(parseParentHTML(t, output.String()))
			for _, want := range []string{"Medical review and emergency guidance still apply.", "Recorded urgent-care warning.", "Recorded source review status.", "When should feeding, growth or development concerns be reviewed urgently?", "Final clinician or dietitian approval recorded", "Clinical stop and review rules passed"} {
				if !strings.Contains(text, want) {
					t.Fatalf("source limit/status or honest gap missing: %s", want)
				}
			}
			for _, forbidden := range []string{parentBook1FAQDisplayGap, "FAQ framework", "The final personalized edition", "approved answer master", "codes cross-validated", "evidence identifiers", "allergy tags"} {
				if strings.Contains(text, forbidden) {
					t.Fatalf("technical prose survived: %s", forbidden)
				}
			}
			if strings.Count(text, "☐") != 9 || strings.Contains(text, "☑") {
				t.Fatal("unchecked review status changed")
			}
			if held && (!strings.Contains(text, models.SwallowingReviewMessage) || len(prepared.RecipeReferences) != 0) {
				t.Fatal("hold changed")
			}
			after, _ := json.Marshal(set)
			afterDoc, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
				t.Fatal("source/status/selected identity changed")
			}
			copy := doc
			if err := json.Unmarshal(raw, &copy); err != nil {
				t.Fatal(err)
			}
			if err := prepareParentBook1Prose(&copy); err != nil {
				t.Fatal(err)
			}
			if len(copy.Nodes) != len(doc.Nodes) {
				t.Fatal("source context node removed")
			}
			for i, node := range doc.Nodes {
				if node.Table != nil && (copy.Nodes[i].Table == nil || node.Table.ContextParagraphs != copy.Nodes[i].Table.ContextParagraphs || len(node.Table.Rows) != len(copy.Nodes[i].Table.Rows)) {
					t.Fatal("fixed table context or rows changed")
				}
			}
		})
	}
}

func TestParentBook1ProseSourceDriftIsAtomic(t *testing.T) {
	for _, drift := range append([]string{"hash", "version"}, sortedBook1ProseKeys()...) {
		t.Run(drift, func(t *testing.T) {
			_, doc, options := book1ProseFixture(t, false)
			if drift == "hash" {
				doc.TemplateSHA256 = "changed"
			}
			if drift == "version" {
				doc.Version = "changed"
			}
			change := func(p *bookdocx.ReaderParagraph) {
				if p.SourceSlot == "master/book1/en/v1/"+drift {
					p.Runs[0].Text += " changed"
				}
			}
			for _, node := range doc.Nodes {
				if node.Paragraph != nil {
					change(node.Paragraph)
				}
				if table := node.Table; table != nil {
					for ri := range table.Rows {
						for ci := range table.Rows[ri].Cells {
							for pi := range table.Rows[ri].Cells[ci] {
								change(&table.Rows[ri].Cells[ci][pi])
							}
						}
					}
				}
			}
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			var probe bookdocx.ReaderDocument
			if err := json.Unmarshal(data, &probe); err != nil {
				t.Fatal(err)
			}
			if err := prepareParentBook1Prose(&probe); err == nil || !strings.Contains(err.Error(), "parent Book 1 prose") {
				t.Fatalf("target prose guard did not reject %s: %v", drift, err)
			}
			var output bytes.Buffer
			want := "parent Book 1 prose"
			if drift == "hash" {
				want = "reader Book 1 source master does not match"
			} else if drift == "version" {
				want = "reader Book 1 source version is unavailable"
			}
			err = RenderReaderHTML(&output, doc, options)
			if err == nil || !strings.Contains(err.Error(), want) || output.Len() != 0 {
				t.Fatalf("drift did not reject atomically: %v", err)
			}
		})
	}
}

func sortedBook1ProseKeys() []string {
	keys := []string{}
	for key := range parentBook1MasterText {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestParentBook1ProseLeavesUnmatchedContent(t *testing.T) {
	for _, book := range []int{1, 2} {
		for _, language := range []string{"en", "bn"} {
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: book, Language: language, Version: "v1", TemplateSHA256: parentBook1MasterSHA}, Nodes: []bookdocx.ReaderNode{
				{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "unrelated-slot", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: parentBook1MasterText["p71"].Source}}}}},
				{Module: &bookdocx.ReaderModule{Code: "B1-61", Content: bookdocx.Module{Gap: "Recorded unresolved clinical warning.", Blocks: []bookdocx.Block{{Source: "fixed-source", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: parentBook1MasterText["p71"].Source}}}}}}}},
			}}
			before, _ := json.Marshal(doc)
			if err := prepareParentBook1Prose(&doc); err != nil {
				t.Fatal(err)
			}
			after, _ := json.Marshal(doc)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("unmatched or protected content changed")
			}
		}
	}
}
