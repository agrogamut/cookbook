package book

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const responsiveWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const responsiveDriveSHA = "22996f9a4b9ec05f5f64bcc12b476b71cb9799729f7bd157234b9209cea58d49"

//go:embed assets/source-pictures/*
var responsiveAssets embed.FS

type responsiveWordBlock struct {
	D     int
	Kind  string
	Text  string
	Style string `json:"paragraph_style"`
	Runs  []bookdocx.Run
	Rows  []struct {
		Cells []struct {
			Text string
		}
	}
}

var responsiveWord = func() []responsiveWordBlock {
	data, err := responsiveAssets.ReadFile("assets/source-pictures/responsive-feeding-word.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != "7c420a0f570f82911f30f763b8483bcf7486bf298912e5206340cf46ea703226" {
		panic("responsive feeding source identity mismatch")
	}
	var source struct {
		SHA    string `json:"member_sha256"`
		Blocks []responsiveWordBlock
	}
	if err := json.Unmarshal(data, &source); err != nil || source.SHA != responsiveWordSHA || len(source.Blocks) != 59 {
		panic("responsive feeding source structure mismatch")
	}
	return source.Blocks
}()

var responsivePictures = []struct {
	file, object, sha, alt string
	heightTwips            int
}{
	{"Toddler-A-p6-obj17.jpg", "17:0", "347a1badc38076a59fed6aea25728dafefb1fd819bf2161e8286d73bd59ca7f7", "Illustration of adults and toddler at a shared meal.", 4123},
	{"Toddler-A-p12-obj1002.jpg", "1002:0", "173758affc6e86a8e3176bee3e24023d8feabce1a153e10714aa07c0b0341fdb", "Illustration of a seated child raising a stop hand while adult stays nearby.", 4233},
}

func responsiveSourceBlocks(age int) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, source := range responsiveWord {
		// D382..420 contain spacing only, not writing lines or fields.
		if source.Text == "" {
			continue
		}
		b := bookdocx.Block{Source: responsiveWordSHA + "/word/document.xml/D" + strconv.Itoa(source.D)}
		if source.Kind == "p" {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), source.Runs...)}
			if source.D == 362 {
				b.Paragraph.Runs = []bookdocx.Run{{Text: "Responsive feeding", Bold: true}}
			}
		} else {
			b.Table = &bookdocx.Table{Header: true}
			for _, row := range source.Rows {
				var cells []string
				for _, cell := range row.Cells {
					cells = append(cells, cell.Text)
				}
				b.Table.Rows = append(b.Table.Rows, cells)
			}
		}
		blocks = append(blocks, b)
		if source.D == 362 && age >= 24 && age <= 47 {
			for _, picture := range responsivePictures {
				data, err := responsiveAssets.ReadFile("assets/source-pictures/" + picture.file)
				if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != picture.sha {
					panic("responsive feeding picture identity mismatch")
				}
				blocks = append(blocks, bookdocx.Block{
					Source: responsiveDriveSHA + "/page12/object" + picture.object,
					Image:  &bookdocx.Image{Data: data, MIMEType: "image/jpeg", Alt: picture.alt, WidthTwips: 4250, HeightTwips: picture.heightTwips},
				})
			}
		}
	}
	return blocks
}

func (n *NativeSet) nativeResponsiveSource(set Set) {
	if n.Books[0].Language != "en" {
		return
	}
	m, exists := n.Books[0].Modules["B1-28"]
	if !exists {
		return
	}
	if m.Gap != "" {
		n.Omissions[0] = append(n.Omissions[0], "B1-28: "+m.Gap)
		m.Gap = ""
	}
	blocks := responsiveSourceBlocks(set.Book1.Child.AgeMonths)
	n.nativeOwnBlocks(nativeModulePath(1, "B1-28"), blocks, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/B1-28", Revision: responsiveWordSHA, Field: "D362..420"}, true)
	m.Blocks = append(m.Blocks, blocks...)
	n.Books[0].Modules["B1-28"] = m
}

func responsiveParts(m bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, b := range m.Blocks {
		if strings.HasPrefix(b.Source, responsiveWordSHA+"/") || strings.HasPrefix(b.Source, responsiveDriveSHA+"/") {
			source = append(source, b)
		} else {
			provider = append(provider, b)
		}
	}
	return
}

func validateResponsiveSource(d bookdocx.ReaderDocument, options ReaderOptions) error {
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		for _, b := range m.Content.Blocks {
			if m.Code == "B1-28" && b.Source != "" && !strings.HasPrefix(b.Source, responsiveWordSHA+"/") && !strings.HasPrefix(b.Source, responsiveDriveSHA+"/") && !strings.HasPrefix(b.Source, feedingCueSourcePrefix) {
				return fmt.Errorf("responsive feeding source identity is unknown")
			}
		}
		source, _ := responsiveParts(m.Content)
		if len(source) == 0 {
			continue
		}
		if d.Book != 1 || d.Language != "en" || m.Code != "B1-28" || options.Book1 == nil || len(m.Content.Entries) > 0 || m.Content.Gap != "" {
			return fmt.Errorf("responsive feeding source requires its English Book1 binding")
		}
		if !reflect.DeepEqual(source, responsiveSourceBlocks(options.Book1.Child.AgeMonths)) {
			return fmt.Errorf("responsive feeding source text, picture or age binding changed")
		}
	}
	return nil
}

