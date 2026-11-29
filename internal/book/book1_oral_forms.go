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

const oralWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const oralArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const oralXMLSHA = "adfd2cf61caee3ab553f8dcde2ab1d8b28310767ba216f8e7ea1073ef7a113e7"
const oralAssetSHA = "009ca614247e643149902f917bafd18541573144318ddfe2aff9b9a8adde59fb"
const oralPrefix = "supplied-word/oral-care/" + oralWordSHA + "/word/document.xml/"
const oralTemplate = "B1-ORAL-FORMS-SOURCE"
const oralGap = "These forms contain no recorded personal observations, checks or recommendations."
const oralHeldScope = "General oral-health reference; these pages do not establish a child-specific feeding plan or swallowing clearance."

//go:embed assets/oral-care-forms.json
var oralSourceJSON []byte

type oralElement struct {
	D, Table          int
	Kind, Text, Style string
	List              bool
	Runs              []bookdocx.Run
	Rows              [][]string
}
type oralSourceDocument struct {
	ArchiveSHA string `json:"archive_sha256"`
	MemberSHA  string `json:"member_sha256"`
	XMLSHA     string `json:"document_xml_sha256"`
	Blocks     []oralElement
}

func loadOralSource(data []byte) (oralSourceDocument, error) {
	var s oralSourceDocument
	if fmt.Sprintf("%x", sha256.Sum256(data)) != oralAssetSHA {
		return s, fmt.Errorf("oral source asset identity changed")
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.ArchiveSHA != oralArchiveSHA || s.MemberSHA != oralWordSHA || s.XMLSHA != oralXMLSHA || len(s.Blocks) != 99 {
		return s, fmt.Errorf("oral source structure changed")
	}
	return s, nil
}

var oralSource = func() oralSourceDocument {
	s, e := loadOralSource(oralSourceJSON)
	if e != nil {
		panic(e)
	}
	return s
}()

func oralTitle(code string) string {
	switch code {
	case "B1-43":
		return "Brushing and Fluoride"
	case "B1-44":
		return "Diet and Caries Prevention"
	case "B1-46":
		return "Oral Warning Signs"
	}
	return ""
}
func oralElements(code string) []oralElement {
	var out []oralElement
	for _, e := range oralSource.Blocks {
		if code == "B1-43" && e.D >= 930 && e.D <= 963 || code == "B1-44" && e.D >= 966 && e.D <= 995 || code == "B1-46" && e.D >= 1058 && e.D <= 1092 {
			out = append(out, e)
		}
	}
	return out
}
func oralBlocks(code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, e := range oralElements(code) {
		b := bookdocx.Block{Source: oralPrefix + "D" + strconv.Itoa(e.D)}
		if e.Kind == "tbl" {
			b.Source += "/T" + strconv.Itoa(e.Table)
			b.Table = &bookdocx.Table{Header: true, Writable: e.Table == 55 || e.Table == 57 || e.Table == 60 || e.Table == 61 || e.Table == 70 || e.Table == 71}
			for _, row := range e.Rows {
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		} else {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), e.Runs...)}
			if (e.D == 930 && e.Text == "B1-43 | Brushing and Fluoride") || (e.D == 966 && e.Text == "B1-44 | Diet and Caries Prevention") || (e.D == 1058 && e.Text == "B1-46 | Oral Warning Signs") {
				b.Paragraph.Runs = []bookdocx.Run{{Text: oralTitle(code), Bold: true}}
			}
			if e.D == 1077 && e.Text == `<text weight="semibold">Seek urgent dental assessment for:</text>` {
				b.Paragraph.Runs = []bookdocx.Run{{Text: "Seek urgent dental assessment for:", Bold: true}}
			} else if e.D == 1083 && e.Text == `<text weight="semibold">Seek emergency medical care immediately for:</text>` {
				b.Paragraph.Runs = []bookdocx.Run{{Text: "Seek emergency medical care immediately for:", Bold: true}}
			}
		}
		blocks = append(blocks, b)
	}
	return blocks
}
func (n *NativeSet) nativeOralCareForms(set Set) {
	if n.Books[0].Language != "en" {
		for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
			if m, ok := n.Books[0].Modules[code]; ok && !m.Suppressed {
				n.Omissions[0] = append(n.Omissions[0], code+": exact supplied oral-care content is available only in English; no translated source is bound.")
			}
		}
		return
	}
	for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
		m, ok := n.Books[0].Modules[code]
		if !ok || m.Suppressed {
			continue
		}
		present := false
		for _, b := range m.Blocks {
			if strings.HasPrefix(b.Source, oralPrefix) {
				present = true
			}
		}
		if present {
			continue
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeText(m.Gap))
			m.Gap = ""
		}
		marker := nativeOralMarker()
		m.Blocks = append(m.Blocks, marker)
		if code == "B1-44" && set.Book1.RecipeHold != nil {
			scope := nativeOralScope()
			m.Blocks = append(m.Blocks, scope)
		}
		for _, b := range oralBlocks(code) {
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/" + code, Revision: oralWordSHA, ArchiveSHA256: oralArchiveSHA, MemberSHA256: oralWordSHA, Field: b.Source}, true)
			m.Blocks = append(m.Blocks, b)
		}
		n.Books[0].Modules[code] = m
	}
}
func oralParts(m bookdocx.Module) (source, other []bookdocx.Block) {
	for _, b := range m.Blocks {
		if strings.HasPrefix(b.Source, "supplied-word/oral-care/") {
			source = append(source, b)
		} else {
			other = append(other, b)
		}
	}
	return
}

