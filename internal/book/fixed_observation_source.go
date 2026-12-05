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
	"github.com/madamgy/recipie/internal/bookmasters"
)

const observationWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const observationArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const observationSourcePrefix = "supplied-word/observation/" + observationWordSHA + "/word/document.xml/"
const observationReferenceGap = "The numerical reference table and its interpretation notes are not included pending source review."
const observationInputGap = "The input does not include dated stool, urine or toilet observations. The record below is blank."

//go:embed assets/fixed-observation-source.json
var observationSourceJSON []byte

type observationElement struct {
	D, Table          int
	Kind, Text, Style string
	Runs              []bookdocx.Run
	Rows              [][]string
}

var observationSource = func() []observationElement {
	var source struct {
		Archive string `json:"archive_sha256"`
		Member  string `json:"member_sha256"`
		Blocks  []observationElement
	}
	if fmt.Sprintf("%x", sha256.Sum256(observationSourceJSON)) != "818fbfa6407b975a3c8aab2775f478d45d6022e94d646f684ece47f9f89d1b46" {
		panic("fixed observation source identity mismatch")
	}
	if err := json.Unmarshal(observationSourceJSON, &source); err != nil || source.Archive != observationArchiveSHA || source.Member != observationWordSHA || len(source.Blocks) != 36 {
		panic("fixed observation source structure mismatch")
	}
	return source.Blocks
}()

func observationBlocks(module string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, e := range observationSource {
		if module == "B1-09" {
			if e.D == 196 {
				blocks = append(blocks, nativeAbsentText("B1-09", observationReferenceGap))
			}
			if e.D < 189 || e.D > 213 || e.D >= 196 && e.D <= 200 {
				continue
			}
		} else if module != "B1-39" || e.D < 873 || e.D > 877 {
			continue
		}
		b := bookdocx.Block{Source: observationSourcePrefix + "D" + strconv.Itoa(e.D)}
		if e.Kind == "tbl" {
			b.Source += "/T" + strconv.Itoa(e.Table)
			b.Table = &bookdocx.Table{Header: true, Writable: module == "B1-39"}
			for _, row := range e.Rows {
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		} else {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), e.Runs...)}
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func (n *NativeSet) nativeObservationSource() {
	for _, code := range []string{"B1-09", "B1-39"} {
		if n.Books[0].Language != "en" {
			n.Omissions[0] = append(n.Omissions[0], code+": exact supplied measurement guidance and observation forms are available only in English; no translated source is bound.")
			continue
		}
		m, ok := n.Books[0].Modules[code]
		if !ok || m.Suppressed {
			n.Omissions[0] = append(n.Omissions[0], code+": fixed observation source destination is unavailable.")
			continue
		}
		present := false
		for _, b := range m.Blocks {
			present = present || strings.HasPrefix(b.Source, observationSourcePrefix)
		}
		if present {
			continue
		}
		if code == "B1-39" && m.Gap == "No dated stool, urine or toilet observations were recorded. Observation cells remain blank." {
			m.Gap = observationInputGap
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeGapBlock(code, m.Gap))
			m.Gap = ""
		}
		for _, b := range observationBlocks(code) {
			owner := nativeFallbackOwner{Source: "supplied-word/" + code, Revision: observationWordSHA, ArchiveSHA256: observationArchiveSHA, MemberSHA256: observationWordSHA, Field: b.Source}
			if b.Source == "" {
				owner = nativeFallbackOwner{Source: "builder/source-omission", Revision: nativeContentHash([]bookdocx.Block{b}), Field: code + "/D196..200"}
			}
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), owner, true)
			m.Blocks = append(m.Blocks, b)
		}
		if code == "B1-09" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+observationReferenceGap+" Source D196..200/T7 retained without release.")
		}
		n.Books[0].Modules[code] = m
	}
}

