package bookdocx

import "testing"

func TestRecipeOccurrenceCopyAndBounds(t *testing.T) {
	ref := RecipeOccurrence{SourceKey: "source", RecipeID: "recipe", Number: 1}
	m := Module{Blocks: []Block{
		{Paragraph: &Paragraph{Runs: []Run{{Text: "Recipe"}}}, RecipeOccurrences: []RecipeOccurrence{ref}},
		{Table: &Table{Rows: [][]string{{"Recipe", "Value"}}, RecipeOccurrences: map[int][]RecipeOccurrence{0: {ref}}}},
	}}
	copy := copyModule(m)
	copy.Blocks[0].RecipeOccurrences[0].SourceKey = "changed"
	copy.Blocks[1].Table.RecipeOccurrences[0][0].Number = 2
	if m.Blocks[0].RecipeOccurrences[0] != ref || m.Blocks[1].Table.RecipeOccurrences[0][0] != ref {
		t.Fatal("source occurrence metadata was aliased")
	}
	if err := (&budget{}).validateBlocks(m.Blocks); err != nil {
		t.Fatal(err)
	}
	if err := (&budget{occurrences: MaxRuns}).validateBlocks(m.Blocks); err == nil {
		t.Fatal("occurrence count bypassed its bound")
	}
	m.Blocks[1].Table.RecipeOccurrences[2] = []RecipeOccurrence{ref}
	if err := (&budget{}).validateBlocks(m.Blocks); err == nil {
		t.Fatal("missing table row accepted an occurrence")
	}
}
