package book

import (
	"archive/zip"
	"bytes"
	"context"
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

func growthLogRequest(t *testing.T) (bookdocx.Request, ReaderOptions) {
	t.Helper()
	s, set := responsiveFixture(t)
	set.Book2.SelectionRuns = []SelectionRun{syntheticCompletedEmptyRun()}
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	// This renders the real master with only the growth module populated.
	request := bookdocx.Request{Book: 1, Language: "en", Version: n.Books[0].Version, Modules: map[string]bookdocx.Module{"B1-13": {Blocks: growthLogBlocks()}}}
	for code := range n.Books[0].Modules {
		if code != "B1-13" {
			request.Modules[code] = bookdocx.Module{Gap: "Not recorded."}
		}
	}
	source, _ := growthLogParts(n.Books[0].Modules["B1-13"])
	if !reflect.DeepEqual(source, request.Modules["B1-13"].Blocks) {
		t.Fatal("production binding differs from fixed source")
	}
	return request, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en", PairedReferences: &pair}
}

func TestGrowthLogPreservesRecordsAndEmptyFields(t *testing.T) {
	s, set := responsiveFixture(t)
	set.Book1.Sections = []Section{{BlockID: "B1-003", TemplateID: "B1-GROWTH-01", Growth: []GrowthRow{{WeightKg: "source weight unchanged", Interpretation: "source observation unchanged"}}}}
	n := NativeBindings(s, set)
	source, provider := growthLogParts(n.Books[0].Modules["B1-13"])
	if !reflect.DeepEqual(source, growthLogBlocks()) {
		t.Fatal("fixed page changed with recorded data")
	}
	found := false
	for _, block := range provider {
		if block.Table != nil {
			for _, row := range block.Table.Rows {
				if len(row) == 7 && row[1] == "source weight unchanged" {
					found = row[0] == "" && row[2] == "" && row[3] == "" && row[4] == "" && row[5] == "source observation unchanged" && row[6] == ""
				}
			}
		}
	}
	if !found {
		t.Fatal("recorded provider row or missing personal fields changed")
	}
	if len(source) != 16 {
		t.Fatalf("source block count = %d", len(source))
	}
	for _, block := range source {
		if block.Table == nil {
			continue
		}
		for _, row := range block.Table.Rows[1:] {
			for _, value := range row[1:] {
				if value != "" {
					t.Fatal("a source writing cell was filled")
				}
			}
		}
	}
	for _, language := range []string{"bn", "hi"} {
		set.Book1.Metadata.Language, s.LanguageID = language, language
		n = NativeBindings(s, set)
		source, _ = growthLogParts(n.Books[0].Modules["B1-13"])
		if len(source) != 0 {
			t.Fatal("English source inserted into another language")
		}
	}
}

func TestGrowthLogRejectsChangedSource(t *testing.T) {
	for _, mutation := range []string{"text", "value", "missing", "identity", "role", "module", "book", "language", "picture"} {
		t.Run(mutation, func(t *testing.T) {
			request, opts := growthLogRequest(t)
			d, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			var good bytes.Buffer
			if err := RenderReaderHTML(&good, d, opts); err != nil {
				t.Fatal(err)
			}
			for _, node := range d.Nodes {
				if node.Module == nil || node.Module.Code != "B1-13" {
					continue
				}
				m := node.Module
				switch mutation {
				case "text":
					m.Content.Blocks[2].Paragraph.Runs[0].Text += " changed"
				case "value":
					m.Content.Blocks[3].Table.Rows[1][3] = "0"
				case "missing":
					m.Content.Blocks = m.Content.Blocks[1:]
				case "identity":
					m.Content.Blocks[2].Source += "changed"
				case "role":
					m.Content.Blocks[2].Role = "warning-body"
				case "module":
					m.Code = "B1-10"
				case "book":
					d.Book = 2
				case "language":
					d.Language = "bn"
				case "picture":
					m.Content.Blocks[2].Image = &bookdocx.Image{Alt: "unexpected picture"}
				}
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, d, opts); err == nil || out.Len() != 0 {
				t.Fatal("changed source reached output")
			}
		})
	}
}

func TestGrowthLogSuppliedWord(t *testing.T) {
	path := os.Getenv("BOOK_GROWTH_LOG_SOURCE_ARCHIVE")
	if path == "" {
		t.Skip("set BOOK_GROWTH_LOG_SOURCE_ARCHIVE to verify the original supplied archive")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487" {
		t.Fatal("supplied archive identity mismatch")
	}
	member := growthLogZipMember(t, raw, "Book 1 Eng- FIXED content for all.docx")
	if fmt.Sprintf("%x", sha256.Sum256(member)) != growthLogWordSHA {
		t.Fatal("supplied Word identity mismatch")
	}
	doc := growthLogZipMember(t, member, "word/document.xml")
	// Direct body positions, including empty paragraphs, are the source locators.
	var envelope struct {
		Body struct {
			Elements []struct {
				XMLName xml.Name
				XML     string `xml:",innerxml"`
			} `xml:",any"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(doc, &envelope); err != nil {
		t.Fatal(err)
	}
	for _, source := range growthLogSource {
		e := envelope.Body.Elements[source.D-1]
		if e.XMLName.Local != source.Kind || growthLogXMLText(t, e.XML) != source.Text {
			t.Fatalf("source D%d text differs from original Word", source.D)
		}
		if source.Kind != "tbl" {
			continue
		}
		var table struct {
			Rows []struct {
				Cells []struct {
					XML string `xml:",innerxml"`
				} `xml:"tc"`
			} `xml:"tr"`
		}
		if err := xml.Unmarshal([]byte("<tbl>"+e.XML+"</tbl>"), &table); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		for _, row := range table.Rows {
			var cells []string
			for _, cell := range row.Cells {
				cells = append(cells, growthLogXMLText(t, cell.XML))
			}
			rows = append(rows, cells)
		}
		if !reflect.DeepEqual(rows, source.Rows) {
			t.Fatalf("source D%d table differs from original Word", source.D)
		}
	}
}

func growthLogZipMember(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name == name {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			body, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			return body
		}
	}
	t.Fatalf("missing source member %s", name)
	return nil
}

func growthLogXMLText(t *testing.T, text string) string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader("<root>" + text + "</root>"))
	var out strings.Builder
	for {
		token, err := d.Token()
		if err == io.EOF {
			return out.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		if chars, ok := token.(xml.CharData); ok {
			out.Write(chars)
		}
	}
}
