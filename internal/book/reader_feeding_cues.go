package book

import (
	"fmt"
	"html"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const feedingCueReaderCSS = `.reader-flow .reader-feeding-cue-source { break-inside: avoid; }`

func readerFeedingCueModule(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	if m.Code != "B1-28" {
		return false
	}
	if responsive, _ := responsiveParts(m.Content); len(responsive) > 0 {
		return false
	}
	source, provider := feedingCueParts(m.Content)
	if len(source) == 0 {
		return false
	}
	out.WriteString(`<section class="reader-module" data-module="B1-28">`)
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context"><thead><tr><th><h3>`)
		for _, title := range m.Title {
			out.WriteString(readerRuns(title.Paragraph))
		}
		out.WriteString(`</h3></th></tr></thead><tbody>`)
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	readerFeedingCueBlocks(out, source)
	out.WriteString(`</section>`)
	return true
}

func readerFeedingCueBlocks(out *strings.Builder, source []bookdocx.Block) {
	if len(source) == 0 {
		return
	}
	out.WriteString(`<div class="reader-feeding-cue-source">`)
	list := false
	for i, b := range source {
		index := i
		if i > 0 {
			index++
		}
		p := feedingCueSource.Blocks[index]
		if list && !p.List {
			out.WriteString(`</ul>`)
			list = false
		}
		if p.List && !list {
			out.WriteString(`<ul>`)
			list = true
		}
		tag := "p"
		switch {
		case p.D == 277:
			tag = "h2"
		case p.Style == "Heading3":
			tag = "h3"
		case p.List:
			tag = "li"
		}
		if p.D == 296 {
			out.WriteString(`<div class="callout warning">`)
		}
		fmt.Fprintf(out, `<%s data-source="%s">%s</%s>`, tag, html.EscapeString(b.Source), readerRuns(*b.Paragraph), tag)
		if p.D == 297 {
			out.WriteString(`</div>`)
		}
	}
	if list {
		out.WriteString(`</ul>`)
	}
	out.WriteString(`</div>`)
}
