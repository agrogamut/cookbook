package book

import (
	"fmt"
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerStageTable(heading bookdocx.Paragraph, table bookdocx.Table) string {
	var out strings.Builder
	open := false
	for _, row := range table.Rows {
		if strings.TrimSpace(row[1]) == "" {
			continue
		}
		if readerLongField(row[1]) {
			if open {
				out.WriteString("</tbody></table>")
				open = false
			}
			// A row taller than a page needs its own repeated field label.
			fmt.Fprintf(&out, `<table class="reader-data reader-stage"><thead><tr><th scope="col">%s</th></tr><tr><th scope="col">%s</th></tr></thead><tbody><tr class="reader-long-field"><td>%s</td></tr></tbody></table>`, readerRuns(heading), html.EscapeString(row[0]), html.EscapeString(row[1]))
			continue
		}
		if !open {
			fmt.Fprintf(&out, `<table class="reader-data reader-stage"><thead><tr><th colspan="2" scope="colgroup">%s</th></tr></thead><tbody>`, readerRuns(heading))
			open = true
		}
		fmt.Fprintf(&out, `<tr><th scope="row">%s</th><td>%s</td></tr>`, html.EscapeString(row[0]), html.EscapeString(row[1]))
	}
	if open {
		out.WriteString("</tbody></table>")
	}
	return out.String()
}
