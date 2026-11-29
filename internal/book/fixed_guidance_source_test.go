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
)

func TestFixedGuidanceSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_FIXED_GUIDANCE_ZIP")
	if path == "" {
		t.Skip("set BOOK_FIXED_GUIDANCE_ZIP to verify the supplied archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != fixedGuidanceArchiveSHA {
		t.Fatal("supplied archive changed")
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
	member := read(archive, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != fixedGuidanceWordSHA {
		t.Fatal("supplied Word member changed")
	}
	var doc struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				Inner   string `xml:",innerxml"`
				Rows    []struct {
					Cells []struct {
						Inner string `xml:",innerxml"`
					} `xml:"tc"`
				} `xml:"tr"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(read(member, "word/document.xml"), &doc); err != nil {
		t.Fatal(err)
	}
	plain := func(inner string) string {
		t.Helper()
		decoder := xml.NewDecoder(strings.NewReader("<root>" + inner + "</root>"))
		var out strings.Builder
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				return out.String()
			}
			if err != nil {
				t.Fatal(err)
			}
			if start, ok := token.(xml.StartElement); ok {
				switch start.Name.Local {
				case "t":
					var text string
					if err := decoder.DecodeElement(&text, &start); err != nil {
						t.Fatal(err)
					}
					out.WriteString(text)
				case "br":
					out.WriteByte('\n')
				case "tab":
					out.WriteByte('\t')
				}
			}
		}
	}
	table, checked := 0, 0
	for index, element := range doc.Body.Elements {
		if element.XMLName.Local == "tbl" {
			table++
		}
		expected, ok := fixedGuidanceSource[index+1]
		if !ok {
			continue
		}
		checked++
		if plain(element.Inner) != expected.Text {
			t.Errorf("D%d source paragraph changed", expected.D)
		}
		if expected.T == 0 {
			if element.XMLName.Local != "p" {
				t.Fatalf("D%d is not a paragraph", expected.D)
			}
			continue
		}
		var rows [][]string
		for _, row := range element.Rows {
			var cells []string
			for _, cell := range row.Cells {
				cells = append(cells, plain(cell.Inner))
			}
			rows = append(rows, cells)
		}
		if table != expected.T || !reflect.DeepEqual(rows, expected.Rows) {
			t.Errorf("D%d/T%d source table changed", expected.D, expected.T)
		}
	}
	if checked != len(fixedGuidanceSource) {
		t.Fatal("not every source locator was checked")
	}
	t.Logf("exact source archive=%s member=%s elements=%d", fixedGuidanceArchiveSHA, fixedGuidanceWordSHA, checked)
}
