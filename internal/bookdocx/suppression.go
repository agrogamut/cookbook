package bookdocx

func suppressedRows(data []byte, m Manifest, req Request) ([]edit, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	tables := root.direct("document")[0].direct("body")[0].direct("tbl")
	children := root.direct("document")[0].direct("body")[0].children
	bound, suppressed := map[int]int{}, map[int]int{}
	for _, binding := range m.Bindings {
		bound[binding.Table]++
		if req.Modules[binding.Code].DisplaySuppressed() {
			suppressed[binding.Table]++
		}
	}
	var edits []edit
	whole := map[int]bool{}
	for table, count := range bound {
		if count == 0 || suppressed[table] != count {
			continue
		}
		whole[table] = true
		t := tables[table-1]
		start := t.start
		for i, child := range children {
			if child.start != t.start {
				continue
			}
			for j := i - 1; j >= 0 && children[j].is("p"); j-- {
				start = children[j].start
			}
			break
		}
		edits = append(edits, edit{start: start, end: t.end})
		// In these validated v1 masters, bound table 2 is contents part 1.
		if req.Version == "v1" && table > 1 {
			rows := tables[0].direct("tr")
			if table-1 < len(rows) {
				r := rows[table-1]
				edits = append(edits, edit{start: r.start, end: r.end})
			}
		}
	}
	for _, binding := range m.Bindings {
		if req.Modules[binding.Code].DisplaySuppressed() && !whole[binding.Table] {
			row := tables[binding.Table-1].direct("tr")[binding.Row-1]
			edits = append(edits, edit{start: row.start, end: row.end})
		}
	}
	if req.Book == 2 && req.Version == "v1" && recipeCollectionSuppressed(req) {
		paragraphs := []int{28, 54}
		if req.Language == "bn" || req.Language == "hi" {
			paragraphs = []int{30, 48}
		}
		ps := root.direct("document")[0].direct("body")[0].direct("p")
		for _, index := range paragraphs {
			p := ps[index-1]
			if !sourceSuppressed(p.start, p.end, edits) {
				edits = append(edits, edit{start: p.start, end: p.end})
			}
		}
		for _, rowIndex := range []int{2, 10} {
			cell := tables[0].direct("tr")[rowIndex-1].direct("tc")[2]
			for _, p := range cell.direct("p") {
				if !sourceSuppressed(p.start, p.end, edits) {
					edits = append(edits, edit{start: p.start, end: p.end, value: []byte("<w:p/>")})
				}
			}
		}
	}
	return edits, nil
}

var recipeCollectionModules = []string{"B2-09", "B2-10", "B2-11", "B2-12", "B2-13", "B2-14", "B2-15", "B2-50", "B2-51", "B2-52", "B2-53", "B2-54"}

func recipeCollectionSuppressed(req Request) bool {
	for _, code := range recipeCollectionModules {
		if !req.Modules[code].DisplaySuppressed() {
			return false
		}
	}
	return true
}

func sourceSuppressed(start, end int, edits []edit) bool {
	for _, e := range edits {
		if start >= e.start && end <= e.end {
			return true
		}
	}
	return false
}
