package book

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type feedingFormsWordNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr             `xml:",any,attr"`
	Text     string                 `xml:",chardata"`
	Children []feedingFormsWordNode `xml:",any"`
}

func (n feedingFormsWordNode) child(name string) feedingFormsWordNode {
	for _, c := range n.Children {
		if c.XMLName.Local == name {
			return c
		}
	}
	return feedingFormsWordNode{}
}

func (n feedingFormsWordNode) text() string {
	switch n.XMLName.Local {
	case "t":
		return n.Text
	case "br":
		return "\n"
	case "tab":
		return "\t"
	}
	var text strings.Builder
	for _, c := range n.Children {
		text.WriteString(c.text())
	}
	return text.String()
}

func TestFeedingFormsSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_FEEDING_FORMS_WORD_ZIP")
	if path == "" {
		t.Skip("set BOOK_FEEDING_FORMS_WORD_ZIP to verify the supplied archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != fixedMealtimeArchiveSHA {
		t.Fatal("wrong supplied archive")
	}
	read := func(data []byte, name string) []byte {
		t.Helper()
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	member := read(archive, fixedMealtimeSource.Member)
	if fmt.Sprintf("%x", sha256.Sum256(member)) != fixedMealtimeWordSHA {
		t.Fatal("wrong supplied Word member")
	}
	var document feedingFormsWordNode
	if err := xml.Unmarshal(read(member, "word/document.xml"), &document); err != nil {
		t.Fatal(err)
	}
	tables := 0
	for i, el := range document.child("body").Children {
		if el.XMLName.Local == "tbl" {
			tables++
		}
		d := i + 1
		if d < 421 || d > 532 {
			continue
		}
		want := fixedMealtimeSource.Blocks[d-421]
		if want.D != d || want.Kind != el.XMLName.Local {
			t.Fatalf("D%d position or element kind changed", d)
		}
		if el.XMLName.Local == "tbl" {
			var rows [][]string
			for _, row := range el.Children {
				if row.XMLName.Local != "tr" {
					continue
				}
				var cells []string
				for _, cell := range row.Children {
					if cell.XMLName.Local != "tc" {
						continue
					}
					var paragraphs []string
					for _, p := range cell.Children {
						if p.XMLName.Local == "p" {
							paragraphs = append(paragraphs, p.text())
						}
					}
					cells = append(cells, strings.Join(paragraphs, "\n"))
				}
				rows = append(rows, cells)
			}
			if tables != want.T || !reflect.DeepEqual(rows, want.Rows) {
				t.Fatalf("D%d/T%d source cells changed", d, tables)
			}
			continue
		}
		var runs []bookdocx.Run
		for _, run := range el.Children {
			if run.XMLName.Local == "r" && run.text() != "" {
				runs = append(runs, bookdocx.Run{Text: run.text(), Bold: run.child("rPr").child("b").XMLName.Local != "", Italic: run.child("rPr").child("i").XMLName.Local != ""})
			}
		}
		style := ""
		for _, attr := range el.child("pPr").child("pStyle").Attrs {
			if attr.Name.Local == "val" {
				style = attr.Value
			}
		}
		list := el.child("pPr").child("numPr").XMLName.Local != ""
		if el.text() != want.Text || style != want.Style || list != want.List || (len(runs) != 0 || len(want.Runs) != 0) && !reflect.DeepEqual(runs, want.Runs) {
			t.Fatalf("D%d paragraph text, runs or structure changed", d)
		}
	}
}
