package book

import (
	"reflect"
	"testing"
)

func TestNativeIndexHeaderPreservesSourceRows(t *testing.T) {
	rows := [][]string{{"R-0007", "Synthetic title", "ingredient_master I-001", "0.005 g"}, {"R-0007", "Synthetic title", "Clinical_Tag", "SOURCE-NOTE"}}
	block := nativeIndexTable(rows)
	if !block.Table.Header {
		t.Fatal("index headings are not semantic headers")
	}
	if !reflect.DeepEqual(block.Table.Rows[1:], rows) || len(rows) != 2 {
		t.Fatal("source rows changed")
	}
	if !reflect.DeepEqual(block.Table.Rows[0], []string{"Original recipe ID", "Recipe", "Source field", "Source value"}) {
		t.Fatal("source labels changed")
	}
}
