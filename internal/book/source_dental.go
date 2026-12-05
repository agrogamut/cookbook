package book

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const dentalWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const dentalArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const dentalAssetSHA = "eafae35cdd6acda37583a613b880f24ec79b68bd9c7d3e8ba38461709ea7d709"
const dentalSourcePrefix = "supplied-word/dental/" + dentalWordSHA + "/word/document.xml/"
const dentalTemplate = "B1-DENTAL-SOURCE"
const dentalRecordSource = "generated/dental-record-gap/"

//go:embed assets/dental-source.json
var dentalSourceJSON []byte

type dentalElement struct {
	D, Table          int
	Kind, Text, Style string
	List              bool
	Runs              []bookdocx.Run
	Rows              [][]string
	Grid              []int
}

type dentalSourceDocument struct {
	ArchiveSHA string `json:"archive_sha256"`
	MemberSHA  string `json:"member_sha256"`
	XMLSHA     string `json:"document_xml_sha256"`
	Blocks     []dentalElement
}

func loadDentalSource(data []byte) (dentalSourceDocument, error) {
	var source dentalSourceDocument
	if fmt.Sprintf("%x", sha256.Sum256(data)) != dentalAssetSHA {
		return source, fmt.Errorf("dental source asset identity changed")
	}
	if err := json.Unmarshal(data, &source); err != nil {
		return source, err
	}
	if source.MemberSHA != dentalWordSHA || source.ArchiveSHA != dentalArchiveSHA || len(source.Blocks) != 61 {
		return source, fmt.Errorf("dental source structure changed")
	}
	return source, nil
}

var dentalSource = func() dentalSourceDocument {
	source, err := loadDentalSource(dentalSourceJSON)
	if err != nil {
		panic(err)
	}
	return source
}()

func dentalTitle(code string) string {
	switch code {
	case "B1-42":
		return "Tooth Eruption Record"
	case "B1-45":
		return "Dental Visit Record"
	}
	return ""
}

func dentalMasterTitle(code string) []bookdocx.ReaderParagraph {
	var title string
	switch code {
	case "B1-42":
		title = "Tooth eruption record"
	case "B1-45":
		title = "Dental visit record"
	default:
		return nil
	}
	return []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: title}}}}}
}

func dentalRecordGap(code string) string {
	if code == "B1-42" {
		return "Tooth-eruption observations and dental charts are not collected by this profile."
	}
	if code == "B1-45" {
		return "Dental visit dates, examination findings and appointment details are not collected by this profile."
	}
	return ""
}

func dentalOriginalGap(code string) string {
	if code == "B1-42" {
		return "No tooth-eruption observations or dental chart were recorded."
	}
	if code == "B1-45" {
		return "No dental visit date, examination result or next appointment was supplied."
	}
	return ""
}

func dentalElements(code string) []dentalElement {
	var out []dentalElement
	for _, e := range dentalSource.Blocks {
		if (code == "B1-42" && e.D >= 897 && e.D <= 920) || (code == "B1-45" && e.D >= 1030 && e.D <= 1047) {
			out = append(out, e)
		}
	}
	return out
}

