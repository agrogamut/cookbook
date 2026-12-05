package bookdocx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const testBirthAbsence = "No birth or medical history was recorded in this profile."
const testServingAbsence = "No eligible recipe serving or texture was selected for this child."

func testGeneratedNotice(t *testing.T, owner NoticeOwner, text string) []Block {
	t.Helper()
	id, date, found := GeneratedNoticeID(owner.Module, "", text)
	if !found {
		t.Fatal("canonical test notice missing")
	}
	owner.Date = date
	blocks, err := NewGeneratedNotice(id, owner)
	if err != nil {
		t.Fatal(err)
	}
	return blocks
}

func TestGeneratedOmissionRetainsRawContentAndWriting(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, book := range []int{1, 2} {
			t.Run(fmt.Sprintf("book%d/%s", book, language), func(t *testing.T) {
				req := request(t, book, language)
				code := fmt.Sprintf("B%d-05", book)
				reason := testBirthAbsence
				if book == 2 {
					reason = testServingAbsence
				}
				absent := testGeneratedNotice(t, NoticeOwner{Module: code}, reason)[0]
				req.Modules[code] = Module{Blocks: []Block{absent,
					{Paragraph: &Paragraph{Runs: []Run{{Text: "SYNTHETIC CAUTION <0.005 & VALUE>"}}}},
					{Table: &Table{KeyValue: true, Rows: [][]string{{"ZERO", "0"}, {"DECIMAL", " 0.005 g "}}}},
					{Table: &Table{Header: true, Writable: true, Rows: [][]string{{"Date", "Observation"}, {"", ""}}}},
				}}
				before, _ := json.Marshal(req)
				doc, err := ReadContent(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				xml := parts(t, doc.DOCX)["word/document.xml"]
				for _, value := range []string{"SYNTHETIC CAUTION", "0.005", "ZERO", "DECIMAL", "Observation", "w:trHeight"} {
					if !bytes.Contains(xml, []byte(value)) {
						t.Fatalf("DOCX lost %q", value)
					}
				}
				if bytes.Contains(xml, []byte(reason)) || !bytes.Contains(before, []byte(reason)) || bytes.Contains(xml, []byte("<0.005 & VALUE>")) {
					t.Fatal("display omission lost raw text or escaping")
				}
				found := false
				for _, node := range doc.Nodes {
					if node.Module != nil && node.Module.Code == code {
						found = node.Module.Content.Blocks[0].DisplayOmitted() && !node.Module.Content.DisplaySuppressed()
					}
				}
				after, _ := json.Marshal(req)
				if !found || !bytes.Equal(before, after) {
					t.Fatal("reader copy lost omission identity or changed input")
				}
			})
		}
	}
}

func TestGeneratedOmissionRejectsChangedIdentity(t *testing.T) {
	for _, mutation := range []string{"module", "text", "source", "role", "table"} {
		t.Run(mutation, func(t *testing.T) {
			req := request(t, 1, "en")
			block := testGeneratedNotice(t, NoticeOwner{Module: "B1-05"}, testBirthAbsence)[0]
			code := "B1-05"
			switch mutation {
			case "module":
				code = "B1-06"
			case "text":
				block.Paragraph.Runs[0].Text = "SYNTHETIC WARNING"
			case "source":
				block.Source = "unknown-source"
			case "role":
				block.Role = "note-body"
			case "table":
				block.Paragraph = nil
				block.Table = &Table{Rows: [][]string{{"Keep", "0"}}}
			}
			req.Modules[code] = Module{Blocks: []Block{block}}
			if _, err := Fill(context.Background(), req); err == nil {
				t.Fatal("modified omission identity accepted")
			}
		})
	}
}

func TestSerializedInputCannotAuthorizeOmission(t *testing.T) {
	var block Block
	if err := json.Unmarshal([]byte(`{"Paragraph":{"Runs":[{"Text":"SYNTHETIC WARNING"}]},"OmitDisplay":true,"displayOmission":{"module":"B1-05"}}`), &block); err != nil {
		t.Fatal(err)
	}
	req := request(t, 1, "en")
	req.Modules["B1-05"] = Module{Blocks: []Block{block}}
	doc, err := Fill(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if block.DisplayOmitted() || !strings.Contains(string(parts(t, doc.DOCX)["word/document.xml"]), "SYNTHETIC WARNING") {
		t.Fatal("serialized metadata hid content")
	}
}

func TestOmittedOnlyModuleKeepsUnknownGap(t *testing.T) {
	req := request(t, 1, "en")
	req.Modules["B1-05"] = Module{Blocks: testGeneratedNotice(t, NoticeOwner{Module: "B1-05"}, testBirthAbsence)}
	doc, err := ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-05" {
			found = node.Module.Content.DisplaySuppressed() && len(node.Module.Content.Blocks) == 1 && node.Module.Content.Blocks[0].Paragraph.Runs[0].Text == testBirthAbsence
		}
	}
	if !found {
		t.Fatal("returned audit lost the raw omitted-only module")
	}
	found = false
	for _, omission := range doc.Omissions {
		if omission.Module == "B1-05" && omission.Reason == testBirthAbsence {
			found = true
		}
	}
	if !found || bytes.Contains(parts(t, doc.DOCX)["word/document.xml"], []byte(testBirthAbsence)) {
		t.Fatal("returned omission record or display suppression changed")
	}
	if !strings.Contains(readerWords(doc), "SOURCE GAP B1-06") {
		t.Fatal("unknown source gap was suppressed")
	}
}

