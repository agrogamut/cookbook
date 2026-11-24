package book

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

func TestFeedingCueSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_FEEDING_CUE_WORD_ZIP")
	if path == "" {
		t.Skip("set BOOK_FEEDING_CUE_WORD_ZIP to verify the supplied archive")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != feedingCueArchiveSHA {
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
	member := read(archive, "Book 1 Eng 18 Medical Categories.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != feedingCueWordSHA {
		t.Fatal("wrong supplied Word member")
	}
	var doc struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				Inner   string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(read(member, "word/document.xml"), &doc); err != nil {
		t.Fatal(err)
	}
	for _, expected := range feedingCueSource.Blocks {
		el := doc.Body.Elements[expected.D-1]
		decoder := xml.NewDecoder(strings.NewReader("<p>" + el.Inner + "</p>"))
		var text strings.Builder
		style, list := "", false
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			switch start.Name.Local {
			case "t":
				var value string
				if err := decoder.DecodeElement(&value, &start); err != nil {
					t.Fatal(err)
				}
				text.WriteString(value)
			case "br":
				text.WriteString("\n")
			case "tab":
				text.WriteString("\t")
			case "pStyle":
				for _, attr := range start.Attr {
					if attr.Name.Local == "val" {
						style = attr.Value
					}
				}
			case "numPr":
				list = true
			}
		}
		if el.XMLName.Local != "p" || text.String() != expected.Text || list != expected.List || style != expected.Style {
			t.Errorf("D%d differs from exact supplied source", expected.D)
		}
		var runs strings.Builder
		for _, run := range expected.Runs {
			runs.WriteString(run.Text)
		}
		if runs.String() != text.String() {
			t.Errorf("D%d rendered runs differ from exact supplied source", expected.D)
		}
	}
}
