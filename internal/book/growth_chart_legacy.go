package book

import (
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
	"strings"

	"github.com/madamgy/recipie/internal/profile"
)

func legacyWHOCharts(calculations []profile.GrowthCalculation) (template.HTML, error) {
	for _, visit := range calculations {
		if !visit.Valid() {
			return "", fmt.Errorf("chart calculation differs from its visit inputs or pinned reference")
		}
	}
	blocks, gaps, err := growthChartBlocks(calculations)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString(`<div class="who-charts" translate="no" style="overflow-wrap:anywhere"><h3>WHO reference charts</h3>`)
	if len(blocks) == 0 {
		out.WriteString(`<p>No eligible WHO chart points.</p>`)
		for _, gap := range gaps {
			fmt.Fprintf(&out, "<p>%s</p>", html.EscapeString(strings.ReplaceAll(gap, "_", " ")))
		}
	}
	for i, block := range blocks {
		switch {
		case block.Paragraph != nil:
			if i+1 < len(blocks) && blocks[i+1].Image != nil {
				out.WriteString(`<div class="who-chart-figure" style="break-inside:avoid">`)
			}
			out.WriteString("<p>")
			for _, run := range block.Paragraph.Runs {
				out.WriteString(html.EscapeString(run.Text))
			}
			out.WriteString("</p>")
		case block.Image != nil:
			fmt.Fprintf(&out, `<img alt="%s" data-source="%s" src="data:image/png;base64,%s" width="1000" height="650" style="display:block;width:360pt;max-width:100%%;height:auto;break-inside:avoid">`, html.EscapeString(block.Image.Alt), html.EscapeString(block.Source), base64.StdEncoding.EncodeToString(block.Image.Data))
			out.WriteString("</div>")
		case block.Table != nil:
			out.WriteString("<table><thead>")
			for i, row := range block.Table.Rows {
				if i == 1 {
					out.WriteString("</thead><tbody>")
				}
				out.WriteString("<tr>")
				tag := "td"
				if i == 0 {
					tag = "th"
				}
				for _, cell := range row {
					fmt.Fprintf(&out, "<%s>%s</%s>", tag, html.EscapeString(cell), tag)
				}
				out.WriteString("</tr>")
			}
			out.WriteString("</tbody></table>")
		}
	}
	out.WriteString("</div>")
	return template.HTML(out.String()), nil
}
