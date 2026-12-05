package bookdocx

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/madamgy/recipie/internal/bookmasters"
)

type ReaderDocument struct {
	Document
	Nodes            []ReaderNode
	RecipeReferences []RecipeReference

	collectionPurpose *collectionPurposeProof
}

type ReaderNode struct {
	Paragraph *ReaderParagraph
	Table     *ReaderTable
	Module    *ReaderModule
}

type ReaderParagraph struct {
	Paragraph
	Style      string
	SourceSlot string
}

type ReaderTable struct {
	Rows []ReaderRow
	// ContextParagraphs identifies the preceding source heading/intro for a repeating header.
	ContextParagraphs int
}
type ReaderRow struct{ Cells [][]ReaderParagraph }

type ReaderModule struct {
	Code    string
	Title   []ReaderParagraph
	Content Module
}

// ReadContent preserves master body order while exposing filled cells independently of their grid.
func ReadContent(ctx context.Context, req Request) (ReaderDocument, error) {
	if err := validateRecipeReferences(req); err != nil {
		return ReaderDocument{}, err
	}
	doc, err := Fill(ctx, req)
	if err != nil {
		return ReaderDocument{}, err
	}
	master, _, err := bookmasters.Read(req.Book, req.Language, req.Version)
	if err != nil {
		return ReaderDocument{}, err
	}
	m, err := Bindings(req.Book, req.Language, req.Version)
	if err != nil {
		return ReaderDocument{}, err
	}
	z, err := zip.NewReader(bytes.NewReader(master), int64(len(master)))
	if err != nil {
		return ReaderDocument{}, err
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		return ReaderDocument{}, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxDOCXBytes+1))
	closeErr := f.Close()
	if readErr != nil {
		return ReaderDocument{}, readErr
	}
	if closeErr != nil {
		return ReaderDocument{}, closeErr
	}
	if len(data) > MaxDOCXBytes {
		return ReaderDocument{}, fmt.Errorf("reader master body exceeds size limit")
	}
	if _, err := locate(data, m); err != nil {
		return ReaderDocument{}, err
	}
	root, err := parseXML(data)
	if err != nil {
		return ReaderDocument{}, err
	}
	suppression, err := suppressedRows(data, m, req)
	if err != nil {
		return ReaderDocument{}, err
	}
	bound := make(map[[2]int]Binding, len(m.Bindings))
	for _, b := range m.Bindings {
		bound[[2]int{b.Table, b.Row}] = b
	}
	out := ReaderDocument{Document: doc, RecipeReferences: append([]RecipeReference(nil), req.RecipeReferences...)}
	tableIndex, paragraphIndex := 0, 0
	slotPrefix := fmt.Sprintf("master/book%d/%s/%s", req.Book, req.Language, req.Version)
	for _, n := range root.direct("document")[0].direct("body")[0].children {
		if err := ctx.Err(); err != nil {
			return ReaderDocument{}, err
		}
		switch {
		case n.is("p"):
			paragraphIndex++
			if sourceSuppressed(n.start, n.end, suppression) {
				continue
			}
			p := readerParagraph(n)
			p.SourceSlot = fmt.Sprintf("%s/p%d", slotPrefix, paragraphIndex)
			if len(p.Runs) > 0 {
				out.Nodes = append(out.Nodes, ReaderNode{Paragraph: &p})
			}
		case n.is("tbl"):
			tableIndex++
			if sourceSuppressed(n.start, n.end, suppression) {
				continue
			}
			activeModules, suppressedModules := 0, 0
			var pending ReaderTable
			flush := func() error {
				if len(pending.Rows) > 0 {
					t := pending
					t.ContextParagraphs, err = readerFixedContext(req, tableIndex, t, out.Nodes)
					if err != nil {
						return err
					}
					out.Nodes = append(out.Nodes, ReaderNode{Table: &t})
					pending = ReaderTable{}
				}
				return nil
			}
			for i, row := range n.direct("tr") {
				if sourceSuppressed(row.start, row.end, suppression) {
					continue
				}
				cells := row.direct("tc")
				if b, ok := bound[[2]int{tableIndex, i + 1}]; ok {
					if req.Modules[b.Code].DisplaySuppressed() {
						suppressedModules++
						continue
					}
					activeModules++
					if err := flush(); err != nil {
						return ReaderDocument{}, err
					}
					out.Nodes = append(out.Nodes, ReaderNode{Module: &ReaderModule{
						Code: b.Code, Title: readerCell(cells[1]), Content: copyModule(req.Modules[b.Code]),
					}})
					continue
				}
				r := ReaderRow{}
				for j, c := range cells {
					var paragraphs []ReaderParagraph
					for k, p := range c.direct("p") {
						if sourceSuppressed(p.start, p.end, suppression) {
							continue
						}
						paragraph := readerParagraph(p)
						paragraph.SourceSlot = fmt.Sprintf("%s/t%d/r%d/c%d/p%d", slotPrefix, tableIndex, i+1, j+1, k+1)
						paragraphs = append(paragraphs, paragraph)
					}
					r.Cells = append(r.Cells, paragraphs)
				}
				pending.Rows = append(pending.Rows, r)
			}
			if suppressedModules > 0 && activeModules == 0 && len(pending.Rows) == 1 && len(pending.Rows[0].Cells) == 3 {
				pending = ReaderTable{}
			}
			if err := flush(); err != nil {
				return ReaderDocument{}, err
			}
		}
	}
	// Display filtering must not remove raw notices before source validation.
	tables := root.direct("document")[0].direct("body")[0].direct("tbl")
	for _, binding := range m.Bindings {
		module := req.Modules[binding.Code]
		if !module.DisplaySuppressed() || module.Suppressed && !module.RetainForValidation {
			continue
		}
		cells := tables[binding.Table-1].direct("tr")[binding.Row-1].direct("tc")
		out.Nodes = append(out.Nodes, ReaderNode{Module: &ReaderModule{
			Code: binding.Code, Title: readerCell(cells[1]), Content: copyModule(module),
		}})
	}
	if req.Book == 2 && req.Version == "v1" && recipeCollectionSuppressed(req) {
		if err := out.bindCollectionPurpose(); err != nil {
			return ReaderDocument{}, err
		}
	}
	return out, nil
}

