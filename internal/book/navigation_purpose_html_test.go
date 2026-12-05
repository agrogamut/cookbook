package book

import (
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestNavigationPurposeUsesFinalSpecializedHeading(t *testing.T) {
	prepared := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-07"}}}}
	nav := navigationDocument{Contents: []navigationContents{{RowSlot: "contents/row", Purpose: "Source title", PurposeSlots: []string{"B1-07.title"}}}}
	original := cloneNavigationDocument(nav)
	body := []byte(`<html><body><section id="B1-07"><h3>Retained record fields</h3><p>Recorded source text.</p></section></body></html>`)
	got, err := bindNativeNavigationPurposes(body, nav, prepared)
	if err != nil {
		t.Fatal(err)
	}
	if got.Contents[0].Purpose != "Retained record fields" || len(got.Contents[0].PurposeRenderedSlots) != 1 || !reflect.DeepEqual(nav, original) {
		t.Fatal("purpose was not bound to its final section heading")
	}
	if _, err := bindNativeNavigationPurposes([]byte(`<section id="B1-07"><p>Unrelated text.</p></section>`), nav, prepared); err == nil {
		t.Fatal("missing heading silently became a purpose")
	}
	if _, err := bindNativeNavigationPurposes([]byte(`<h3 id="B1-07.title">Moved heading</h3><section id="B1-07"><h3>Actual heading</h3></section>`), nav, prepared); err == nil {
		t.Fatal("a heading outside the source module became its purpose")
	}
}

func TestNavigationPurposeRejectsScopeNotPrinted(t *testing.T) {
	prepared := bookdocx.ReaderDocument{Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B1-19", Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText(navigationScopeSources["B1-19"])}}}}}}
	nav := navigationDocument{Contents: []navigationContents{{RowSlot: "contents/row", Purpose: navigationScopeSources["B1-19"], PurposeSlots: []string{"B1-19.output.blocks/0"}}}}
	body := `<section id="B1-19"><h3>Selected meals</h3><p>` + navigationScopeSources["B1-19"] + `</p></section>`
	if _, err := bindNativeNavigationPurposes([]byte(body), nav, prepared); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{strings.ReplaceAll(body, navigationScopeSources["B1-19"], "Changed source"), body + body, "<html></html>"} {
		if _, err := bindNativeNavigationPurposes([]byte(changed), nav, prepared); err == nil {
			t.Fatal("missing or ambiguous printed scope accepted")
		}
	}
}

func TestNavigationPurposeRequiresPrintedMasterCell(t *testing.T) {
	const slot = "master/book1/en/v1/t1/r2/c3"
	nav := navigationDocument{Contents: []navigationContents{{Purpose: "Exact purpose", PurposeSlots: []string{slot}}}}
	body := []byte(`<table><tr><td><p id="` + slot + `/p1">Exact purpose</p></td></tr></table>`)
	if _, err := bindNativeNavigationPurposes(body, nav, bookdocx.ReaderDocument{}); err != nil {
		t.Fatal(err)
	}
	if _, err := bindNativeNavigationPurposes([]byte(strings.ReplaceAll(string(body), "Exact purpose", "Changed purpose")), nav, bookdocx.ReaderDocument{}); err == nil {
		t.Fatal("changed printed master purpose accepted")
	}
}
