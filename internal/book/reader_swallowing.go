package book

import (
	"fmt"
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const swallowingReaderCSS = `
.reader-flow .reader-swallowing-source { line-height: 1.35; break-inside: avoid; }
.reader-flow .reader-swallowing-source h2 { font-size: 16pt; margin: 3mm 0 2mm; }
.reader-flow .reader-swallowing-source h3 { font-size: 13pt; margin: 2.5mm 0 1.5mm; }
.reader-flow .reader-swallowing-source p { margin-bottom: 2mm; }
.reader-flow .reader-swallowing-source ul { margin: 0 0 2mm; padding-left: 5mm; }
.reader-flow .reader-swallowing-source .callout { margin: 3mm 0; padding: 3mm 4mm; }
`

func readerSwallowingModule(out *strings.Builder, module bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := swallowingParts(module.Content)
	if module.Code != "B1-08" || len(source) == 0 {
		return false
	}
	out.WriteString(`<section class="reader-module reader-swallowing" data-module="B1-08"` + readerSlotAttributes(module.Code, "module") + `>`)
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context"><thead><tr><th><h3><span` + readerSlotAttributes(module.Code+".title", "module-title") + `>`)
		for _, title := range module.Title {
			out.WriteString(readerRuns(title.Paragraph))
		}
		out.WriteString(`</span></h3></th></tr></thead><tbody>`)
		readerBlocks(out, swallowingUniqueProvider(provider), module.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	out.WriteString(`<div class="reader-swallowing-source">`)
	list := false
	for i, block := range source {
		original := swallowingSource.Blocks[i]
		if i > 0 {
			original = swallowingSource.Blocks[i+1]
		}
		if list && !original.List {
			out.WriteString(`</ul>`)
			list = false
		}
		if original.List && !list {
			out.WriteString(`<ul>`)
			list = true
		}
		tag := "p"
		switch {
		case original.D == 251:
			tag = "h2"
		case original.Style == "Heading3":
			tag = "h3"
		case original.List:
			tag = "li"
		}
		if original.D == 273 {
			out.WriteString(`<div class="callout warning">`)
		}
		identity := ""
		if original.D == 251 && len(provider) == 0 {
			identity = readerSlotAttributes(module.Code+".title", "module-title")
		}
		fmt.Fprintf(out, `<%s%s data-source="%s">%s</%s>`, tag, identity, html.EscapeString(block.Source), readerRuns(*block.Paragraph), tag)
		if original.D == 274 {
			out.WriteString(`</div>`)
		}
	}
	out.WriteString(`</div></section>`)
	return true
}

func swallowingUniqueProvider(blocks []bookdocx.Block) []bookdocx.Block {
	var out []bookdocx.Block
	for _, block := range blocks {
		if block.Paragraph != nil && block.Role == "" {
			var plain strings.Builder
			for _, run := range block.Paragraph.Runs {
				plain.WriteString(run.Text)
			}
			text := plain.String()
			duplicate := false
			for _, source := range swallowingSource.Blocks {
				duplicate = duplicate || source.D >= 253 && text == source.Text
			}
			if duplicate {
				continue
			}
			if strings.HasPrefix(text, "B1-008: ") {
				block.Paragraph = &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: strings.TrimPrefix(text, "B1-008: ")}}}
			}
		}
		out = append(out, block)
	}
	return out
}
