package book

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestReaderMilestoneAgeRowContext(t *testing.T) {
	section := Section{TemplateID: "B1-DEV-01", Rows: []Row{
		{Label: "Gross motor", Reference: "First exact skill", Note: "2 months"},
		{Label: "Gross motor", Reference: "Second exact skill", Note: "4 months"},
		{Label: "Concern", Reference: "Exact source concern", Note: "Any age"},
	}}
	before, _ := json.Marshal(section)
	blocks := nativeSectionRows(section)
	if len(blocks) != 1 || blocks[0].Table == nil {
		t.Fatal("age context must stay within its own writing table")
	}
	for i, row := range section.Rows {
		got := blocks[0].Table.Rows[i+1]
		if len(got) != 5 || got[0] != row.Label+"\n"+row.Note || got[1] != row.Reference || got[2] != "" || got[3] != "" || got[4] != "" {
			t.Fatalf("source row %d detached or changed: %v", i, got)
		}
	}
	after, _ := json.Marshal(section)
	if !bytes.Equal(before, after) {
		t.Fatal("age presentation changed source rows")
	}
	section.BlockID, section.Title = "B1-011", "Milestones"
	book := Book1{Metadata: Metadata{Language: "en"}, Sections: []Section{section}}
	var legacy bytes.Buffer
	if err := RenderHTML(&legacy, Kind1, book.Metadata, book); err != nil {
		t.Fatal(err)
	}
	tables := compactHTMLNodes(t, legacy.String(), func(n *html.Node) bool { return n.Data == "table" })
	found := false
	for _, table := range tables {
		rows := compactRows(table)
		if len(rows) != 3 || len(rows[0]) != 5 || !strings.Contains(rows[0][1], "First exact skill") {
			continue
		}
		found = true
		for i, row := range section.Rows {
			if !strings.Contains(rows[i][0], row.Note) || rows[i][1] != row.Reference {
				t.Fatal("legacy age detached from source skill")
			}
		}
	}
	if !found {
		t.Fatal("legacy milestone source rows missing")
	}
}

func TestReaderMilestoneAgeContinuationNative(t *testing.T) {
	defer ShutdownBrowser()
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			section := Section{TemplateID: "B1-DEV-01"}
			for i := range 32 {
				age := "2 months"
				if i%2 != 0 {
					age = "Any age"
				}
				section.Rows = append(section.Rows, Row{Label: "Gross motor", Reference: fmt.Sprintf("SKILL-%02d exact skill content", i), Note: age})
			}
			section.Rows[15].Reference += " " + strings.Repeat("Exact long source detail. ", 120)
			blocks := nativeSectionRows(section)
			body := readerWritingTable(*blocks[0].Table)
			if strings.Count(body, `class="write-line"`) != 96 {
				t.Fatal("three writing cells per milestone changed")
			}
			for _, table := range compactHTMLNodes(t, body, func(n *html.Node) bool { return n.Data == "table" }) {
				for _, row := range compactRows(table) {
					if len(row) == 5 && (!strings.Contains(row[0], "Gross motor") || (!strings.Contains(row[0], "2 months") && !strings.Contains(row[0], "Any age"))) {
						t.Fatal("split table detached source age")
					}
				}
			}
			_, pages := readerNativePDF(t, language, body)
			if len(pages) < 3 {
				t.Fatal("long milestone table did not continue")
			}
			all := strings.Join(pages, " ")
			for i := range 32 {
				if strings.Count(all, fmt.Sprintf("SKILL-%02d", i)) != 1 {
					t.Fatal("skill lost or duplicated")
				}
			}
			for _, page := range pages {
				if strings.Contains(page, "SKILL-") || strings.Contains(page, "source detail.") {
					if !strings.Contains(page, "2 months") && !strings.Contains(page, "Any age") {
						t.Fatal("continued milestone page lost exact source age")
					}
				}
			}
		})
	}
}
