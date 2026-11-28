package book

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const growthLogWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"

//go:embed assets/growth-log/word.json
var growthLogJSON []byte

//go:embed templates/growth-log.css
var growthLogCSS string

type growthLogElement struct {
	D    int
	Kind string
	Text string
	Rows [][]string
}

var growthLogSource = func() []growthLogElement {
	if fmt.Sprintf("%x", sha256.Sum256(growthLogJSON)) != "41f09a0833feabab7b848d665b43783c9ea3cbdd1800966b655279c0bc4ecb84" {
		panic("growth log source identity mismatch")
	}
	var source struct {
		SHA    string `json:"member_sha256"`
		Blocks []growthLogElement
	}
	if err := json.Unmarshal(growthLogJSON, &source); err != nil || source.SHA != growthLogWordSHA || len(source.Blocks) != 51 {
		panic("growth log source structure mismatch")
	}
	return source.Blocks
}()

func growthLogBlocks() []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, source := range growthLogSource {
		if source.Text == "" {
			continue
		}
		b := bookdocx.Block{Source: "growth-log/" + growthLogWordSHA + "/word/document.xml/D" + strconv.Itoa(source.D)}
		if source.Kind == "tbl" {
			b.Table = &bookdocx.Table{Header: true, Writable: true}
			for _, row := range source.Rows {
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		} else {
			text := source.Text
			if source.D == 264 {
				text = "LONGITUDINAL GROWTH RECORD"
			}
			b.Paragraph = &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: text}}}
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func (n *NativeSet) nativeGrowthLog() {
	if n.Books[0].Language != "en" {
		return
	}
	m, ok := n.Books[0].Modules["B1-13"]
	if !ok || m.Suppressed {
		return
	}
	if m.Gap != "" {
		n.Omissions[0] = append(n.Omissions[0], "B1-13: "+m.Gap)
		m.Gap = ""
	}
	blocks := growthLogBlocks()
	n.nativeOwnBlocks(nativeModulePath(1, "B1-13"), blocks, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/B1-13", Revision: growthLogWordSHA, Field: "D264..314;T13..15"}, true)
	m.Blocks = append(m.Blocks, blocks...)
	n.Books[0].Modules["B1-13"] = m
}

func growthLogParts(m bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, block := range m.Blocks {
		if strings.HasPrefix(block.Source, "growth-log/") {
			source = append(source, block)
		} else {
			provider = append(provider, block)
		}
	}
	return
}

func validateGrowthLog(d bookdocx.ReaderDocument) error {
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		source, provider := growthLogParts(m.Content)
		for _, block := range provider {
			if m.Code == "B1-13" && block.Source != "" {
				return fmt.Errorf("growth log source binding is unknown")
			}
		}
		if len(source) == 0 {
			continue
		}
		if d.Book != 1 || d.Language != "en" || m.Code != "B1-13" || m.Content.Gap != "" || len(m.Content.Entries) != 0 || !reflect.DeepEqual(source, growthLogBlocks()) {
			return fmt.Errorf("growth log differs from its fixed Word source")
		}
	}
	return nil
}

func readerGrowthLog(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := growthLogParts(m.Content)
	if m.Code != "B1-13" || len(source) == 0 {
		return false
	}
	out.WriteString(`<section class="reader-module reader-growth-log" data-module="B1-13"><div class="growth-log-page">`)
	for i, block := range source {
		d := growthLogSource[i].D
		fmt.Fprintf(out, `<div class="growth-log-block growth-log-d%d" data-growth-position="%d">`, d, d)
		if block.Paragraph != nil {
			tag := "p"
			if d == 264 {
				tag = "h2"
			} else if d == 265 || d == 268 || d == 270 || d == 276 {
				tag = "h3"
			}
			fmt.Fprintf(out, `<%s>%s</%s>`, tag, readerRuns(*block.Paragraph), tag)
		} else {
			fmt.Fprintf(out, `<table class="growth-log-table growth-log-table-%d"><thead>`, d)
			for ri, row := range block.Table.Rows {
				if ri == 1 {
					out.WriteString(`</thead><tbody>`)
				}
				out.WriteString(`<tr>`)
				for _, cell := range row {
					tag := "td"
					if ri == 0 {
						tag = "th"
					}
					if ri == 0 {
						fmt.Fprintf(out, `<th scope="col">%s</th>`, html.EscapeString(cell))
					} else {
						fmt.Fprintf(out, `<%s>%s</%s>`, tag, html.EscapeString(cell), tag)
					}
				}
				out.WriteString(`</tr>`)
			}
			out.WriteString(`</tbody></table>`)
		}
		out.WriteString(`</div>`)
	}
	out.WriteString(`</div>`)
	if len(provider) > 0 {
		out.WriteString(`<div class="growth-log-provider"><table class="reader-context"><thead><tr><th><h3>`)
		for _, title := range m.Title {
			out.WriteString(readerRuns(title.Paragraph))
		}
		out.WriteString(`</h3></th></tr></thead><tbody>`)
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table></div>`)
	}
	out.WriteString(`</section>`)
	return true
}