func oralSourceClaimed(doc bookdocx.ReaderDocument) bool {
	claimed := func(blocks []bookdocx.Block) bool {
		for _, b := range blocks {
			if strings.HasPrefix(b.Source, "supplied-word/oral-care/") || reflect.DeepEqual(b, nativeOralMarker()) || reflect.DeepEqual(b, nativeOralScope()) {
				return true
			}
		}
		return false
	}
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		if claimed(node.Module.Content.Blocks) {
			return true
		}
		for _, entry := range node.Module.Content.Entries {
			if claimed(entry.Blocks) {
				return true
			}
		}
	}
	return false
}

func validateOralCareForms(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if !required && oralSourceClaimed(doc) {
		return fmt.Errorf("oral source claim requires current source contract")
	}
	if required {
		if options.ExpectedBook != doc.Book || options.ExpectedLanguage != doc.Language || options.ExpectedBook < 1 || options.ExpectedBook > 2 || options.ExpectedLanguage == "" {
			return fmt.Errorf("oral source document identity differs from generation context")
		}
		if options.ExpectedBook == 1 {
			if options.Book1 == nil {
				return fmt.Errorf("oral source requires generation context")
			}
			if options.ExpectedLanguage != options.Book1.Metadata.Language {
				return fmt.Errorf("oral source language differs from generation context")
			}
			if err := ValidateBook1SourceLanguage(options.ExpectedLanguage); err != nil {
				return err
			}
			if doc.Version != "v1" || doc.TemplateSHA256 != parentBook1MasterSHA {
				return fmt.Errorf("oral source reader master changed")
			}
		}
	}
	var titles map[string][]bookdocx.ReaderParagraph
	if required && options.ExpectedBook == 1 {
		titles, err = bookdocx.ModuleTitleParagraphs(1, options.ExpectedLanguage, doc.Version)
		if err != nil {
			return fmt.Errorf("oral source master titles: %w", err)
		}
	}
	seen := map[string]bool{}
	destinations := map[string]bool{}
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil {
			continue
		}
		if oralTitle(m.Code) != "" {
			if destinations[m.Code] {
				return fmt.Errorf("duplicate oral destination")
			}
			destinations[m.Code] = true
			if required && options.ExpectedBook == 1 {
				title, ok := titles[m.Code]
				if !ok || !reflect.DeepEqual(m.Title, title) {
					return fmt.Errorf("oral source master title changed at %s", m.Code)
				}
			}
		}
		source, other := oralParts(m.Content)
		marker := 0
		scopes := 0
		for _, b := range other {
			if reflect.DeepEqual(b, nativeOralScope()) {
				scopes++
			}
			if reflect.DeepEqual(b, nativeOralMarker()) {
				marker++
			}
			if oralTitle(m.Code) != "" && b.Source != "" {
				return fmt.Errorf("oral source identity unknown")
			}
		}
		if len(source) == 0 && marker == 0 {
			continue
		}
		if seen[m.Code] || doc.Book != 1 || doc.Language != "en" || oralTitle(m.Code) == "" || m.Content.Suppressed || len(m.Content.Entries) != 0 || marker != 1 || !reflect.DeepEqual(source, oralBlocks(m.Code)) {
			return fmt.Errorf("oral source differs from fixed English Book 1 binding")
		}
		if required {
			expected := oralProviderBlocks(*options.Book1)
			expected = append(expected, nativeOralMarker())
			if m.Code == "B1-44" && options.Book1.RecipeHold != nil {
				expected = append(expected, nativeOralScope())
			}
			expected = append(expected, oralBlocks(m.Code)...)
			if m.Content.Gap != "" || !reflect.DeepEqual(m.Content.Blocks, expected) {
				return fmt.Errorf("oral provider or source projection differs at %s", m.Code)
			}
		}
		wantScope := 0
		if m.Code == "B1-44" && options.Book1 != nil && options.Book1.RecipeHold != nil {
			wantScope = 1
		}
		if scopes != wantScope {
			return fmt.Errorf("oral held scope missing or unexpected")
		}
		seen[m.Code] = true
	}
	if doc.Book == 1 && required {
		if err := ValidateBook1SourceLanguage(options.Book1.Metadata.Language); err != nil {
			return err
		}
		for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
			if !destinations[code] || !seen[code] {
				return fmt.Errorf("oral source missing from %s", code)
			}
		}
	} else if len(seen) > 0 {
		for code := range destinations {
			if !seen[code] {
				return fmt.Errorf("oral source missing from %s", code)
			}
		}
	}
	return nil
}

