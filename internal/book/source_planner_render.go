package book

import (
	"fmt"
	"html"
	"html/template"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

type plannerView struct {
	blocks []bookdocx.Block
	gap    string
}

func (v plannerView) HTML() template.HTML {
	var out strings.Builder
	if v.gap != "" && v.gap != plannerMissing {
		fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(v.gap))
	}
	for _, block := range v.blocks {
		if block.Paragraph != nil {
			tag := "p"
			for table := 81; table <= 89; table++ {
				if block.Source == plannerSourcePrefix+"D"+strconv.Itoa(plannerHeading(table)) {
					tag = "h3"
				}
			}
			fmt.Fprintf(&out, "<%s>%s</%s>", tag, readerRuns(*block.Paragraph), tag)
			continue
		}
		if block.Table == nil {
			continue
		}
		var table int
		fmt.Sscanf(strings.TrimPrefix(block.Source, plannerSourcePrefix), "T%d/", &table)
		rows := block.Table.Rows
		out.WriteString(`<table class="reader-data reader-writing planner-table" style="width:100%;table-layout:fixed;border-collapse:collapse"><thead style="display:table-header-group">`)
		fmt.Fprintf(&out, `<tr><th colspan="%d" scope="colgroup">%s`, len(rows[0]), html.EscapeString(plannerText(plannerHeading(table))))
		if table == 82 {
			fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(plannerText(1259)))
		}
		if table == 86 {
			fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(plannerText(1269)))
		}
		fmt.Fprintf(&out, "<p>%s</p></th></tr><tr>", html.EscapeString(plannerText(1285)))
		for _, cell := range rows[0] {
			fmt.Fprintf(&out, `<th scope="col" style="white-space:normal;overflow-wrap:normal;word-break:normal">%s</th>`, html.EscapeString(cell))
		}
		out.WriteString("</tr></thead><tbody>")
		for _, row := range rows[1:] {
			out.WriteString(`<tr style="break-inside:avoid">`)
			for _, cell := range row {
				out.WriteString(`<td style="height:9mm;vertical-align:top;border-bottom:1px solid #888;white-space:normal;overflow-wrap:normal;word-break:normal">`)
				out.WriteString(html.EscapeString(cell))
				out.WriteString("</td>")
			}
			out.WriteString("</tr>")
		}
		out.WriteString("</tbody></table>")
	}
	return template.HTML(out.String())
}

func readerPlannerModule(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	if m.Code != "B1-49" {
		return false
	}
	var source, other []bookdocx.Block
	for _, block := range m.Content.Blocks {
		if strings.HasPrefix(block.Source, plannerSourcePrefix) {
			source = append(source, block)
		} else {
			other = append(other, block)
		}
	}
	if len(source) == 0 {
		return false
	}
	out.WriteString(`<section class="reader-module" data-module="B1-49"><h2>Complete Daily Planner</h2>`)
	if m.Content.Gap != "" {
		fmt.Fprintf(out, "<p>%s</p>", html.EscapeString(m.Content.Gap))
	}
	if len(other) > 0 {
		out.WriteString(`<table class="reader-context"><tbody>`)
		readerBlocks(out, other, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	out.WriteString(string((plannerView{blocks: source}).HTML()))
	out.WriteString("</section>")
	return true
}

func validateLegacyPlannerClaims(model any, required bool) error {
	var b Book1
	switch value := model.(type) {
	case Book1:
		b = value
	case *Book1:
		if value == nil {
			return nil
		}
		b = *value
	default:
		return nil
	}
	if !required && len(b.PlannerRows) > 0 {
		return fmt.Errorf("book: planner selections require the current source contract")
	}
	for _, section := range b.Sections {
		if section.BlockID == "B1-032" && b.RecipeHold != nil {
			return fmt.Errorf("unscoped daily planner content requires review during the feeding hold")
		}
		if section.BlockID == "B1-PLANNER-SOURCE-01" || section.TemplateID == "B1-PLANNER-SOURCE-01" || section.Planner != nil {
			return fmt.Errorf("book: injected planner source section")
		}
	}
	return nil
}

func parentLegacyPlanner(model any) (any, error) {
	var b Book1
	switch value := model.(type) {
	case Book1:
		b = value
	case *Book1:
		if value == nil {
			return model, nil
		}
		b = *value
	default:
		return model, nil
	}
	blocks, gap, err := plannerBlocks(b)
	if err != nil {
		return nil, err
	}
	b.Sections = append([]Section(nil), b.Sections...)
	section := Section{BlockID: "B1-PLANNER-SOURCE-01", TemplateID: "B1-PLANNER-SOURCE-01", Title: "Complete Daily Planner", Planner: &plannerView{blocks: blocks, gap: gap}}
	index := len(b.Sections)
	for i, s := range b.Sections {
		if s.BlockID == "B1-032" {
			if b.RecipeHold != nil {
				return nil, fmt.Errorf("unscoped daily planner content requires review during the feeding hold")
			}
			index = i + 1
			break
		}
	}
	if len(b.PlannerRows) == 0 && len(blocks) == 0 && gap == plannerMissing {
		return model, nil
	}
	b.Sections = append(b.Sections, Section{})
	copy(b.Sections[index+1:], b.Sections[index:])
	b.Sections[index] = section
	return b, nil
}