func dentalBlocks(code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, e := range dentalElements(code) {
		b := bookdocx.Block{Source: dentalSourcePrefix + "D" + strconv.Itoa(e.D)}
		if e.Kind == "tbl" {
			b.Source += "/T" + strconv.Itoa(e.Table)
			b.Table = &bookdocx.Table{Header: true, Writable: e.Table != 50 && e.Table != 51}
			for _, row := range e.Rows {
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		} else {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), e.Runs...)}
			if e.D == 897 || e.D == 1030 {
				b.Paragraph.Runs = []bookdocx.Run{{Text: dentalTitle(code), Bold: true}}
			}
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func (n *NativeSet) nativeDentalSource(_ Set) {
	if n.Books[0].Language != "en" {
		for _, code := range []string{"B1-42", "B1-45"} {
			if m, exists := n.Books[0].Modules[code]; exists && !m.Suppressed {
				n.Omissions[0] = append(n.Omissions[0], code+": supplied dental source has no approved "+n.Books[0].Language+" version or localized gap")
			}
		}
		return
	}
	for _, code := range []string{"B1-42", "B1-45"} {
		m, exists := n.Books[0].Modules[code]
		if !exists || m.Suppressed {
			continue
		}
		if m.Gap == dentalOriginalGap(code) {
			m.Gap = dentalRecordGap(code)
		}
		for _, b := range dentalBlocks(code) {
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/" + code, Revision: dentalWordSHA, ArchiveSHA256: dentalArchiveSHA, MemberSHA256: dentalWordSHA, Field: b.Source}, true)
			m.Blocks = append(m.Blocks, b)
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			b := dentalGapBlock(code, m.Gap)
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), nativeFallbackOwner{Source: "generated/dental-record-gap", Field: code + "/personal-record-gap"}, true)
			m.Blocks = append(m.Blocks, b)
			m.Gap = ""
		}
		n.Books[0].Modules[code] = m
	}
}

func dentalGapBlock(code, text string) bookdocx.Block {
	block := bookdocx.Block{Source: dentalRecordSource + code, Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: text}}}}
	if text == dentalRecordGap(code) {
		return nativeNoticeSource(code, block)
	}
	return block
}

func dentalParts(m bookdocx.Module) (source, other []bookdocx.Block) {
	for _, b := range m.Blocks {
		if strings.HasPrefix(b.Source, "supplied-word/dental/") {
			source = append(source, b)
		} else {
			other = append(other, b)
		}
	}
	return
}

func validateDentalSource(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && options.ExpectedBook == 1 {
		if options.Book1 == nil || options.ExpectedLanguage != options.Book1.Metadata.Language || doc.Book != options.ExpectedBook || doc.Language != options.ExpectedLanguage {
			return fmt.Errorf("dental source requires the matching Book 1 generation context")
		}
		if options.Book1.Metadata.Language != "en" {
			return fmt.Errorf("dental guidance and forms lack a source-approved localized gap")
		}
	}
	seen := map[string]bool{}
	observed := map[string]bool{}
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil {
			continue
		}
		if required && options.ExpectedBook == 1 && dentalTitle(m.Code) != "" {
			if observed[m.Code] {
				return fmt.Errorf("duplicate dental source module")
			}
			observed[m.Code] = true
		}
		source, other := dentalParts(m.Content)
		gaps := 0
		if dentalTitle(m.Code) != "" {
			for _, b := range other {
				if b.Source == dentalRecordSource+m.Code && reflect.DeepEqual(b, dentalGapBlock(m.Code, dentalRecordGap(m.Code))) {
					gaps++
					continue
				}
				if b.Source != "" && (required || len(source) != 0 || strings.HasPrefix(b.Source, dentalRecordSource)) {
					return fmt.Errorf("dental source identity is unknown")
				}
			}
		}
		if len(source) == 0 && gaps == 0 && !(doc.Book == 1 && doc.Language == "en" && dentalTitle(m.Code) != "" && (m.Content.Gap == dentalRecordGap(m.Code) || len(m.Content.Blocks) == 0 && m.Content.Gap == "")) {
			continue
		}
		want := append(dentalBlocks(m.Code), dentalGapBlock(m.Code, dentalRecordGap(m.Code)))
		if seen[m.Code] || doc.Book != 1 || doc.Language != "en" || dentalTitle(m.Code) == "" || !reflect.DeepEqual(m.Title, dentalMasterTitle(m.Code)) || m.Content.Suppressed || m.Content.Gap != "" || gaps != 1 || len(m.Content.Entries) != 0 || !reflect.DeepEqual(m.Content.Blocks, want) {
			return fmt.Errorf("dental source differs from its fixed English Book 1 binding")
		}
		seen[m.Code] = true
	}
	if required && options.ExpectedBook == 1 {
		for _, code := range []string{"B1-42", "B1-45"} {
			if !seen[code] {
				return fmt.Errorf("required dental source %s is absent", code)
			}
		}
	}
	return nil
}