func readerResponsiveModule(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := responsiveParts(m.Content)
	if m.Code != "B1-28" || len(source) == 0 {
		return false
	}
	feedingCues, provider := feedingCueParts(bookdocx.Module{Blocks: provider})
	out.WriteString(`<section class="reader-responsive" data-module="B1-28">`)
	openPage := func() {
		out.WriteString(`<div class="reader-source-page"><h2>Responsive feeding</h2>`)
	}
	openPage()
	var pictures []bookdocx.Block
	for _, b := range source {
		if b.Image != nil {
			pictures = append(pictures, b)
		}
	}
	if len(pictures) > 0 {
		out.WriteString(`<div class="reader-source-picture-band">`)
		for _, b := range pictures {
			fmt.Fprintf(out, `<figure data-source="%s"><img src="data:image/jpeg;base64,%s" alt="%s"></figure>`, html.EscapeString(b.Source), base64.StdEncoding.EncodeToString(b.Image.Data), html.EscapeString(b.Image.Alt))
		}
		out.WriteString(`</div>`)
	}
	for _, b := range source {
		if b.Image != nil || strings.HasSuffix(b.Source, "/D362") {
			continue
		}
		if len(pictures) > 0 && strings.HasSuffix(b.Source, "/D368") {
			out.WriteString(`</div>`)
			openPage()
		}
		fmt.Fprintf(out, `<div class="reader-source-block" data-source="%s">`, html.EscapeString(b.Source))
		if b.Table != nil {
			out.WriteString(readerTable(*b.Table))
		} else {
			tag, class := "p", ""
			for _, original := range responsiveWord {
				if strings.HasSuffix(b.Source, "/D"+strconv.Itoa(original.D)) && original.Style == "Heading2" {
					tag = "h3"
					break
				}
				if original.D >= 369 && original.D <= 375 && strings.HasSuffix(b.Source, "/D"+strconv.Itoa(original.D)) {
					class = "reader-bullet"
				}
			}
			fmt.Fprintf(out, `<%s class="%s">%s</%s>`, tag, class, readerRuns(*b.Paragraph), tag)
		}
		out.WriteString(`</div>`)
	}
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context reader-responsive-provider"><tbody>`)
		provider = responsiveUniqueProvider(provider)
		if len(provider) >= 2 && provider[0].Paragraph != nil && provider[1].Paragraph != nil {
			readerRow(out, readerIntro(*provider[0].Paragraph, *provider[1].Paragraph))
			provider = provider[2:]
		}
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	out.WriteString(`</div>`)
	readerFeedingCueBlocks(out, feedingCues)
	out.WriteString(`</section>`)
	return true
}

func responsiveUniqueProvider(blocks []bookdocx.Block) []bookdocx.Block {
	var out []bookdocx.Block
	for _, b := range blocks {
		if b.Paragraph != nil && b.Role == "" {
			var plain strings.Builder
			for _, run := range b.Paragraph.Runs {
				plain.WriteString(run.Text)
			}
			text := plain.String()
			if text == "B1-007: Responsive feeding" || text == "Responsive feeding" {
				continue
			}
			if text == "B1-007: Feeding Approach" {
				b.Paragraph = &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Feeding Approach"}}}
			}
			duplicate := false
			for _, source := range responsiveWord {
				duplicate = duplicate || source.Kind == "p" && source.Text != "" && text == source.Text
			}
			if duplicate {
				continue
			}
		}
		out = append(out, b)
	}
	return out
}