func validateObservationSource(d bookdocx.ReaderDocument, options ReaderOptions) error {
	if err := validateCalculatedGrowth(d, options); err != nil {
		return err
	}
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if err := validateObservationClaimLocations(d); err != nil {
		return err
	}
	seen := map[string]bool{}
	claimed := observationSourceClaimed(d)
	modules := map[string]bookdocx.Module{}
	moduleTitles := map[string][]bookdocx.ReaderParagraph{}
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		if m.Code == "B1-09" || m.Code == "B1-39" {
			if _, duplicate := modules[m.Code]; duplicate {
				return fmt.Errorf("duplicate fixed observation destination %s", m.Code)
			}
			modules[m.Code] = m.Content
			moduleTitles[m.Code] = m.Title
		}
		for i := 0; i < len(m.Content.Blocks); i++ {
			b := m.Content.Blocks[i]
			if !strings.HasPrefix(b.Source, observationSourcePrefix) {
				if strings.HasPrefix(b.Source, "supplied-word/observation/") {
					return fmt.Errorf("fixed observation source identity is unknown")
				}
				if (m.Code == "B1-09" || m.Code == "B1-39") && b.Source != "" && (required || claimed) && !(m.Code == "B1-09" && strings.HasPrefix(b.Source, calculatedGrowthSource)) {
					return fmt.Errorf("fixed observation source identity is unknown")
				}
				continue
			}
			want := observationBlocks(m.Code)
			if d.Book != 1 || d.Language != "en" || seen[m.Code] || len(want) == 0 || m.Content.Gap != "" || len(m.Content.Entries) != 0 || i+len(want) > len(m.Content.Blocks) || !reflect.DeepEqual(m.Content.Blocks[i:i+len(want)], want) {
				return fmt.Errorf("fixed observation source differs from its English Word binding")
			}
			seen[m.Code] = true
			i += len(want) - 1
		}
	}
	if (required || claimed) && d.Book == 1 {
		if !required && (options.ExpectedBook != 1 || options.ExpectedLanguage != "en") {
			return fmt.Errorf("claimed fixed observation source requires trusted Book 1 identity")
		}
		if options.Book1 == nil || options.Book1.Metadata.Language != d.Language {
			return fmt.Errorf("fixed observation source requires matching Book 1 language")
		}
		if options.Book1.Metadata.Language != "en" {
			return fmt.Errorf("fixed observation source and its gap have no approved translation for %s", d.Language)
		}
		if !seen["B1-09"] || !seen["B1-39"] {
			return fmt.Errorf("required fixed observation source missing")
		}
		_, meta, err := bookmasters.Read(1, "en", "v1")
		if err != nil || d.Version != "v1" || d.TemplateSHA256 != meta.SHA256 {
			return fmt.Errorf("fixed observation master identity changed")
		}
		titles, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
		if err != nil {
			return err
		}
		for _, code := range []string{"B1-09", "B1-39"} {
			title, ok := titles[code]
			if !ok || !reflect.DeepEqual(moduleTitles[code], title) || !reflect.DeepEqual(modules[code], expectedObservationModule(code, *options.Book1)) {
				return fmt.Errorf("fixed observation destination differs from trusted source for %s", code)
			}
		}
	}
	return nil
}

func validateObservationClaimLocations(d bookdocx.ReaderDocument) error {
	claim := func(source string) bool { return strings.HasPrefix(source, "supplied-word/observation/") }
	for _, node := range d.Nodes {
		if node.Paragraph != nil && claim(node.Paragraph.SourceSlot) {
			return fmt.Errorf("fixed observation claim outside source blocks")
		}
		if node.Table != nil {
			for _, row := range node.Table.Rows {
				for _, cell := range row.Cells {
					for _, paragraph := range cell {
						if claim(paragraph.SourceSlot) {
							return fmt.Errorf("fixed observation claim outside source blocks")
						}
					}
				}
			}
		}
		if node.Module == nil {
			continue
		}
		m := node.Module
		for _, title := range m.Title {
			if claim(title.SourceSlot) {
				return fmt.Errorf("fixed observation claim outside source blocks")
			}
		}
		for _, block := range m.Content.Blocks {
			if claim(block.Source) && m.Code != "B1-09" && m.Code != "B1-39" {
				return fmt.Errorf("fixed observation claim in unrelated module")
			}
		}
		for _, entry := range m.Content.Entries {
			for _, block := range entry.Blocks {
				if claim(block.Source) {
					return fmt.Errorf("fixed observation claim in unsupported entry")
				}
			}
		}
	}
	return nil
}

