package book

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestGrowthProviderRevisionAndOwnership(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held-%t", held), func(t *testing.T) {
			_, _, set := observationFixture(t, held)
			section := set.Book1.Sections[0]
			section.Growth[0].Interpretation = "Fictional recorded note"
			set.Book1.Sections[0] = section
			blocks := nativeSection(section)
			sourceTable := -1
			for i, block := range blocks {
				if block.Table != nil && block.Table.Writable && len(block.Table.Rows) > 1 && len(block.Table.Rows[0]) == 7 && block.Table.Rows[0][0] == "Date" {
					if sourceTable >= 0 {
						t.Fatal("multiple source growth tables")
					}
					sourceTable = i
				}
			}
			if sourceTable < 0 {
				t.Fatal("source growth table missing")
			}
			before, err := json.Marshal(blocks)
			if err != nil {
				t.Fatal(err)
			}
			clone := func() []bookdocx.Block {
				t.Helper()
				var copied []bookdocx.Block
				if err := json.Unmarshal(before, &copied); err != nil {
					t.Fatal(err)
				}
				return copied
			}
			withoutWidths := clone()
			withoutWidths[sourceTable].Table.Widths = nil
			want := nativeContentHash(withoutWidths)
			if got := nativeSectionContentHash(section, blocks); got != want {
				t.Fatal("growth layout changed the provider content revision")
			}
			otherWidths := clone()
			otherWidths[sourceTable].Table.Widths = []int{20, 10, 10, 15, 15, 15, 15}
			if nativeSectionContentHash(section, otherWidths) != want {
				t.Fatal("growth width-only change altered the source revision")
			}
			changed := clone()
			changed[sourceTable].Table.Rows[1][5] += " changed"
			if nativeSectionContentHash(section, changed) == want {
				t.Fatal("recorded note change did not alter the source revision")
			}
			changed = clone()
			changed[sourceTable].Table.Rows[0][5] += " changed"
			if nativeSectionContentHash(section, changed) == want {
				t.Fatal("header change did not alter the source revision")
			}
			otherSection := section
			otherSection.BlockID = "B1-OTHER"
			if nativeSectionContentHash(otherSection, blocks) == nativeSectionContentHash(otherSection, withoutWidths) {
				t.Fatal("width metadata was normalized outside B1-003")
			}
			after, err := json.Marshal(blocks)
			if err != nil || string(before) != string(after) {
				t.Fatal("source revision changed the input blocks")
			}

			stored, _ := pairReferenceFixture(t)
			stored.LinkedSwallowingConcern = held
			native := NativeBindings(stored, set)
			for _, code := range []string{"B1-09", "B1-11", "B1-13"} {
				module := native.Books[0].Modules[code]
				found := 0
				for i, block := range module.Blocks {
					if block.Table == nil || len(block.Table.Rows) < 2 || len(block.Table.Rows[0]) != 7 || block.Table.Rows[0][0] != "Date" {
						continue
					}
					found++
					for _, column := range []int{0, 1, 5} {
						path := fmt.Sprintf("%s/Blocks/%d/Table/Rows/1/%d", nativeModulePath(1, code), i, column)
						field := fmt.Sprintf("B1-003/%d/Table/Rows/1/%d", sourceTable, column)
						wantOwner := nativeFallbackOwner{Source: "provider-section/B1-003", Field: field, Revision: want, EnglishSHA256: nativeHash(block.Table.Rows[1][column])}
						check := func() bool { return native.fallback.Bindings[path].Owner == wantOwner }
						binding := native.fallback.Bindings[path]
						if !check() {
							t.Errorf("incorrect growth owner at %s: %+v", path, binding.Owner)
						}
						forged := binding
						forged.Owner.Field = fmt.Sprintf("B1-003/%d/Table/Rows/1/%d", sourceTable, (column+1)%7)
						native.fallback.Bindings[path] = forged
						if check() {
							t.Errorf("neighbor field accepted at %s", path)
						}
						native.fallback.Bindings[path] = binding
					}
				}
				if found != 1 {
					t.Errorf("%s has %d growth tables, want 1", code, found)
				}
			}
			const offset = 2
			offsetNative := NativeSet{fallback: &nativeFallbackContext{Bindings: map[string]nativeFallbackBinding{}}}
			offsetNative.nativeOwnSection(9, section, blocks, offset)
			for _, column := range []int{0, 1, 5} {
				path := fmt.Sprintf("%s/Blocks/%d/Table/Rows/1/%d", nativeModulePath(1, "B1-09"), sourceTable+offset, column)
				wantField := fmt.Sprintf("B1-003/%d/Table/Rows/1/%d", sourceTable, column)
				owner := offsetNative.fallback.Bindings[path].Owner
				if owner.Source != "provider-section/B1-003" || owner.Field != wantField || owner.Revision != want || owner.EnglishSHA256 != nativeHash(blocks[sourceTable].Table.Rows[1][column]) {
					t.Errorf("offset growth owner incorrect at %s: %+v", path, owner)
				}
				if owner.Field == fmt.Sprintf("B1-003/%d/Table/Rows/1/%d", sourceTable+offset, column) {
					t.Errorf("destination index accepted as source field at %s", path)
				}
			}
		})
	}
}

func TestGrowthRevisionRetainsUnrelatedWidths(t *testing.T) {
	section := Section{BlockID: "B1-003"}
	blocks := []bookdocx.Block{nativeWritingTable([]string{"Date", "Other"}, [][]string{{"x", "y"}}, 0)}
	blocks[0].Table.Widths = []int{50, 50}
	before := nativeSectionContentHash(section, blocks)
	blocks[0].Table.Widths = []int{40, 60}
	if nativeSectionContentHash(section, blocks) == before {
		t.Fatal("unrelated B1-003 table widths were normalized")
	}
}
