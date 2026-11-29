package book

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func recordedParentBooks() (Book1, Book2) {
	child := ChildSummary{DisplayName: "Mira Sen-Roy", DateOfBirth: "2025-01-02", Sex: "Female", Language: "Bengali"}
	credits := []CreditRow{{Name: "Dr. Sen & Roy", Role: "Consulting clinician"}}
	b1 := Book1{Metadata: Metadata{Language: "en"}, Child: child, SignoffCredits: credits, Sections: []Section{
		{BlockID: "B1-001", TemplateID: "B1-PROFILE-01", Title: "Child profile", Rows: []Row{{Label: "Recorded observation", Note: "No diagnosis; suspected, not confirmed."}}},
		{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Title: "Growth record", Growth: []GrowthRow{{MeasuredOn: "2026-01-02", WeightKg: "12.50 kg", ZScores: "Weight -2.1", Interpretation: "No diagnosis. Recorded note: 0.3 mg.", MeasuredBy: "Dr. Ray"}}},
	}}
	b2 := Book2{Metadata: Metadata{Language: "en"}, Child: child, SignoffCredits: append([]CreditRow(nil), credits...)}
	return b1, b2
}

func recordedParentDocument(number int, b1 Book1, b2 Book2) bookdocx.ReaderDocument {
	child, credits, metadata := b1.Child, b1.SignoffCredits, b1.Metadata
	code := "B1-01"
	if number == 2 {
		child, credits, metadata, code = b2.Child, b2.SignoffCredits, b2.Metadata, "B2-01"
	}
	blocks := []bookdocx.Block{nativeTable([]string{"Name", child.DisplayName})}
	blocks = append(blocks, nativeSignoff(child, metadata, credits)...)
	if number == 1 {
		for _, section := range b1.Sections {
			blocks = append(blocks, nativeSectionRows(section)...)
		}
	}
	return bookdocx.ReaderDocument{Document: bookdocx.Document{Book: number, Language: "en"}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: blocks}}}}}
}

func TestParentRecordedNamesRolesAndNotesStayExact(t *testing.T) {
	b1, b2 := recordedParentBooks()
	for _, number := range []int{1, 2} {
		options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
		before, _ := json.Marshal(options)
		doc := recordedParentDocument(number, b1, b2)
		var native, legacy bytes.Buffer
		if err := RenderReaderHTML(&native, doc, options); err != nil {
			t.Fatal(err)
		}
		kind, metadata, model := Kind1, b1.Metadata, any(b1)
		if number == 2 {
			kind, metadata, model = Kind2, b2.Metadata, b2
		}
		if err := RenderHTMLWithBook1SourceContract(&legacy, kind, metadata, model, Book1SourceLegacyUnbound); err != nil {
			t.Fatal(err)
		}
		want := []string{b1.Child.DisplayName, b1.SignoffCredits[0].Name, b1.SignoffCredits[0].Role}
		if number == 1 {
			want = append(want, b1.Sections[0].Rows[0].Note, "12.50 kg", "Weight -2.1", b1.Sections[1].Growth[0].Interpretation, "Dr. Ray")
		}
		for _, output := range []string{native.String(), legacy.String()} {
			text := compactNodeText(parseParentHTML(t, output))
			for _, value := range want {
				if !strings.Contains(text, value) {
					t.Fatalf("lost recorded value %q in book%d", value, number)
				}
			}
		}
		after, _ := json.Marshal(options)
		if !bytes.Equal(before, after) {
			t.Fatal("recorded model changed")
		}
	}
}

func TestParentRecordedCodesRejectBeforeAliasReplacement(t *testing.T) {
	cases := []struct {
		name  string
		books int
		set   func(*Book1, *Book2)
	}{
		{"child name", 2, func(a *Book1, b *Book2) { a.Child.DisplayName, b.Child.DisplayName = "NT06", "NT06" }},
		{"staff name", 2, func(a *Book1, b *Book2) { a.SignoffCredits[0].Name, b.SignoffCredits[0].Name = "NT06", "NT06" }},
		{"staff role", 2, func(a *Book1, b *Book2) { a.SignoffCredits[0].Role, b.SignoffCredits[0].Role = "NT06", "NT06" }},
		{"profile note", 1, func(a *Book1, _ *Book2) { a.Sections[0].Rows[0].Note = "Recorded NT06; do not infer a diagnosis." }},
		{"growth note", 1, func(a *Book1, _ *Book2) { a.Sections[1].Growth[0].Interpretation = "NT06" }},
		{"measured by", 1, func(a *Book1, _ *Book2) { a.Sections[1].Growth[0].MeasuredBy = "NT06" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b1, b2 := recordedParentBooks()
			tc.set(&b1, &b2)
			for number := 1; number <= tc.books; number++ {
				options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
				doc := recordedParentDocument(number, b1, b2)
				before, _ := json.Marshal(doc)
				if _, err := PrepareParentReader(doc, options); err == nil || !strings.Contains(err.Error(), "recorded/") {
					t.Fatalf("projection rewrote a recorded value: %v", err)
				}
				var native, legacy bytes.Buffer
				if err := RenderReaderHTML(&native, doc, options); err == nil || !strings.Contains(err.Error(), "recorded/") || native.Len() != 0 {
					t.Fatalf("native accepted recorded code: %v", err)
				}
				kind, metadata, model := Kind1, b1.Metadata, any(b1)
				if number == 2 {
					kind, metadata, model = Kind2, b2.Metadata, b2
				}
				if err := RenderHTMLWithBook1SourceContract(&legacy, kind, metadata, model, Book1SourceLegacyUnbound); err == nil || !strings.Contains(err.Error(), "recorded/") || legacy.Len() != 0 {
					t.Fatalf("legacy accepted recorded code: %v", err)
				}
				after, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) {
					t.Fatal("rejected projection changed recorded content")
				}
			}
		})
	}
}

func TestParentRawRecordedCellsRejectButTypedLabelsResolve(t *testing.T) {
	b1, b2 := recordedParentBooks()
	doc := recordedParentDocument(1, b1, b2)
	module := doc.Nodes[0].Module
	module.Content.Blocks = []bookdocx.Block{nativeTable([]string{"Recorded field", "Recorded value", "Class"}, []string{"Dysphagia_Suspected", "Yes", "recorded"})}
	prepared, err := PrepareParentReader(doc, ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := prepared.Nodes[0].Module.Content.Blocks[0].Table.Rows[1]
	if strings.Join(row, "|") != "Suspected swallowing difficulty|Yes|recorded" {
		t.Fatalf("typed field/value boundary changed: %q", row)
	}
	for _, table := range []bookdocx.Block{
		nativeTable([]string{"Name", "NT06"}),
		nativeTable([]string{"Recorded field", "Recorded value", "Class"}, []string{"Dysphagia_Suspected", "NT06", "recorded"}),
		nativeTable([]string{"Recorded field", "Recorded value", "Class"}, []string{"Dysphagia_Suspected", "Yes", "NT06"}),
		nativeWritingTable([]string{"Clinician note", "Measured by"}, [][]string{{"NT06", "Dr. Ray"}}, 0),
		nativeWritingTable([]string{"Printed name", "Signature", "Date"}, [][]string{{"NT06", "", ""}}, 0),
	} {
		module.Content.Blocks = []bookdocx.Block{table}
		if _, err := PrepareParentReader(doc, ReaderOptions{}); err == nil || !strings.Contains(err.Error(), "/recorded/") {
			t.Fatalf("raw recorded cell accepted: %v", err)
		}
	}
}