func observationSourceClaimed(d bookdocx.ReaderDocument) bool {
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		for _, block := range node.Module.Content.Blocks {
			if strings.HasPrefix(block.Source, "supplied-word/observation/") {
				return true
			}
		}
	}
	return false
}

func expectedObservationModule(code string, b Book1) bookdocx.Module {
	var blocks []bookdocx.Block
	if code == "B1-09" {
		for _, section := range b.Sections {
			if section.BlockID == "B1-003" {
				blocks = nativeSection(section)
			}
		}
		if len(blocks) == 0 {
			blocks = []bookdocx.Block{nativeGapBlock(code, "No applicable provider content was assembled from B1-003 for this child's recorded age and profile.")}
		}
		blocks = append(blocks, calculatedGrowthBlocks(b)...)
	} else {
		blocks = []bookdocx.Block{nativeAbsentText("B1-39", observationInputGap)}
	}
	return bookdocx.Module{Blocks: append(blocks, observationBlocks(code)...)}
}

func validatePreparedObservationSource(d bookdocx.ReaderDocument, options ReaderOptions, rawClaim bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if err := validateObservationClaimLocations(d); err != nil {
		return err
	}
	claimed := rawClaim || observationSourceClaimed(d)
	if d.Book != 1 {
		if claimed {
			return fmt.Errorf("fixed observation claim changed book identity")
		}
		return nil
	}
	if !required && !claimed {
		return validateObservationSource(d, options)
	}
	if !required && options.ExpectedBook != 1 {
		return fmt.Errorf("claimed prepared fixed observation source requires trusted Book 1 identity")
	}
	if options.Book1 == nil || options.ExpectedLanguage != "en" || d.Language != "en" || d.Version != "v1" {
		return fmt.Errorf("prepared fixed observation source context is unavailable")
	}
	titles, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
	if err != nil {
		return err
	}
	_, meta, err := bookmasters.Read(1, "en", "v1")
	if err != nil || d.TemplateSHA256 != meta.SHA256 {
		return fmt.Errorf("prepared fixed observation master identity changed")
	}
	trusted := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en", Version: "v1", TemplateSHA256: meta.SHA256}}
	for i := 1; i <= 63; i++ {
		code := fmt.Sprintf("B1-%02d", i)
		if code == "B1-53" {
			continue
		}
		title, ok := titles[code]
		if !ok {
			return fmt.Errorf("fixed observation master title missing for %s", code)
		}
		m := &bookdocx.ReaderModule{Code: code, Title: title}
		if code == "B1-09" || code == "B1-39" {
			m.Content = expectedObservationModule(code, *options.Book1)
		}
		trusted.Nodes = append(trusted.Nodes, bookdocx.ReaderNode{Module: m})
	}
	trusted, err = PrepareParentReader(specialCareExpectedRows(trusted, options), options)
	if err != nil {
		return fmt.Errorf("prepare fixed observation expectation: %w", err)
	}
	want := map[string]bookdocx.ReaderModule{}
	for _, node := range trusted.Nodes {
		if node.Module != nil && (node.Module.Code == "B1-09" || node.Module.Code == "B1-39") {
			want[node.Module.Code] = *node.Module
		}
	}
	seen := map[string]bool{}
	for _, node := range d.Nodes {
		if node.Module == nil || (node.Module.Code != "B1-09" && node.Module.Code != "B1-39") {
			continue
		}
		code := node.Module.Code
		if seen[code] || !reflect.DeepEqual(node.Module.Title, want[code].Title) || !reflect.DeepEqual(node.Module.Content, want[code].Content) {
			return fmt.Errorf("prepared fixed observation destination differs from trusted source for %s", code)
		}
		seen[code] = true
	}
	if !seen["B1-09"] || !seen["B1-39"] {
		return fmt.Errorf("prepared fixed observation destination missing")
	}
	return nil
}

type ObservationSourceAudit struct {
	Contract     Book1SourceContract `json:"contract"`
	Phase        string              `json:"phase"`
	ExpectedBook int                 `json:"expected_book"`
	Language     string              `json:"language"`
	WordSHA      string              `json:"word_sha256,omitempty"`
	AssetSHA     string              `json:"asset_sha256,omitempty"`
	Expected     []string            `json:"expected,omitempty"`
	Effective    []string            `json:"effective,omitempty"`
	Gaps         []string            `json:"gaps,omitempty"`
	Held         bool                `json:"held"`
}

