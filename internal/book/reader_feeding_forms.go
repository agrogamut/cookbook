package book

import (
	"fmt"
	"html"
	"html/template"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func readerFixedMealtimeModule(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := fixedMealtimeParts(m.Content)
	if len(source) == 0 || (m.Code != "B1-29" && m.Code != "B1-30") {
		return false
	}
	fmt.Fprintf(out, `<section class="reader-module" data-module="%s"%s>`, m.Code, readerSlotAttributes(m.Code, "module"))
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context reader-module-context"><thead><tr><th><h3>`)
		for _, title := range m.Title {
			out.WriteString(readerRuns(title.Paragraph))
		}
		fmt.Fprintf(out, `</h3></th></tr></thead><tbody%s>`, readerSlotAttributes(m.Code+".output.blocks", "module-output"))
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	readerFixedMealtimeBlocks(out, source, false)
	out.WriteString(`</section>`)
	return true
}

func readerFixedMealtimeBlocks(out *strings.Builder, blocks []bookdocx.Block, omitTitle bool) {
	out.WriteString(`<div class="reader-fixed-mealtime">`)
	list := false
	for _, block := range blocks {
		if strings.HasPrefix(block.Source, fixedMealtimeScopePrefix) {
			fmt.Fprintf(out, `<div class="callout"><p>%s</p></div>`, readerRuns(*block.Paragraph))
			continue
		}
		d, _ := strconv.Atoi(strings.TrimPrefix(block.Source, fixedMealtimePrefix+"D"))
		item := fixedMealtimeSource.Blocks[d-421]
		if list && !item.List {
			out.WriteString(`</ul>`)
			list = false
		}
		if item.List && !list {
			out.WriteString(`<ul>`)
			list = true
		}
		if omitTitle && (d == 421 || d == 471) {
			continue
		}
		if block.Table != nil {
			fmt.Fprintf(out, `<div data-source="%s">%s</div>`, html.EscapeString(block.Source), readerTable(*block.Table))
			continue
		}
		tag := "p"
		if item.Style == "Heading1" {
			tag = "h2"
		} else if item.Style == "Heading2" {
			tag = "h3"
		} else if item.List {
			tag = "li"
		}
		fmt.Fprintf(out, `<%s data-source="%s">%s</%s>`, tag, html.EscapeString(block.Source), readerRuns(*block.Paragraph), tag)
	}
	if list {
		out.WriteString(`</ul>`)
	}
	out.WriteString(`</div>`)
}

func legacyFixedMealtimeHTML(section Section) (template.HTML, error) {
	if section.TemplateID != fixedMealtimeTemplate || (section.BlockID != "B1-29" && section.BlockID != "B1-30") {
		return "", fmt.Errorf("unknown fixed mealtime source section")
	}
	var out strings.Builder
	readerFixedMealtimeBlocks(&out, fixedMealtimeBlocks(section.BlockID, section.RecipeHold != nil), true)
	return template.HTML(out.String()), nil
}