func oralProviderBlocks(b Book1) []bookdocx.Block {
	var section Section
	for _, candidate := range b.Sections {
		if candidate.BlockID == "B1-026" {
			section = candidate
		}
	}
	blocks := nativeSection(section)
	if len(blocks) == 0 {
		return []bookdocx.Block{nativeText("No applicable provider content was assembled from B1-026 for this child's recorded age and profile.")}
	}
	return blocks
}
func validatePreparedOralCareForms(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if !required {
		if oralSourceClaimed(doc) {
			return fmt.Errorf("prepared oral source claim requires current source contract")
		}
		return nil
	}
	if options.ExpectedBook != 1 {
		return nil
	}
	if doc.Book != 1 || doc.Language != options.ExpectedLanguage || doc.Version != "v1" || doc.TemplateSHA256 != parentBook1MasterSHA || options.Book1 == nil || options.Book1.Metadata.Language != "en" {
		return fmt.Errorf("prepared oral source context changed")
	}
	labels, err := newParentLabels(options)
	if err != nil {
		return err
	}
	paired, err := bookdocx.ModuleTitles(2, doc.Language, doc.Version)
	if err != nil {
		return err
	}
	for code, title := range paired {
		labels.add(code, title)
	}
	own, err := bookdocx.ModuleTitles(1, doc.Language, doc.Version)
	if err != nil {
		return err
	}
	for code, title := range own {
		labels.add(code, title)
	}
	masterTitles, err := bookdocx.ModuleTitleParagraphs(1, doc.Language, doc.Version)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil || oralTitle(m.Code) == "" {
			continue
		}
		if seen[m.Code] {
			return fmt.Errorf("duplicate prepared oral module")
		}
		seen[m.Code] = true
		title, ok := masterTitles[m.Code]
		if !ok {
			return fmt.Errorf("prepared oral master title missing at %s", m.Code)
		}
		for pi := range title {
			for ri := range title[pi].Runs {
				title[pi].Runs[ri].Text, err = labels.clean(title[pi].Runs[ri].Text, title[pi].SourceSlot)
				if err != nil {
					return fmt.Errorf("prepare oral master title at %s: %w", m.Code, err)
				}
			}
		}
		if !reflect.DeepEqual(m.Title, title) {
			return fmt.Errorf("prepared oral master title changed at %s", m.Code)
		}
		expected := oralProviderBlocks(*options.Book1)
		expected = append(expected, nativeOralMarker())
		if m.Code == "B1-44" && options.Book1.RecipeHold != nil {
			expected = append(expected, nativeOralScope())
		}
		expected = append(expected, oralBlocks(m.Code)...)
		expected, err = parentBlocks(expected, labels, parentSourceOptions(options), m.Code, "", doc.Language)
		if err != nil {
			return err
		}
		if m.Content.Gap != "" || len(m.Content.Entries) != 0 || !reflect.DeepEqual(m.Content.Blocks, expected) {
			return fmt.Errorf("prepared oral source or provider differs at %s", m.Code)
		}
	}
	for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
		if !seen[code] {
			return fmt.Errorf("prepared oral module missing at %s", code)
		}
	}
	return nil
}
func nativeOralScope() bookdocx.Block {
	b := nativeText(oralHeldScope)
	return b
}
func nativeOralMarker() bookdocx.Block {
	b := nativeText(oralGap)
	return b
}