func TestSuppressedValidationDestinationRetainsRawIdentity(t *testing.T) {
	req := request(t, 1, "en")
	req.Modules["B1-49"] = Module{Suppressed: true, RetainForValidation: true, Gap: "SYNTHETIC RAW GAP"}
	doc, err := ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(parts(t, doc.DOCX)["word/document.xml"], []byte("SYNTHETIC RAW GAP")) {
		t.Fatal("validation-only destination printed")
	}
	found := 0
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			found++
			if node.Module.Content.Gap != "SYNTHETIC RAW GAP" || !node.Module.Content.DisplaySuppressed() || len(node.Module.Title) == 0 {
				t.Fatal("validation destination lost its raw identity")
			}
		}
	}
	if found != 1 {
		t.Fatalf("validation destinations: got %d, want 1", found)
	}
}

func TestGeneratedNoticeConstructorRejectsArbitraryContent(t *testing.T) {
	for _, id := range []string{"SYNTHETIC WARNING", testBirthAbsence + " Do not feed.", "notice-unknown"} {
		if _, err := NewGeneratedNotice(id, NoticeOwner{Module: "B1-05"}); err == nil {
			t.Fatal("public constructor accepted arbitrary content")
		}
	}
	if _, _, ok := GeneratedNoticeID("B1-05", "", testBirthAbsence+" Do not feed."); ok {
		t.Fatal("mixed warning matched a canonical absence")
	}
	id, _, ok := GeneratedNoticeID("B1-05", "", testBirthAbsence)
	if !ok {
		t.Fatal("canonical birth notice missing")
	}
	for _, owner := range []NoticeOwner{{Module: "B1-06"}, {Module: "B1-05", EntryID: "forged-entry"}, {Module: "B1-05", SourceKey: "forged-source"}, {Module: "B1-05", Date: "2026-12-02"}} {
		if _, err := NewGeneratedNotice(id, owner); err == nil {
			t.Fatal("canonical ID accepted an unrelated owner")
		}
	}
	block := testGeneratedNotice(t, NoticeOwner{Module: "B1-05"}, testBirthAbsence)[0]
	block.Paragraph.Runs[0].Text += " Do not feed."
	if _, err := WithGeneratedNoticeRole(block, ""); err == nil {
		t.Fatal("role operation authorized changed prose")
	}
}

func TestGeneratedNoticeBindsEntryAndScope(t *testing.T) {
	const text = "Verified recipe nutrition is unavailable. Source estimates have no validated ingredient equivalence and are not presented as verified nutrition."
	owner := NoticeOwner{Module: "B2-09", EntryID: "SYNTHETIC-RECIPE", SourceKey: "synthetic-source-revision"}
	for _, change := range []string{"none", "entry", "source-key", "module", "scope-missing", "scope-changed", "scope-source", "notice-changed", "scope-json-copy"} {
		t.Run(change, func(t *testing.T) {
			req := request(t, 2, "en")
			blocks := testGeneratedNotice(t, owner, text)
			entry := Entry{ID: owner.EntryID, SourceKey: owner.SourceKey, Blocks: blocks}
			code := owner.Module
			switch change {
			case "entry":
				entry.ID = "ANOTHER-RECIPE"
			case "source-key":
				entry.SourceKey = "another-revision"
			case "module":
				code = "B2-10"
			case "scope-missing":
				entry.Blocks = blocks[:1]
			case "scope-changed":
				blocks[1].Paragraph.Runs[0].Text = "Changed caution."
			case "scope-source":
				blocks[1].Source = "another-source"
			case "notice-changed":
				blocks[0].Paragraph.Runs[0].Text += " Recorded warning."
			case "scope-json-copy":
				data, _ := json.Marshal(blocks[1])
				blocks[1] = Block{}
				if err := json.Unmarshal(data, &blocks[1]); err != nil {
					t.Fatal(err)
				}
			}
			req.Modules[code] = Module{Entries: []Entry{entry}}
			doc, err := ReadContent(context.Background(), req)
			if change != "none" {
				if err == nil {
					t.Fatal("changed occurrence or scope accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			xml := parts(t, doc.DOCX)["word/document.xml"]
			if bytes.Contains(xml, []byte("Verified recipe nutrition is unavailable.")) || !bytes.Contains(xml, []byte("Source estimates have no validated ingredient equivalence")) {
				t.Fatal("mixed notice lost its visible scope")
			}
			found := false
			for _, omission := range doc.Omissions {
				if omission.Module == code && omission.Reason == text && omission.EntryID == owner.EntryID && omission.SourceKey == owner.SourceKey {
					found = true
				}
			}
			if !found {
				t.Fatal("returned audit lost the exact entry notice")
			}
		})
	}
}

func TestGeneratedNoticeSerializationCannotRestoreAuthority(t *testing.T) {
	req := request(t, 1, "en")
	req.Modules["B1-05"] = Module{Blocks: testGeneratedNotice(t, NoticeOwner{Module: "B1-05"}, testBirthAbsence)}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var copied Request
	if err := json.Unmarshal(encoded, &copied); err != nil {
		t.Fatal(err)
	}
	doc, err := Fill(context.Background(), copied)
	if err != nil {
		t.Fatal(err)
	}
	if copied.Modules["B1-05"].Blocks[0].ProtectedNotice() || !bytes.Contains(parts(t, doc.DOCX)["word/document.xml"], []byte(testBirthAbsence)) {
		t.Fatal("JSON roundtrip restored omission authority")
	}
	if err := CopyModuleDisplayOmissions("B1-05", req.Modules["B1-05"], copied.Modules["B1-05"]); err != nil {
		t.Fatal(err)
	}
	doc, err = Fill(context.Background(), copied)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(parts(t, doc.DOCX)["word/document.xml"], []byte(testBirthAbsence)) {
		t.Fatal("trusted exact copy lost its authority")
	}
}
