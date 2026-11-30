package book

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/xuri/excelize/v2"
)

func claimParagraphs(doc bookdocx.ReaderDocument) map[string]string {
	out := map[string]string{}
	add := func(p bookdocx.ReaderParagraph) {
		var text strings.Builder
		for _, run := range p.Runs {
			text.WriteString(run.Text)
		}
		out[p.SourceSlot] = text.String()
	}
	for _, node := range doc.Nodes {
		if node.Paragraph != nil {
			add(*node.Paragraph)
		}
		if node.Table != nil {
			for _, row := range node.Table.Rows {
				for _, cell := range row.Cells {
					for _, p := range cell {
						add(p)
					}
				}
			}
		}
	}
	return out
}

func TestParentClaimsOmitOnlyPinnedMasterSlots(t *testing.T) {
	var sources []parentClaimSource
	if err := json.Unmarshal(parentClaimsJSON, &sources); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, source := range sources {
		t.Run(fmt.Sprintf("%d/%s", source.Book, source.Language), func(t *testing.T) {
			doc, options := parentCurrentDocument(t, source.Book, source.Language, nil)
			if doc.TemplateSHA256 != source.SHA256 {
				t.Fatal("master hash differs")
			}
			original, _ := json.Marshal(doc)
			before := claimParagraphs(doc)
			for slot, text := range source.Slots {
				if before[slot] != text {
					t.Fatalf("source differs at %s: %q", slot, before[slot])
				}
				count++
			}
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			after := claimParagraphs(prepared)
			for slot, text := range before {
				if _, removed := source.Slots[slot]; removed {
					if _, found := after[slot]; found {
						t.Fatalf("claim still present: %s", slot)
					}
				} else if after[slot] != text {
					// Code projection is tested separately; compare this omission pass in isolation.
					var isolated bookdocx.ReaderDocument
					if err := json.Unmarshal(original, &isolated); err != nil {
						t.Fatal(err)
					}
					if err := prepareParentClaims(&isolated); err != nil {
						t.Fatal(err)
					}
					if claimParagraphs(isolated)[slot] != text {
						t.Fatalf("unrelated source changed: %s", slot)
					}
				}
			}
			unchanged, _ := json.Marshal(doc)
			if !bytes.Equal(original, unchanged) || !bytes.Equal(doc.DOCX, prepared.DOCX) {
				t.Fatal("source document changed")
			}
		})
	}
	if count != 34 {
		t.Fatalf("checked %d source claims", count)
	}
}

func TestParentClaimsRejectChangedSourceAndPreserveOtherSlots(t *testing.T) {
	doc := readerFixture(t, 1, "en")
	const claim = "Personalized from approved child-profile and master data"
	const slot = "master/book1/en/v1/p18"
	for _, altered := range []string{"hash", "text"} {
		copy := readerFixture(t, 1, "en")
		if altered == "hash" {
			copy.TemplateSHA256 = "changed"
		}
		if altered == "text" {
			for _, node := range copy.Nodes {
				if node.Paragraph != nil && node.Paragraph.SourceSlot == slot {
					node.Paragraph.Runs[0].Text += " changed"
				}
			}
		}
		data, err := json.Marshal(copy)
		if err != nil {
			t.Fatal(err)
		}
		var probe bookdocx.ReaderDocument
		if err := json.Unmarshal(data, &probe); err != nil {
			t.Fatal(err)
		}
		if err := prepareParentClaims(&probe); err == nil || !strings.Contains(err.Error(), "parent claim source changed") {
			t.Fatalf("claim guard accepted changed %s: %v", altered, err)
		}
		var out bytes.Buffer
		want := "parent claim source changed"
		if altered == "hash" {
			want = "parent Book 1 prose source identity changed"
		}
		options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, Book1SourceContract: Book1SourceLegacyUnbound}
		if err := RenderReaderHTML(&out, copy, options); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
			t.Fatalf("changed %s accepted: %v", altered, err)
		}
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "unrelated/source", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: claim}}}}})
	if err := prepareParentClaims(&doc); err != nil {
		t.Fatal(err)
	}
	if claimParagraphs(doc)["unrelated/source"] != claim {
		t.Fatal("same words removed outside pinned slot")
	}
}

