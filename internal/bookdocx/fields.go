package bookdocx

import "strings"

// DisplayRows omits absent field values without changing the recorded source or forms.
func (t Table) DisplayRows() [][]string {
	if !t.KeyValue || t.Writable {
		return t.Rows
	}
	var rows [][]string
	for _, index := range t.DisplayRowIndices() {
		rows = append(rows, t.Rows[index])
	}
	return rows
}

// Source row indices also own recipe references after absent fields are hidden.
func (t Table) DisplayRowIndices() []int {
	var indices []int
	for i, row := range t.Rows {
		if !t.KeyValue || t.Writable || i == 0 && t.Header || len(row) != 2 || strings.TrimSpace(row[1]) != "" || len(t.RecipeOccurrences[i]) != 0 {
			indices = append(indices, i)
		}
	}
	if t.KeyValue && !t.Writable && t.Header && len(indices) == 1 {
		return nil
	}
	return indices
}
