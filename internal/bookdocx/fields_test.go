package bookdocx

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestFieldTableNativeValuesAndValidation(t *testing.T) {
	table := &Table{KeyValue: true, Header: true, Rows: [][]string{{"Field", "Value"}, {"Absent", " \n"}, {"Quantity", "0.005 g"}, {"Zero", "0"}}}
	blocks := []Block{{Table: table}}
	before, _ := json.Marshal(blocks)
	if err := (&budget{}).validateBlocks(blocks); err != nil {
		t.Fatal(err)
	}
	output := renderBlocks(blocks, "en", "", 9000, nil)
	for _, text := range []string{"Field", "Value", "Quantity", "0.005 g", "Zero", "<w:tblHeader/>"} {
		if !strings.Contains(output, text) {
			t.Fatalf("native table lost %s", text)
		}
	}
	if strings.Contains(output, "Absent") || strings.Count(output, "<w:tr>") != 3 {
		t.Fatal("native output printed an empty field")
	}
	after, _ := json.Marshal(blocks)
	if string(before) != string(after) {
		t.Fatal("native display mutated source")
	}
	for _, invalid := range []Table{
		{KeyValue: true, Writable: true, Rows: [][]string{{"Field", ""}}},
		{KeyValue: true, Rows: [][]string{{"A", "B", "C"}}},
		{KeyValue: true, Rows: [][]string{{"Field", ""}, {"Broken"}}},
	} {
		if err := (&budget{}).validateBlocks([]Block{{Table: &invalid}}); err == nil {
			t.Fatal("malformed field table passed validation")
		}
	}
	form := Table{Writable: true, Header: true, Rows: [][]string{{"Observation"}, {""}}}
	if len(form.DisplayRows()) != 2 {
		t.Fatal("writing form lost an intentional blank")
	}
}

func TestFieldTableReaderBoundary(t *testing.T) {
	req := request(t, 1, "en")
	req.Modules["B1-01"] = Module{Blocks: []Block{{Table: &Table{KeyValue: true, Rows: [][]string{{"Absent", ""}, {"Recorded", "0"}}}}}}
	doc, err := ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-01" {
			found = true
			table := node.Module.Content.Blocks[0].Table
			if !table.KeyValue || len(table.Rows) != 2 || len(table.DisplayRows()) != 1 {
				t.Fatal("reader boundary lost presentation metadata or raw source fields")
			}
		}
	}
	if !found {
		t.Fatal("recorded module absent")
	}
}
