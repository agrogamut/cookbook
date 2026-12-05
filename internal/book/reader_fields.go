package book

import (
	"fmt"
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerFieldTable(table bookdocx.Table, heading string) string {
	indices := table.DisplayRowIndices()
	if len(indices) == 0 {
		return ""
	}
	var out strings.Builder
	var headers []string
	if table.Header {
		headers, indices = table.Rows[indices[0]], indices[1:]
	}
	start := func(field string) {
		out.WriteString(`<table class="reader-data reader-fields"><colgroup><col style="width:28%"><col style="width:72%"></colgroup>`)
		if heading != "" || table.Header || field != "" {
			out.WriteString("<thead>")
			if heading != "" {
				fmt.Fprintf(&out, `<tr><th colspan="2" scope="colgroup">%s</th></tr>`, heading)
			}
			if table.Header {
				fmt.Fprintf(&out, `<tr><th scope="col">%s</th><th scope="col">%s</th></tr>`, html.EscapeString(headers[0]), html.EscapeString(headers[1]))
			}
			if field != "" {
				fmt.Fprintf(&out, `<tr><th colspan="2" scope="colgroup">%s</th></tr>`, html.EscapeString(field))
			}
			out.WriteString("</thead>")
		}
		out.WriteString("<tbody>")
	}
	open := false
	for _, index := range indices {
		row := table.Rows[index]
		marker := tableRecipeOccurrences(table.RecipeOccurrences, index)
		if readerLongField(row[1]) {
			if open {
				out.WriteString("</tbody></table>")
				open = false
			}
			start(row[0])
			fmt.Fprintf(&out, `<tr class="reader-long-field"><td colspan="2">%s%s</td></tr></tbody></table>`, html.EscapeString(row[1]), marker)
			continue
		}
		if !open {
			start("")
			open = true
		}
		class := ""
		if readerLongField(row[0]) {
			class = ` class="reader-long-field"`
		}
		fmt.Fprintf(&out, `<tr%s><th scope="row">%s%s</th><td>%s</td></tr>`, class, html.EscapeString(row[0]), marker, html.EscapeString(row[1]))
	}
	if open {
		out.WriteString("</tbody></table>")
	}
	return out.String()
}
