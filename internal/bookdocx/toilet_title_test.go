package bookdocx

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"strings"
	"testing"
)

func toiletTitleFixture(t *testing.T, bowel, urinary bool) Document {
	t.Helper()
	r := request(t, 1, "en")
	var rows [][]string
	rows = append(rows, []string{"Concern"})
	if bowel {
		rows = append(rows, []string{"Persistent constipation"})
	}
	if urinary {
		rows = append(rows, []string{"Return of bed-wetting"})
	}
	rows = append(rows, []string{"Main concern"}, []string{"Previous period of night-time dryness, if any"})
	r.Modules["B1-40"] = Module{Blocks: []Block{{Table: &Table{Rows: rows}}}}
	doc, err := Fill(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestToiletTitleOutputCopy(t *testing.T) {
	for _, tc := range []struct {
		name, want     string
		bowel, urinary bool
	}{
		{"constipation", "Constipation", true, false}, {"bedwetting", "Bed-wetting", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := toiletTitleFixture(t, tc.bowel, tc.urinary)
			before := append([]byte(nil), doc.DOCX...)
			out, err := projectToiletMedicalTitle(doc, tc.bowel, tc.urinary)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, doc.DOCX) || bytes.Equal(doc.DOCX, out.DOCX) || sha256.Sum256(out.DOCX) != out.digest {
				t.Fatal("copy or integrity changed")
			}
			original, projected := parts(t, doc.DOCX), parts(t, out.DOCX)
			if len(original) != len(projected) {
				t.Fatal("package members changed")
			}
			for name, data := range original {
				if name != "word/document.xml" && !bytes.Equal(data, projected[name]) {
					t.Fatalf("part %s changed", name)
				}
			}
			if !bytes.Equal(maskToiletTitle(t, original["word/document.xml"]), maskToiletTitle(t, projected["word/document.xml"])) {
				t.Fatal("document changed outside the title text")
			}
			rawBefore, rawAfter := rawToiletParts(t, doc.DOCX), rawToiletParts(t, out.DOCX)
			for name, part := range rawBefore {
				if name != "word/document.xml" && !bytes.Equal(part, rawAfter[name]) {
					t.Fatalf("compressed part %s changed", name)
				}
			}
			root, err := parseXML(projected["word/document.xml"])
			if err != nil {
				t.Fatal(err)
			}
			var got string
			root.walk(func(n *node) {
				if !n.is("tr") {
					return
				}
				c := n.direct("tc")
				if len(c) == 3 && c[0].words() == "B1-40" {
					got = c[1].words()
				}
			})
			if got != tc.want {
				t.Fatalf("heading %q, want %q", got, tc.want)
			}
			if _, err := projectToiletMedicalTitle(doc, !tc.bowel, !tc.urinary); err == nil {
				t.Fatal("opposite branch accepted")
			}
		})
	}
}

func maskToiletTitle(t *testing.T, data []byte) []byte {
	t.Helper()
	root, err := parseXML(data)
	if err != nil {
		t.Fatal(err)
	}
	var title *node
	root.walk(func(n *node) {
		if !n.is("tr") {
			return
		}
		cells := n.direct("tc")
		if len(cells) == 3 && cells[0].words() == "B1-40" {
			title = cells[1]
		}
	})
	if title == nil {
		t.Fatal("medical title not found")
	}
	var edits []edit
	title.walk(func(n *node) {
		if n.is("t") {
			edits = append(edits, edit{n.openEnd, n.closeStart, nil})
		}
	})
	result, err := splice(data, edits)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func rawToiletParts(t *testing.T, doc []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(doc), int64(len(doc)))
	if err != nil {
		t.Fatal(err)
	}
	result := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.OpenRaw()
		if err != nil {
			t.Fatal(err)
		}
		result[f.Name], err = io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestToiletTitleRejectsChangedSource(t *testing.T) {
	doc := toiletTitleFixture(t, true, false)
	data := parts(t, doc.DOCX)["word/document.xml"]
	if _, err := projectToiletTitleXML(data, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := projectToiletMedicalTitle(doc, false, false); err == nil {
		t.Fatal("empty topic accepted")
	}
	if _, err := projectToiletMedicalTitle(doc, true, true); err == nil {
		t.Fatal("two topics accepted for single-topic projection")
	}
	tampered := doc
	tampered.DOCX = append([]byte(nil), doc.DOCX...)
	tampered.DOCX[0] ^= 1
	if _, err := projectToiletMedicalTitle(tampered, true, false); err == nil {
		t.Fatal("changed document digest accepted")
	}
	root, err := parseXML(data)
	if err != nil {
		t.Fatal(err)
	}
	var row *node
	root.walk(func(n *node) {
		if !n.is("tr") {
			return
		}
		c := n.direct("tc")
		if len(c) == 3 && c[0].words() == "B1-40" {
			row = n
		}
	})
	if row == nil {
		t.Fatal("source row missing")
	}
	cells := row.direct("tc")
	var text *node
	cells[1].walk(func(n *node) {
		if text == nil && n.is("t") {
			text = n
		}
	})
	if text == nil {
		t.Fatal("source title missing")
	}
	changed, err := splice(data, []edit{{text.openEnd, text.closeStart, []byte("Unknown title")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectToiletTitleXML(changed, true, false); err == nil {
		t.Fatal("unknown title accepted")
	}
	changed, err = splice(data, []edit{{row.end, row.end, append([]byte(nil), data[row.start:row.end]...)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectToiletTitleXML(changed, true, false); err == nil {
		t.Fatal("duplicate title accepted")
	}
	changed, err = splice(data, []edit{{row.start, row.end, nil}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectToiletTitleXML(changed, true, false); err == nil {
		t.Fatal("missing title accepted")
	}
	if !strings.Contains(string(data), "Persistent constipation") {
		t.Fatal("positive control missing")
	}
}
