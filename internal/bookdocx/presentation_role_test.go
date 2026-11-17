package bookdocx

import "testing"

func TestPresentationRolesRejectMismatchedContent(t *testing.T) {
	p := &Paragraph{Runs: []Run{{Text: "Exact source"}}}
	for _, blocks := range [][]Block{
		{{Paragraph: p, Role: "unknown"}},
		{{Paragraph: p, Role: "domain"}},
		{{Table: &Table{Rows: [][]string{{"one"}}}, Role: "safety-record"}},
		{{Paragraph: p, Role: "warning-heading"}},
		{{Paragraph: p, Role: "warning-body"}},
		{{Paragraph: p, Role: "warning-heading"}, {Paragraph: p, Role: "note-body"}},
		{{Paragraph: p, Role: "tracker-warning-heading"}},
		{{Paragraph: p, Role: "tracker-warning-body"}},
		{{Paragraph: p, Role: "tracker-warning-heading"}, {Paragraph: p, Role: "warning-body"}},
	} {
		var b budget
		if err := b.validateBlocks(blocks); err == nil {
			t.Fatalf("invalid presentation role accepted: %+v", blocks)
		}
	}
	for _, kind := range []string{"note", "warning", "tracker-warning"} {
		var b budget
		if err := b.validateBlocks([]Block{{Paragraph: p, Role: kind + "-heading"}, {Paragraph: p, Role: kind + "-body"}}); err != nil {
			t.Fatal(err)
		}
	}
}