const dentalCSS = `.dental-source table{width:100%;table-layout:fixed;border-collapse:collapse;margin:0 0 4mm}.dental-source th,.dental-source td{border:1px solid #b7b7b7;padding:2mm;text-align:left;vertical-align:top;overflow-wrap:break-word;white-space:pre-line}.dental-source th,.dental-source h3{text-transform:none;letter-spacing:normal}.dental-source thead{display:table-header-group}.dental-source tr{break-inside:avoid}.dental-source .dental-writing td{height:9mm}.dental-source h2,.dental-source h3{break-after:avoid}.dental-source .dental-table-context{background:white}.dental-source .dental-table-context p{font-weight:normal}.dental-source .dental-warning{border-left:2px solid #8b3a50;padding-left:3mm}.dental-source .dental-record-end,.dental-source .dental-intro{break-inside:avoid}.dental-source .dental-writing td:empty:after{content:"";display:block;border-bottom:1px solid #aaa;margin-top:5mm}`

func dentalBody(code string, blocks []bookdocx.Block, gap string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<style>%s</style><section class="dental-source" data-module="%s">`, dentalCSS, html.EscapeString(code))
	elements := dentalElements(code)
	list := false
	for i, b := range blocks {
		e := elements[i]
		if list && !e.List {
			out.WriteString(`</ul>`)
			list = false
		}
		if e.List && !list {
			out.WriteString(`<ul>`)
			list = true
		}
		if b.Paragraph != nil {
			if i+1 < len(elements) && elements[i+1].Kind == "tbl" && e.Style == "Heading2" {
				continue
			}
			tag := "p"
			if i == 0 {
				tag = "h2"
			} else if e.Style == "Heading2" {
				tag = "h3"
			} else if e.List {
				tag = "li"
			}
			class := ""
			if e.D == 909 || e.D == 1040 {
				class = "dental-warning"
			}
			if i == 0 {
				out.WriteString(`<div class="dental-intro">`)
			}
			fmt.Fprintf(&out, `<%s class="%s" data-source="%s">%s</%s>`, tag, class, html.EscapeString(b.Source), readerRuns(*b.Paragraph), tag)
			if e.D == 909 || e.D == 1047 {
				out.WriteString(`</div>`)
			}
			if i == 0 && gap != "" && gap != dentalRecordGap(code) {
				fmt.Fprintf(&out, `<p class="dental-record-gap">%s</p>`, html.EscapeString(gap))
			}
			if e.D == 899 || e.D == 1032 {
				out.WriteString(`</div>`)
			}
			continue
		}
		class := "dental-reference"
		if b.Table.Writable {
			class = "dental-writing"
		}
		if e.Table == 52 || e.Table == 67 {
			out.WriteString(`<div class="dental-record-end">`)
		}
		fmt.Fprintf(&out, `<table class="%s" data-source="%s"><thead>`, class, html.EscapeString(b.Source))
		fmt.Fprintf(&out, `<tr><th class="dental-table-context" colspan="%d"><h3 data-source="%s">%s</h3>`, len(b.Table.Rows[0]), html.EscapeString(blocks[i-1].Source), readerRuns(*blocks[i-1].Paragraph))
		qualifier := 0
		if e.Table == 50 || e.Table == 51 {
			qualifier = 900
		}
		if e.Table == 64 {
			qualifier = 1040
		}
		for _, original := range dentalSource.Blocks {
			if original.D == qualifier {
				fmt.Fprintf(&out, `<p data-source="%sD%d">%s</p>`, dentalSourcePrefix, qualifier, html.EscapeString(original.Text))
			}
		}
		out.WriteString(`</th></tr><tr>`)
		for _, cell := range b.Table.Rows[0] {
			fmt.Fprintf(&out, `<th scope="col">%s</th>`, html.EscapeString(cell))
		}
		out.WriteString(`</tr></thead><tbody>`)
		for _, row := range b.Table.Rows[1:] {
			out.WriteString(`<tr>`)
			for _, cell := range row {
				fmt.Fprintf(&out, `<td>%s</td>`, html.EscapeString(cell))
			}
			out.WriteString(`</tr>`)
		}
		out.WriteString(`</tbody></table>`)
	}
	if list {
		out.WriteString(`</ul>`)
	}
	out.WriteString(`</section>`)
	return out.String()
}

func readerDentalSource(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, other := dentalParts(m.Content)
	if dentalTitle(m.Code) == "" || len(source) == 0 {
		return false
	}
	var retained []bookdocx.Block
	gap := ""
	for _, b := range other {
		if b.Source == dentalRecordSource+m.Code {
			gap = parentBook2Runs(b.Paragraph.Runs)
		} else {
			retained = append(retained, b)
		}
	}
	out.WriteString(dentalBody(m.Code, source, gap))
	if len(retained) > 0 {
		out.WriteString(`<table class="reader-context"><tbody>`)
		readerBlocks(out, retained, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	return true
}

func dentalSection(code string) Section {
	return Section{BlockID: code, TemplateID: dentalTemplate, Title: dentalTitle(code), Purpose: dentalRecordGap(code), StartsPart: true}
}

func exactDentalSection(section Section) bool {
	expected := dentalSection(section.BlockID)
	expected.RecipeHold = section.RecipeHold
	return dentalTitle(section.BlockID) != "" && reflect.DeepEqual(section, expected)
}

func parentLegacyDentalSource(model any, language string, required bool) (any, error) {
	var b Book1
	switch value := model.(type) {
	case Book1:
		b = value
	case *Book1:
		b = *value
	default:
		return model, nil
	}
	if b.Metadata.Language != language {
		return nil, fmt.Errorf("legacy dental source language does not match generation context")
	}
	seen := map[string]bool{}
	for _, section := range b.Sections {
		if section.TemplateID != dentalTemplate {
			continue
		}
		if b.Metadata.Language != "en" || !exactDentalSection(section) || seen[section.BlockID] {
			return nil, fmt.Errorf("legacy dental source section identity changed")
		}
		seen[section.BlockID] = true
	}
	if !required {
		if len(seen) != 0 && len(seen) != 2 {
			return nil, fmt.Errorf("legacy dental source section is incomplete")
		}
		return model, nil
	}
	if b.Metadata.Language != "en" {
		return nil, fmt.Errorf("dental guidance and forms lack a source-approved localized gap")
	}
	sections := append([]Section(nil), b.Sections...)
	at := len(sections)
	for i, section := range sections {
		if section.BlockID == "B1-026" {
			at = i + 1
		}
	}
	var added []Section
	for _, code := range []string{"B1-42", "B1-45"} {
		found := false
		for _, section := range sections {
			found = found || section.TemplateID == dentalTemplate && section.BlockID == code
		}
		if !found {
			added = append(added, dentalSection(code))
		}
	}
	b.Sections = append(append(append([]Section(nil), sections[:at]...), added...), sections[at:]...)
	verified := map[string]bool{}
	for _, section := range b.Sections {
		if section.TemplateID == dentalTemplate {
			if !exactDentalSection(section) || verified[section.BlockID] {
				return nil, fmt.Errorf("legacy dental source section identity changed")
			}
			verified[section.BlockID] = true
		}
	}
	if !verified["B1-42"] || !verified["B1-45"] {
		return nil, fmt.Errorf("required legacy dental source is absent")
	}
	return b, nil
}

func legacyDentalSource(section Section) (template.HTML, error) {
	if !exactDentalSection(section) {
		return "", fmt.Errorf("legacy dental source section identity changed")
	}
	return template.HTML(dentalBody(section.BlockID, dentalBlocks(section.BlockID), section.Purpose)), nil
}