func readerFixedContext(req Request, tableIndex int, table ReaderTable, preceding []ReaderNode) (int, error) {
	count, columns := 0, 0
	// These semantic locations belong to the v1 masters whose complete hashes were validated above.
	if req.Version == "v1" {
		if tableIndex == 1 {
			count, columns = 1, 3
		} else if req.Book == 1 && tableIndex == 15 || req.Book == 2 && tableIndex == 11 {
			count, columns = 2, 2
		}
	}
	if count == 0 {
		return 0, nil
	}
	if len(table.Rows) < 2 || len(preceding) < count {
		return 0, fmt.Errorf("reader fixed table %d lacks source context or data", tableIndex)
	}
	for _, row := range table.Rows {
		if len(row.Cells) != columns {
			return 0, fmt.Errorf("reader fixed table %d has unexpected columns", tableIndex)
		}
	}
	context := preceding[len(preceding)-count:]
	for i, node := range context {
		if node.Paragraph == nil || len(node.Paragraph.Runs) == 0 || i == 0 && node.Paragraph.Style != "Heading1" {
			return 0, fmt.Errorf("reader fixed table %d has unexpected source context", tableIndex)
		}
	}
	return count, nil
}

func readerCell(n *node) []ReaderParagraph {
	var out []ReaderParagraph
	for _, p := range n.direct("p") {
		out = append(out, readerParagraph(p))
	}
	return out
}

func readerParagraph(n *node) ReaderParagraph {
	p := ReaderParagraph{}
	if props := n.direct("pPr"); len(props) > 0 {
		if styles := props[0].direct("pStyle"); len(styles) > 0 {
			p.Style = styles[0].attr("val")
		}
	}
	n.walk(func(r *node) {
		if !r.is("r") {
			return
		}
		var text strings.Builder
		r.walk(func(c *node) {
			switch {
			case c.is("t"):
				text.WriteString(c.text)
			case c.is("tab"):
				text.WriteByte('\t')
			case c.is("br") && c.attr("type") != "page", c.is("cr"):
				text.WriteByte('\n')
			}
		})
		if text.Len() == 0 {
			return
		}
		run := Run{Text: text.String()}
		if props := r.direct("rPr"); len(props) > 0 {
			for _, prop := range props[0].children {
				enabled := prop.attr("val") != "0" && prop.attr("val") != "false"
				if prop.is("b") {
					run.Bold = enabled
				}
				if prop.is("i") {
					run.Italic = enabled
				}
			}
		}
		p.Runs = append(p.Runs, run)
	})
	return p
}

func copyModule(m Module) Module {
	copyBlocks := func(in []Block) []Block {
		out := make([]Block, len(in))
		for i, b := range in {
			out[i].Role = b.Role
			out[i].Source = b.Source
			out[i].displayOmission = b.displayOmission
			out[i].RecipeOccurrences = append([]RecipeOccurrence(nil), b.RecipeOccurrences...)
			if b.Paragraph != nil {
				out[i].Paragraph = &Paragraph{Runs: append([]Run(nil), b.Paragraph.Runs...)}
			}
			if b.Table != nil {
				t := &Table{Header: b.Table.Header, KeyValue: b.Table.KeyValue, Writable: b.Table.Writable, Widths: append([]int(nil), b.Table.Widths...)}
				if b.Table.RecipeOccurrences != nil {
					t.RecipeOccurrences = make(map[int][]RecipeOccurrence, len(b.Table.RecipeOccurrences))
					for row, refs := range b.Table.RecipeOccurrences {
						t.RecipeOccurrences[row] = append([]RecipeOccurrence(nil), refs...)
					}
				}
				for _, row := range b.Table.Rows {
					t.Rows = append(t.Rows, append([]string(nil), row...))
				}
				out[i].Table = t
			}
			if b.Image != nil {
				img := *b.Image
				img.Data = append([]byte(nil), img.Data...)
				out[i].Image = &img
			}
		}
		return out
	}
	out := Module{Gap: m.Gap, Suppressed: m.Suppressed, RetainForValidation: m.RetainForValidation, Blocks: copyBlocks(m.Blocks)}
	for _, e := range m.Entries {
		out.Entries = append(out.Entries, Entry{ID: e.ID, SourceKey: e.SourceKey, Blocks: copyBlocks(e.Blocks)})
	}
	return out
}
