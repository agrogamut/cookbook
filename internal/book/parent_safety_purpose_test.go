package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func TestParentSafetyAuthoringPurposeExactSource(t *testing.T) {
	data, err := os.ReadFile("../../data/provider/MadamGY_Book1_Content_Master_V1_1_DailyLife.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "9a7c5d3dd0acda9819ccdf1297c8dee18be97f920641c555f1430e9e36405740" {
		t.Fatal("source workbook changed")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheet := f.GetSheetList()[0]
	values := map[string]string{}
	for _, cell := range []string{"A22", "C22", "D22", "H22"} {
		values[cell], err = f.GetCellValue(sheet, cell)
		if err != nil {
			t.Fatal(err)
		}
	}
	s, set := pairReferenceFixture(t)
	section := Section{BlockID: values["A22"], Title: values["C22"], Subtitle: values["D22"], Purpose: values["H22"], Prose: []string{"Recorded safety content remains unchanged."}}
	set.Book1.Sections = append(set.Book1.Sections, section)
	options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}
	if !parentSafetyAuthoringPurpose(nativeText(section.Purpose), options, "B2-06") {
		t.Fatalf("exact source purpose not recognized on %s", sheet)
	}
	before, _ := json.Marshal(set)
	native := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	if !bytes.Contains(raw, []byte(section.Purpose)) {
		t.Fatal("raw purpose missing")
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, doc, options); err != nil {
		t.Fatal(err)
	}
	modules := compactHTMLNodes(t, out.String(), func(n *html.Node) bool { return compactAttr(n, "data-module") == "B2-06" })
	if len(modules) != 1 {
		t.Fatal("safety module missing")
	}
	text := compactNodeText(modules[0])
	if strings.Contains(text, section.Purpose) || !strings.Contains(text, section.Prose[0]) {
		t.Fatal("purpose survived or safety content lost")
	}
	after, _ := json.Marshal(set)
	afterDoc, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
		t.Fatal("source data changed")
	}
	for _, slot := range []string{"B1-07", "B2-08"} {
		if parentSafetyAuthoringPurpose(nativeText(section.Purpose), options, slot) {
			t.Fatal("unrelated module changed")
		}
	}
	block := nativeText(section.Purpose)
	block.Source = "protected-source"
	if parentSafetyAuthoringPurpose(block, options, "B2-06") || parentSafetyAuthoringPurpose(nativeText(section.Purpose+" changed"), options, "B2-06") || parentSafetyAuthoringPurpose(nativeText(section.Purpose), ReaderOptions{}, "B2-06") {
		t.Fatal("unmatched source omitted")
	}
}
