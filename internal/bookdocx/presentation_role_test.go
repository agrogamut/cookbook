package bookdocx

import "testing"

func TestPresentationRolesRejectMismatchedContent(t *testing.T) {
	p := &Paragraph{Runs: []Run{{Text: "Exact source"}}}
	signoff := &Table{Header: true, Writable: true, Rows: [][]string{{"Name", "Signature", "Date"}, {"", "", ""}}}
	stage := &Table{Rows: [][]string{{"Exact field", "Exact value"}}}
	for _, blocks := range [][]Block{
		{{Paragraph: p, Role: "writing-heading"}},
		{{Paragraph: p, Role: "writing-heading"}, {Table: stage, Role: "writing-table"}},
		{{Paragraph: p, Role: "writing-heading", Source: "fixed"}, {Table: signoff, Role: "writing-table"}},
		{{Paragraph: p, Role: "writing-heading"}, {Table: signoff, Role: "writing-table", Source: "fixed"}},
		{{Table: signoff, Role: "writing-table"}},
		{{Paragraph: p, Role: "provenance-heading"}},
		{{Paragraph: p, Role: "provenance-heading", Source: "fixed"}, {Paragraph: p}},
		{{Table: stage, Role: "provenance-heading"}, {Paragraph: p}},
		{{Paragraph: p, Role: "provenance-heading"}, {Paragraph: p, Source: "fixed"}},
		{{Paragraph: p, Role: "provenance-heading"}, {Paragraph: p, Role: "provenance-heading"}, {Paragraph: p}},
		{{Paragraph: p, Role: "provenance-heading"}, {Image: &Image{}}},
		{{Paragraph: p, Role: "intro-heading"}},
		{{Paragraph: p, Role: "intro-body"}},
		{{Paragraph: p, Role: "intro-heading", Source: "fixed"}, {Paragraph: p, Role: "intro-body"}},
		{{Paragraph: p, Role: "intro-heading"}, {Paragraph: p, Role: "intro-body", Source: "fixed"}},
		{{Paragraph: p, Role: "intro-heading"}, {Table: signoff, Role: "intro-body"}},
		{{Paragraph: p, Role: "domain-heading"}},
		{{Paragraph: p, Role: "domain-heading", Source: "fixed"}, {Table: &Table{Rows: [][]string{{"a", "b", "c", "d", "e"}}}, Role: "domain"}},
		{{Paragraph: p, Role: "domain-heading"}, {Table: &Table{Rows: [][]string{{"a", "b", "c", "d", "e"}}}, Role: "domain", Source: "fixed"}},
		{{Paragraph: p, Role: "unknown"}},
		{{Paragraph: p, Role: "recipe-section-49"}},
		{{Paragraph: p, Role: "recipe-section-44", Source: "supplied-source"}},
		{{Image: &Image{}, Role: "recipe-section-44"}},
		{{Paragraph: p, Role: "recipe-reason-heading"}},
		{{Paragraph: p, Role: "recipe-reason-heading", Source: "supplied-source"}, {Paragraph: p}},
		{{Paragraph: p, Role: "recipe-reason-heading"}, {Paragraph: p, Source: "supplied-source"}},
		{{Paragraph: p, Role: "recipe-reason-heading"}, {Table: signoff}},
		{{Paragraph: p, Role: "stage-heading"}},
		{{Table: stage, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: stage}},
		{{Paragraph: p}, {Table: stage, Role: "stage-table"}},
		{{Paragraph: p, Source: "supplied-source", Role: "stage-heading"}, {Table: stage, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: stage, Source: "supplied-source", Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Paragraph: p, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: signoff, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: &Table{Rows: [][]string{{"Only one"}}}, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: &Table{Header: true, Rows: stage.Rows}, Role: "stage-table"}},
		{{Paragraph: p, Role: "stage-heading"}, {Table: &Table{Writable: true, Rows: stage.Rows}, Role: "stage-table"}},
		{{Paragraph: p, Role: "domain"}},
		{{Table: &Table{Rows: [][]string{{"one"}}}, Role: "safety-record"}},
		{{Paragraph: p, Role: "warning-heading"}},
		{{Paragraph: p, Role: "warning-body"}},
		{{Paragraph: p, Role: "warning-heading"}, {Paragraph: p, Role: "note-body"}},
		{{Paragraph: p, Role: "tracker-warning-heading"}},
		{{Paragraph: p, Role: "tracker-warning-body"}},
		{{Paragraph: p, Role: "tracker-warning-heading"}, {Paragraph: p, Role: "warning-body"}},
		{{Paragraph: p, Role: "signoff-heading"}},
		{{Table: signoff, Role: "signoff-table"}},
		{{Paragraph: p, Role: "signoff-heading"}, {Table: signoff}},
		{{Paragraph: p}, {Table: signoff, Role: "signoff-table"}},
		{{Paragraph: p, Role: "signoff-heading"}, {Paragraph: p, Role: "signoff-table"}},
		{{Paragraph: p, Role: "signoff-heading"}, {Table: &Table{Rows: signoff.Rows}, Role: "signoff-table"}},
		{{Paragraph: p, Role: "signoff-heading"}, {Table: &Table{Header: true, Writable: true, Rows: [][]string{{"Name", "Date"}, {"", ""}}}, Role: "signoff-table"}},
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
	var b budget
	if err := b.validateBlocks([]Block{{Paragraph: p, Role: "writing-heading"}, {Table: signoff, Role: "writing-table"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.validateBlocks([]Block{{Paragraph: p, Role: "intro-heading"}, {Paragraph: p, Role: "intro-body"}, {Paragraph: p, Role: "intro-body"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.validateBlocks([]Block{{Paragraph: p, Role: "stage-heading"}, {Table: stage, Role: "stage-table"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.validateBlocks([]Block{{Paragraph: p, Role: "signoff-heading"}, {Table: signoff, Role: "signoff-table"}}); err != nil {
		t.Fatal(err)
	}
}

func TestWritingColumnWidthsGuardAndCopy(t *testing.T) {
	for _, widths := range [][]int{{30, 30}, {30, 30, 30}, {0, 50, 50}, {-1, 50, 51}, {101, 1, 1}} {
		var b budget
		if err := b.validateBlocks([]Block{{Table: &Table{Header: true, Writable: true, Widths: widths, Rows: [][]string{{"a", "b", "c"}, {"", "", ""}}}}}); err == nil {
			t.Fatalf("invalid widths accepted: %v", widths)
		}
	}
	for _, source := range []string{"", "fixed"} {
		m := Module{Blocks: []Block{{Source: source, Table: &Table{Header: true, Writable: true, Widths: []int{20, 50, 30}, Rows: [][]string{{"a", "b", "c"}, {"", "", ""}}}}}}
		var b budget
		err := b.validateBlocks(m.Blocks)
		if source != "" {
			if err == nil {
				t.Fatal("source-tagged widths accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		copied := copyModule(m)
		if copied.Blocks[0].Table.Widths[1] != 50 {
			t.Fatal("width lost in reader copy")
		}
		copied.Blocks[0].Table.Widths[1] = 40
		if m.Blocks[0].Table.Widths[1] != 50 {
			t.Fatal("reader aliases source widths")
		}
	}
}