func TestParentGeneratedClaimsAbsentAndWritingFieldsPreserved(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			b1, b2 := recordedParentBooks()
			b1.Metadata.Language, b2.Metadata.Language = language, language
			b1.Letter = letterPage(b1.Child.DisplayName)
			b1.Sections = append(b1.Sections, Section{BlockID: "B1-009", TemplateID: "B1-DEV-01", Title: "Milestones", Rows: []Row{{Label: "Motor", Reference: "Exact source skill; 6-8 months"}}})
			var native, legacy bytes.Buffer
			doc := readerFixture(t, number, language)
			for _, node := range doc.Nodes {
				if node.Module != nil && (node.Module.Code == "B1-63" || node.Module.Code == "B2-56") {
					node.Module.Content.Blocks = nativeSignoff(b1.Child, b1.Metadata, b1.SignoffCredits)
				}
			}
			options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
			if err := RenderReaderHTML(&native, doc, options); err != nil {
				t.Fatal(err)
			}
			kind, model, meta := Kind1, any(b1), b1.Metadata
			if number == 2 {
				kind, model, meta = Kind2, b2, b2.Metadata
			}
			if err := RenderHTMLWithBook1SourceContract(&legacy, kind, meta, model, Book1SourceLegacyUnbound); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{native.String(), legacy.String()} {
				text := readerVisibleText(t, output)
				for _, forbidden := range []string{"Prepared after consultation", "after a real consultation", "Every number and every table", "Agreed and recorded with the family", "from approved master", readerCatalog.Items["recipe_cover_summary"].Values[language].Text, readerCatalog.Items["recipe_imprint_summary"].Values[language].Text, "পরামর্শের পর প্রস্তুত করা হয়েছে।", "परामर्श के बाद तैयार की गई।"} {
					if strings.Contains(text, forbidden) {
						t.Fatalf("unsupported claim remains: %s", forbidden)
					}
				}
				if !strings.Contains(output, `<span class="write-line"></span>`) {
					t.Fatal("signature/writing fields lost")
				}
			}
			if number == 1 && !strings.Contains(readerVisibleText(t, legacy.String()), "Exact source skill; 6-8 months") {
				t.Fatal("milestone source changed")
			}
		}
	}
}

func TestParentFamilyGoalWritingFieldsRetainSource(t *testing.T) {
	data, err := os.ReadFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "9a7c5d3dd0acda9819ccdf1297c8dee18be97f920641c555f1430e9e36405740" {
		t.Fatal("family form source changed")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	code, _ := f.GetCellValue("Book 1 Content Master", "A6")
	fields, _ := f.GetCellValue("Book 1 Content Master", "L6")
	if code != "B1-002" || fields != "Parent priority; target date; notes" {
		t.Fatal("family form cells differ")
	}
	section := Section{BlockID: code, TemplateID: "B1-TRACKER-01", Title: "Consultation Summary", Trackers: trackerGrids(code, fields, BlockSources{}, 36)}
	if len(section.Trackers) != 1 || len(section.Trackers[0].Prefilled) != 0 {
		t.Fatal("family form was prefilled or removed")
	}
	for _, column := range section.Trackers[0].Columns {
		if !strings.Contains(fields, column) {
			t.Fatalf("invented form column %q", column)
		}
	}
	b1, b2 := recordedParentBooks()
	b1.Sections = []Section{section}
	doc := recordedParentDocument(1, b1, b2)
	doc.Nodes[0].Module.Code = "B1-62"
	doc.Nodes[0].Module.Content.Blocks = nativeSection(section)
	var native, legacy bytes.Buffer
	if err := RenderReaderHTML(&native, doc, ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTMLWithBook1SourceContract(&legacy, Kind1, b1.Metadata, b1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{native.String(), legacy.String()} {
		for _, column := range section.Trackers[0].Columns {
			if !strings.Contains(readerVisibleText(t, output), column) {
				t.Fatalf("lost family writing field %q", column)
			}
		}
		if !strings.Contains(output, `<span class="write-line"></span>`) {
			t.Fatal("blank family writing rows missing")
		}
		if strings.Contains(output, "Agreed and recorded with the family") {
			t.Fatal("agreement claim restored")
		}
	}
}
