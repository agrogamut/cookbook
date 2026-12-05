package book

import (
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerDomain(out *strings.Builder, heading *bookdocx.Paragraph, table bookdocx.Table) {
	row := table.Rows[0]
	var fields []string
	for i, label := range []string{"What is typical", "Goal"} {
		if displayText(row[i]) != "" {
			fields = append(fields, readerFieldTable(bookdocx.Table{KeyValue: true, Rows: [][]string{{label, row[i]}}}, ""))
		}
	}
	if displayText(row[2]) != "" {
		fields = append(fields, readerCallout("warning", "when to seek advice", html.EscapeString(row[2])))
	}
	if displayText(row[3]) != "" {
		fields = append(fields, readerFieldTable(bookdocx.Table{KeyValue: true, Rows: [][]string{{"Who to approach", row[3]}}}, ""))
	}
	if displayText(row[4]) != "" {
		fields = append(fields, `<p class="domain-limit">`+html.EscapeString(row[4])+`</p>`)
	}
	if heading != nil {
		if len(fields) > 0 && readerLongField(fields[0]) {
			readerRow(out, `<table class="reader-data reader-reference-intro"><thead><tr><th scope="col">`+readerRuns(*heading)+`</th></tr></thead><tbody><tr class="reader-long-field"><td>`+fields[0]+`</td></tr></tbody></table>`)
			fields = fields[1:]
		} else {
			intro := `<div class="reader-intro"><p class="reader-label">` + readerRuns(*heading) + `</p>`
			if len(fields) > 0 {
				intro += fields[0]
				fields = fields[1:]
			}
			readerRow(out, intro+`</div>`)
		}
	}
	for _, field := range fields {
		readerRow(out, field)
	}
}

func readerReferenceIntro(heading bookdocx.Paragraph, body []bookdocx.Paragraph) string {
	var out strings.Builder
	long := false
	for _, paragraph := range body {
		long = long || readerLongField(readerRuns(paragraph))
	}
	if long {
		out.WriteString(`<table class="reader-data reader-reference-intro"><thead><tr><th scope="col">` + readerRuns(heading) + `</th></tr></thead><tbody>`)
		for _, paragraph := range body {
			out.WriteString(`<tr class="reader-long-field"><td><p>` + readerRuns(paragraph) + `</p></td></tr>`)
		}
		out.WriteString(`</tbody></table>`)
	} else {
		out.WriteString(`<div class="reader-intro"><p class="reader-label">` + readerRuns(heading) + `</p>`)
		for _, paragraph := range body {
			out.WriteString(`<p>` + readerRuns(paragraph) + `</p>`)
		}
		out.WriteString(`</div>`)
	}
	return out.String()
}