func PreparedObservationSource(d bookdocx.ReaderDocument, options ReaderOptions) (ObservationSourceAudit, error) {
	var audit ObservationSourceAudit
	if err := validateReaderIdentity(d.Book, d.Language, options); err != nil {
		return audit, err
	}
	if d.Book != 1 {
		return audit, fmt.Errorf("observation source audit requires Book 1")
	}
	if err := validatePreparedObservationSource(d, options, false); err != nil {
		return audit, err
	}
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return audit, err
	}
	audit.Contract, audit.ExpectedBook, audit.Language = options.Book1SourceContract, options.ExpectedBook, d.Language
	audit.Phase = "prepared-only"
	if options.Book1 != nil {
		audit.Held = options.Book1.RecipeHold != nil
	}
	if required || observationSourceClaimed(d) {
		audit.WordSHA = observationWordSHA
		audit.AssetSHA = fmt.Sprintf("%x", sha256.Sum256(observationSourceJSON))
		audit.Expected = []string{"B1-09", "B1-39"}
		audit.Effective = []string{"B1-09", "B1-39"}
		audit.Gaps = []string{observationReferenceGap, observationInputGap}
	}
	return audit, nil
}

func PreparedObservationSourceFromRaw(raw, prepared bookdocx.ReaderDocument, options ReaderOptions) (ObservationSourceAudit, error) {
	if raw.Book != 1 || prepared.Book != raw.Book || prepared.Language != raw.Language || prepared.Version != raw.Version || prepared.TemplateSHA256 != raw.TemplateSHA256 {
		return ObservationSourceAudit{}, fmt.Errorf("observation audit raw and prepared identity differs")
	}
	if err := validateReaderIdentity(raw.Book, raw.Language, options); err != nil {
		return ObservationSourceAudit{}, err
	}
	if err := validateObservationSource(raw, options); err != nil {
		return ObservationSourceAudit{}, err
	}
	if err := validatePreparedObservationSource(prepared, options, observationSourceClaimed(raw)); err != nil {
		return ObservationSourceAudit{}, err
	}
	audit, err := PreparedObservationSource(prepared, options)
	if err != nil {
		return ObservationSourceAudit{}, err
	}
	audit.Phase = "raw-and-prepared"
	return audit, nil
}

func validateLegacyObservationSources(data any, required bool) error {
	var b Book1
	switch v := data.(type) {
	case Book1:
		b = v
	case *Book1:
		if v == nil {
			return nil
		}
		b = *v
	default:
		return nil
	}
	if required && b.Metadata.Language != "en" {
		return fmt.Errorf("fixed observation source and its gap have no approved translation for %s", b.Metadata.Language)
	}
	seen := map[string]bool{}
	for _, s := range b.Sections {
		if s.TemplateID != "B1-OBSERVATION-SOURCE-01" {
			continue
		}
		title := map[string]string{"B1-09": "ANTHROPOMETRY", "B1-39": "Bowel and urinary records"}[s.BlockID]
		want := Section{BlockID: s.BlockID, TemplateID: "B1-OBSERVATION-SOURCE-01", Title: title, RecipeHold: b.RecipeHold}
		if b.Metadata.Language != "en" || title == "" || seen[s.BlockID] || !reflect.DeepEqual(s, want) {
			return fmt.Errorf("invalid legacy fixed observation source section")
		}
		seen[s.BlockID] = true
	}
	return nil
}

