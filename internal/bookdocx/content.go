package bookdocx

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type budget struct {
	text, blocks, entries, runs, cells int
	occurrences                        int
	images                             *imageSet
}

func (b *budget) recipeOccurrences(refs []RecipeOccurrence) error {
	b.occurrences += len(refs)
	if len(refs) > MaxEntries || b.occurrences > MaxRuns {
		return fmt.Errorf("too many recipe reference occurrences")
	}
	for _, ref := range refs {
		if ref.Number < 0 {
			return fmt.Errorf("invalid recipe occurrence number")
		}
		if err := b.string(ref.SourceKey); err != nil {
			return err
		}
		if err := b.string(ref.RecipeID); err != nil {
			return err
		}
	}
	return nil
}

func (b *budget) string(s string) error {
	if len(s) > MaxStringBytes || !utf8.ValidString(s) {
		return fmt.Errorf("invalid or oversized text")
	}
	for _, r := range s {
		if !(r == 9 || r == 10 || r == 13 || r >= 32 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF) {
			return fmt.Errorf("text contains invalid XML character U+%04X", r)
		}
	}
	b.text += len(s)
	if b.text > MaxTextBytes {
		return fmt.Errorf("request exceeds %d text bytes", MaxTextBytes)
	}
	return nil
}

func (b *budget) validateBlocks(blocks []Block) error {
	b.blocks += len(blocks)
	if b.blocks > MaxBlocks {
		return fmt.Errorf("too many blocks")
	}
	for i, block := range blocks {
		if block.DisplayOmitted() && (block.Paragraph == nil || block.Role != "" && !strings.HasPrefix(block.Role, "recipe-section-")) {
			return fmt.Errorf("display omission requires an independent generated paragraph")
		}
		if len(block.RecipeOccurrences) > 0 && block.Paragraph == nil {
			return fmt.Errorf("recipe occurrence requires a paragraph")
		}
		if err := b.recipeOccurrences(block.RecipeOccurrences); err != nil {
			return err
		}
		if err := b.string(block.Source); err != nil {
			return fmt.Errorf("block source: %w", err)
		}
		kinds := 0
		for _, present := range []bool{block.Paragraph != nil, block.Table != nil, block.Image != nil} {
			if present {
				kinds++
			}
		}
		if kinds != 1 {
			return fmt.Errorf("block must contain exactly one paragraph, table or image")
		}
		switch block.Role {
		case "":
		case "recipe-section-44", "recipe-section-45", "recipe-section-46", "recipe-section-47", "recipe-section-48":
			if block.Image != nil || block.Source != "" {
				return fmt.Errorf("recipe section requires a native text or table boundary")
			}
		case "recipe-reason-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Paragraph == nil || blocks[i+1].Source != "" || blocks[i+1].Role != "" {
				return fmt.Errorf("recipe reason heading requires its native explanation")
			}
		case "intro-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Role != "intro-body" {
				return fmt.Errorf("intro heading requires its native body")
			}
		case "intro-body":
			if block.Paragraph == nil || block.Source != "" || i == 0 || (blocks[i-1].Role != "intro-heading" && blocks[i-1].Role != "intro-body") {
				return fmt.Errorf("intro body requires its native heading")
			}
		case "provenance-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Source != "" || blocks[i+1].Role != "" || blocks[i+1].Image != nil {
				return fmt.Errorf("provenance heading requires native source details")
			}
		case "stage-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Role != "stage-table" || blocks[i+1].Table == nil {
				return fmt.Errorf("stage heading requires its native table")
			}
		case "writing-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Role != "writing-table" {
				return fmt.Errorf("writing heading requires its native table")
			}
		case "writing-table":
			if i == 0 || blocks[i-1].Role != "writing-heading" || block.Source != "" || block.Table == nil || !block.Table.Header || !block.Table.Writable || len(block.Table.Rows) < 2 {
				return fmt.Errorf("writing table requires its native heading and writing rows")
			}
		case "stage-table":
			t := block.Table
			if i == 0 || blocks[i-1].Role != "stage-heading" || blocks[i-1].Paragraph == nil || block.Source != "" || t == nil || t.Header || t.Writable || len(t.Rows) == 0 || len(t.Rows[0]) != 2 {
				return fmt.Errorf("stage table requires its heading and native two-column records")
			}
		case "domain-heading":
			if block.Paragraph == nil || block.Source != "" || i+1 == len(blocks) || blocks[i+1].Role != "domain" || blocks[i+1].Source != "" {
				return fmt.Errorf("domain heading requires its native source fields")
			}
		case "domain":
			if block.Table == nil || len(block.Table.Rows) != 1 || len(block.Table.Rows[0]) != 5 {
				return fmt.Errorf("domain role requires five source fields")
			}
		case "safety-record":
			if block.Table == nil || len(block.Table.Rows) != 2 || len(block.Table.Rows[0]) != 4 || len(block.Table.Rows[1]) != 4 {
				return fmt.Errorf("safety role requires a rule and its evidence")
			}
		case "warning-heading", "note-heading", "tracker-warning-heading":
			if block.Paragraph == nil || i+1 == len(blocks) || blocks[i+1].Paragraph == nil || blocks[i+1].Role != strings.TrimSuffix(block.Role, "-heading")+"-body" {
				return fmt.Errorf("callout heading requires its matching body")
			}
		case "warning-body", "note-body", "tracker-warning-body":
			if block.Paragraph == nil || i == 0 || blocks[i-1].Role != strings.TrimSuffix(block.Role, "-body")+"-heading" {
				return fmt.Errorf("callout body requires its matching heading")
			}
		case "signoff-heading":
			if block.Paragraph == nil || i+1 == len(blocks) || blocks[i+1].Role != "signoff-table" || blocks[i+1].Table == nil {
				return fmt.Errorf("sign-off heading requires its matching table")
			}
		case "signoff-table":
			t := block.Table
			if i == 0 || blocks[i-1].Role != "signoff-heading" || blocks[i-1].Paragraph == nil || t == nil || !t.Writable || !t.Header || len(t.Rows) != 2 || len(t.Rows[0]) != 3 {
				return fmt.Errorf("sign-off table requires its role and one three-column writing row")
			}
		default:
			return fmt.Errorf("unknown block presentation role %q", block.Role)
		}
		if img := block.Image; img != nil {
			if err := b.string(img.Alt); err != nil {
				return err
			}
			if b.images == nil {
				b.images = &imageSet{}
			}
			if err := b.images.add(img); err != nil {
				return err
			}
		}
		if p := block.Paragraph; p != nil {
			b.runs += len(p.Runs)
			if b.runs > MaxRuns {
				return fmt.Errorf("too many text runs")
			}
			if len(p.Runs) == 0 || len(p.Runs) > 1000 {
				return fmt.Errorf("paragraph requires 1 to 1000 runs")
			}
			for _, r := range p.Runs {
				if err := b.string(r.Text); err != nil {
					return err
				}
			}
		}
		if t := block.Table; t != nil {
			for row, refs := range t.RecipeOccurrences {
				if row < 0 || row >= len(t.Rows) || t.Header && row == 0 || len(refs) == 0 {
					return fmt.Errorf("recipe occurrence requires a data row")
				}
				if err := b.recipeOccurrences(refs); err != nil {
					return err
				}
			}
			if len(t.Rows) == 0 || len(t.Rows) > MaxTableRows {
				return fmt.Errorf("table requires 1 to %d rows", MaxTableRows)
			}
			cols := len(t.Rows[0])
			if t.KeyValue && (cols != 2 || t.Writable) {
				return fmt.Errorf("field table requires two non-writable columns")
			}
			if len(t.Widths) > 0 {
				total := 0
				for _, width := range t.Widths {
					if width < 1 || width > 100 {
						return fmt.Errorf("invalid table column width")
					}
					total += width
				}
				if !t.Header || !t.Writable || block.Source != "" || len(t.Widths) != cols || total != 100 {
					return fmt.Errorf("native writing widths must cover every column and total 100")
				}
			}
			if cols < 1 || cols > 7 {
				return fmt.Errorf("table requires 1 to 7 columns")
			}
			for _, row := range t.Rows {
				b.cells += len(row)
				if b.cells > MaxTableCells {
					return fmt.Errorf("too many table cells")
				}
				if len(row) != cols {
					return fmt.Errorf("table must be rectangular")
				}
				for _, v := range row {
					if err := b.string(v); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (b *budget) module(m Module) error {
	if m.RetainForValidation && !m.Suppressed {
		return fmt.Errorf("retained validation destination must be suppressed")
	}
	if m.Suppressed {
		if strings.TrimSpace(m.Gap) == "" || len(m.Blocks)+len(m.Entries) != 0 {
			return fmt.Errorf("suppressed module requires an omission reason and no content")
		}
		return b.string(m.Gap)
	}
	filled := len(m.Blocks)+len(m.Entries) > 0
	if (strings.TrimSpace(m.Gap) != "") == filled {
		return fmt.Errorf("module requires content or an explicit gap, exclusively")
	}
	if m.Gap != "" && filled {
		return fmt.Errorf("gap cannot accompany content")
	}
	if err := b.string(m.Gap); err != nil {
		return err
	}
	if err := b.validateBlocks(m.Blocks); err != nil {
		return err
	}
	b.entries += len(m.Entries)
	if len(m.Entries) > MaxEntriesPerModule || b.entries > MaxEntries {
		return fmt.Errorf("too many repeated entries")
	}
	ids := map[string]bool{}
	for _, e := range m.Entries {
		key := e.ID + "\x00" + e.SourceKey
		if strings.TrimSpace(e.ID) == "" || ids[key] || len(e.Blocks) == 0 {
			return fmt.Errorf("entry requires a unique nonempty ID and content")
		}
		ids[key] = true
		if err := b.string(e.ID); err != nil {
			return err
		}
		if err := b.validateBlocks(e.Blocks); err != nil {
			return err
		}
	}
	return nil
}

func paragraph(p Paragraph, language, pPr string) string {
	var b strings.Builder
	b.WriteString("<w:p>" + pPr)
	for _, r := range p.Runs {
		b.WriteString("<w:r><w:rPr>" + runFonts(language))
		if r.Bold {
			b.WriteString("<w:b/><w:bCs/>")
		}
		if r.Italic {
			b.WriteString("<w:i/><w:iCs/>")
		}
		b.WriteString("</w:rPr>")
		// Tabs and line feeds are Word elements, not whitespace inside w:t.
		start := 0
		for i, c := range r.Text {
			if c != '\n' && c != '\t' && c != '\r' {
				continue
			}
			b.WriteString(`<w:t xml:space="preserve">` + escaped(r.Text[start:i]) + `</w:t>`)
			if c == '\t' {
				b.WriteString("<w:tab/>")
			} else if c == '\n' || i+1 == len(r.Text) || r.Text[i+1] != '\n' {
				b.WriteString("<w:br/>")
			}
			start = i + 1
		}
		b.WriteString(`<w:t xml:space="preserve">` + escaped(r.Text[start:]) + `</w:t></w:r>`)
	}
	b.WriteString("</w:p>")
	return b.String()
}

func renderBlocks(blocks []Block, language, pPr string, width int, images *imageSet) string {
	var b strings.Builder
	for _, block := range blocks {
		if block.DisplayOmitted() || block.Source == "" && block.Role == "" && block.Paragraph != nil && !block.HasDisplayContent() {
			continue
		}
		if p := block.Paragraph; p != nil {
			b.WriteString(paragraph(*p, language, pPr))
			continue
		}
		if block.Image != nil {
			b.WriteString(images.drawing(pPr, width))
			continue
		}
		t := block.Table
		rows := t.DisplayRows()
		if len(rows) == 0 {
			continue
		}
		cols := len(t.Rows[0])
		colWidth := width / cols
		// Relative width prevents column collapse when older Writer versions split the outer row.
		b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:jc w:val="left"/><w:tblLayout w:type="fixed"/><w:tblCellMar><w:left w:w="100" w:type="dxa"/><w:right w:w="100" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
		for range cols {
			b.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, colWidth))
		}
		b.WriteString("</w:tblGrid>")
		for i, row := range rows {
			// Avoid header-only continuations when Writer splits short nested rows.
			b.WriteString("<w:tr><w:trPr><w:cantSplit/>")
			if i == 0 && t.Header {
				b.WriteString("<w:tblHeader/>")
			}
			if t.Writable && !(i == 0 && t.Header) {
				b.WriteString(`<w:trHeight w:val="420" w:hRule="atLeast"/>`)
			}
			b.WriteString("</w:trPr>")
			for j, v := range row {
				b.WriteString(fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr>`, colWidth))
				b.WriteString(paragraph(Paragraph{Runs: []Run{{Text: v, Bold: i == 0 && t.Header || j == 0 && t.KeyValue}}}, language, pPr))
				b.WriteString("</w:tc>")
			}
			b.WriteString("</w:tr>")
		}
		b.WriteString("</w:tbl><w:p/>")
	}
	return b.String()
}

func moduleXML(m Module, language, pPr string, width int, images *imageSet) []byte {
	if m.Gap != "" {
		return []byte(paragraph(Paragraph{Runs: []Run{{Text: m.Gap}}}, language, pPr))
	}
	var b strings.Builder
	b.WriteString(renderBlocks(m.Blocks, language, pPr, width, images))
	for _, e := range m.Entries {
		b.WriteString(paragraph(Paragraph{Runs: []Run{{Text: e.ID, Bold: true}}}, language, pPr))
		b.WriteString(renderBlocks(e.Blocks, language, pPr, width, images))
	}
	return []byte(b.String())
}