const oralCSS = `.oral-source table{width:100%;table-layout:fixed;border-collapse:collapse;margin:0 0 4mm}.oral-source th,.oral-source td{border:1px solid #aaa;padding:2mm;text-align:left;vertical-align:top;overflow-wrap:break-word}.oral-source th{text-transform:none}.oral-source thead{display:table-header-group}.oral-source tr,.oral-source .oral-record-group{break-inside:avoid;page-break-inside:avoid}.oral-source .oral-writing td{height:9mm}.oral-source .oral-writing td:empty:after{content:"";display:block;border-bottom:1px solid #aaa;margin-top:5mm}.oral-source h2,.oral-source h3{break-after:avoid}.oral-source .oral-warning{border-left:2px solid #8b3a50;padding-left:3mm;break-after:avoid}.oral-source .oral-context{background:white}.oral-source .oral-context p{font-weight:normal}`

func oralBody(code string, blocks []bookdocx.Block, scope string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<style>%s</style><section class="oral-source" data-module="%s">`, oralCSS, html.EscapeString(code))
	if scope != "" {
		fmt.Fprintf(&out, `<p class="oral-held-scope">%s</p>`, html.EscapeString(scope))
	}
	fmt.Fprintf(&out, `<p class="oral-record-gap">%s</p>`, html.EscapeString(oralGap))
	elements := oralElements(code)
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
			tag := "p"
			if i == 0 {
				tag = "h2"
			} else if e.Style == "Heading2" {
				tag = "h3"
			} else if e.List {
				tag = "li"
			}
			if i+1 < len(elements) && elements[i+1].Kind == "tbl" && e.Style == "Heading2" {
				continue
			}
			content := readerRuns(*b.Paragraph)
			if i == 0 {
				content = html.EscapeString(oralTitle(code))
			}
			switch e.D {
			case 1077:
				if e.Text != `<text weight="semibold">Seek urgent dental assessment for:</text>` {
					panic("oral urgent heading changed")
				}
				content = "<strong>Seek urgent dental assessment for:</strong>"
			case 1083:
				if e.Text != `<text weight="semibold">Seek emergency medical care immediately for:</text>` {
					panic("oral emergency heading changed")
				}
				content = "<strong>Seek emergency medical care immediately for:</strong>"
			}
			class := ""
			if e.D == 984 || e.D == 990 || e.D == 1067 || e.D == 1077 || e.D == 1083 {
				class = "oral-warning"
			}
			fmt.Fprintf(&out, `<%s class="%s" data-source="%s">%s</%s>`, tag, class, html.EscapeString(b.Source), content, tag)
			continue
		}
		class := "oral-reference"
		if b.Table.Writable {
			class = "oral-writing"
		}
		fmt.Fprintf(&out, `<table class="%s" data-source="%s"><thead>`, class, html.EscapeString(b.Source))
		heading := -1
		if i > 0 && elements[i-1].Style == "Heading2" {
			heading = i - 1
		}
		if e.Table == 54 || e.Table == 69 {
			for j, candidate := range elements {
				if e.Table == 54 && candidate.D == 934 || e.Table == 69 && candidate.D == 1064 {
					heading = j
					break
				}
			}
		}
		if heading >= 0 {
			fmt.Fprintf(&out, `<tr><th class="oral-context" colspan="%d"><h3>%s</h3>`, len(b.Table.Rows[0]), readerRuns(*blocks[heading].Paragraph))
			if code == "B1-44" && scope != "" {
				fmt.Fprintf(&out, `<p class="oral-held-scope">%s</p>`, html.EscapeString(scope))
			}
			if b.Table.Writable {
				fmt.Fprintf(&out, `<p>%s</p>`, html.EscapeString(oralGap))
			}
			qualifiers := map[int][]int{58: {972}, 68: {1060}}
			for _, d := range qualifiers[e.Table] {
				for _, q := range oralSource.Blocks {
					if q.D == d {
						fmt.Fprintf(&out, `<p>%s</p>`, html.EscapeString(q.Text))
					}
				}
			}
			out.WriteString(`</th></tr>`)
		}
		out.WriteString(`<tr>`)
		for _, cell := range b.Table.Rows[0] {
			fmt.Fprintf(&out, `<th scope="col">%s</th>`, html.EscapeString(cell))
		}
		out.WriteString(`</tr></thead>`)
		rowQualifiers := map[int][]int{54: {937, 953}, 59: {984, 986}, 69: {1065, 1067}}
		for _, row := range b.Table.Rows[1:] {
			out.WriteString(`<tbody class="oral-record-group"><tr class="oral-data">`)
			for _, cell := range row {
				fmt.Fprintf(&out, `<td>%s</td>`, html.EscapeString(cell))
			}
			out.WriteString(`</tr>`)
			if len(rowQualifiers[e.Table]) != 0 {
				fmt.Fprintf(&out, `<tr class="oral-row-scope"><td colspan="%d">`, len(row))
				if code == "B1-44" && scope != "" {
					fmt.Fprintf(&out, `<p class="oral-held-scope">%s</p>`, html.EscapeString(scope))
				}
				for _, d := range rowQualifiers[e.Table] {
					for _, q := range oralSource.Blocks {
						if q.D == d {
							fmt.Fprintf(&out, `<p data-source="%sD%d">%s</p>`, oralPrefix, d, html.EscapeString(q.Text))
						}
					}
				}
				out.WriteString(`</td></tr>`)
			}
			out.WriteString(`</tbody>`)
		}
		out.WriteString(`</table>`)
	}
	if list {
		out.WriteString(`</ul>`)
	}
	out.WriteString(`</section>`)
	return out.String()
}
func readerOralCareForms(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, other := oralParts(m.Content)
	if oralTitle(m.Code) == "" || len(source) == 0 {
		return false
	}
	scope := ""
	var provider []bookdocx.Block
	for _, b := range other {
		if reflect.DeepEqual(b, nativeOralScope()) {
			scope = parentBook2Runs(b.Paragraph.Runs)
		} else if !reflect.DeepEqual(b, nativeOralMarker()) {
			provider = append(provider, b)
		}
	}
	out.WriteString(oralBody(m.Code, source, scope))
	if m.Content.Gap != "" {
		fmt.Fprintf(out, `<p>%s</p>`, html.EscapeString(m.Content.Gap))
	}
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context"><tbody>`)
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	return true
}
func oralSection(code string, held bool) Section {
	s := Section{BlockID: code, TemplateID: oralTemplate, Title: oralTitle(code), StartsPart: true}
	if held && code == "B1-44" {
		s.Purpose = oralHeldScope
	}
	return s
}
func exactOralSection(s Section, held bool) bool {
	want := oralSection(s.BlockID, held)
	want.RecipeHold = s.RecipeHold
	return oralTitle(s.BlockID) != "" && reflect.DeepEqual(s, want)
}
func parentLegacyOralCareForms(model any, required bool) (any, error) {
	var b Book1
	switch v := model.(type) {
	case Book1:
		b = v
	case *Book1:
		if v == nil {
			return model, nil
		}
		b = *v
	default:
		return model, nil
	}
	seen := map[string]bool{}
	for _, s := range b.Sections {
		if s.TemplateID == oralTemplate {
			if b.Metadata.Language != "en" || !exactOralSection(s, b.RecipeHold != nil) || seen[s.BlockID] {
				return nil, fmt.Errorf("legacy oral source identity changed")
			}
			seen[s.BlockID] = true
		}
	}
	if !required {
		if len(seen) != 0 {
			return nil, fmt.Errorf("legacy oral source claim requires current source contract")
		}
		return model, nil
	}
	if err := ValidateBook1SourceLanguage(b.Metadata.Language); err != nil {
		return nil, err
	}
	sections := append([]Section(nil), b.Sections...)
	at := len(sections)
	for i, s := range sections {
		if s.BlockID == "B1-026" {
			at = i + 1
		}
	}
	var added []Section
	for _, code := range []string{"B1-43", "B1-44", "B1-46"} {
		found := false
		for _, s := range sections {
			found = found || s.TemplateID == oralTemplate && s.BlockID == code
		}
		if !found {
			added = append(added, oralSection(code, b.RecipeHold != nil))
		}
	}
	b.Sections = append(append(append([]Section(nil), sections[:at]...), added...), sections[at:]...)
	return b, nil
}
func legacyOralCareForms(s Section) (template.HTML, error) {
	held := s.Purpose == oralHeldScope
	if !exactOralSection(s, held) {
		return "", fmt.Errorf("legacy oral source identity changed")
	}
	return template.HTML(oralBody(s.BlockID, oralBlocks(s.BlockID), s.Purpose)), nil
}