func parentLegacyObservationSources(data any) any {
	switch b := data.(type) {
	case *Book1:
		return parentLegacyObservationSources(*b)
	case Book1:
		if b.Metadata.Language != "en" {
			return b
		}
		sections := append([]Section(nil), b.Sections...)
		for _, spec := range []struct {
			code, title, anchor string
			after               bool
		}{
			{"B1-09", "ANTHROPOMETRY", "B1-003", false},
			{"B1-39", "Bowel and urinary records", "B1-023", true},
		} {
			present, position := false, len(sections)
			for i, s := range sections {
				present = present || s.TemplateID == "B1-OBSERVATION-SOURCE-01" && s.BlockID == spec.code
				if s.BlockID == spec.anchor {
					position = i
					if spec.after {
						position++
					}
				} else if spec.code == "B1-39" && position == len(sections) && s.BlockID == "B1-024" {
					position = i
				}
			}
			if present {
				continue
			}
			source := Section{BlockID: spec.code, TemplateID: "B1-OBSERVATION-SOURCE-01", Title: spec.title, RecipeHold: b.RecipeHold}
			sections = append(sections, Section{})
			copy(sections[position+1:], sections[position:])
			sections[position] = source
		}
		b.Sections = sections
		return b
	}
	return data
}

func legacyObservationHTML(code string) template.HTML {
	blocks := observationBlocks(code)
	var out strings.Builder
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if b.DisplayOmitted() {
			continue
		}
		if content, count := observationDisplay(blocks[i:]); count > 0 {
			out.WriteString(content)
			i += count - 1
		} else if b.Paragraph != nil {
			out.WriteString("<p>" + readerRuns(*b.Paragraph) + "</p>")
		} else if b.Table != nil {
			out.WriteString(readerTable(*b.Table))
		}
	}
	return template.HTML(out.String())
}

func observationFormPair(blocks []bookdocx.Block) bool {
	if len(blocks) < 2 || blocks[0].Paragraph == nil || blocks[1].Table == nil {
		return false
	}
	return blocks[0].Source == observationSourcePrefix+"D874" && blocks[1].Source == observationSourcePrefix+"D875/T47" || blocks[0].Source == observationSourcePrefix+"D876" && blocks[1].Source == observationSourcePrefix+"D877/T48"
}

func observationDisplay(blocks []bookdocx.Block) (string, int) {
	if len(blocks) == 0 {
		return "", 0
	}
	if observationFormPair(blocks) {
		table := *blocks[1].Table
		if strings.HasSuffix(blocks[1].Source, "/T48") {
			table.Widths = []int{10, 18, 17, 21, 18, 16}
		}
		return readerWritingTable(table, *blocks[0].Paragraph), 2
	}
	if len(blocks) >= 2 && blocks[0].Source == observationSourcePrefix+"D201" && blocks[1].Source == observationSourcePrefix+"D202/T8" {
		var out strings.Builder
		out.WriteString(`<table class="reader-data observation-methods"><colgroup><col style="width:25%"><col style="width:60%"><col style="width:15%"></colgroup><thead>`)
		out.WriteString(`<tr><th colspan="3" scope="colgroup" style="text-transform:none;letter-spacing:normal">` + readerRuns(*blocks[0].Paragraph) + `</th></tr><tr>`)
		for _, cell := range blocks[1].Table.Rows[0] {
			out.WriteString(`<th scope="col" style="text-transform:none;letter-spacing:normal">` + html.EscapeString(cell) + `</th>`)
		}
		out.WriteString(`</tr></thead><tbody>`)
		for _, row := range blocks[1].Table.Rows[1:] {
			out.WriteString(`<tr>`)
			for _, cell := range row {
				out.WriteString(`<td>` + html.EscapeString(cell) + `</td>`)
			}
			out.WriteString(`</tr>`)
		}
		out.WriteString(`</tbody></table>`)
		return out.String(), 2
	}
	for _, span := range [][2]int{{189, 190}, {203, 205}, {206, 213}} {
		count := span[1] - span[0] + 1
		if len(blocks) < count || blocks[0].Source != observationSourcePrefix+"D"+strconv.Itoa(span[0]) {
			continue
		}
		var out strings.Builder
		out.WriteString(`<div style="break-inside:avoid">`)
		for i := 0; i < count; i++ {
			if blocks[i].Source != observationSourcePrefix+"D"+strconv.Itoa(span[0]+i) || blocks[i].Paragraph == nil {
				return "", 0
			}
			out.WriteString(`<p>` + readerRuns(*blocks[i].Paragraph) + `</p>`)
		}
		out.WriteString(`</div>`)
		return out.String(), count
	}
	return "", 0
}
