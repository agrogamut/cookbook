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
	"github.com/madamgy/recipie/internal/models"
)

const book1SafetyWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const book1SafetyArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const book1SafetyXMLSHA = "adfd2cf61caee3ab553f8dcde2ab1d8b28310767ba216f8e7ea1073ef7a113e7"
const book1SafetyAssetSHA = "ce4002f59b15a91350655948db72871d1bb52d49fe099125365f2ffd58f4f717"
const book1SafetySourcePrefix = "supplied-word/book1-safety/" + book1SafetyWordSHA + "/word/document.xml/"
const book1SafetyDisplayPrefix = "presentation/book1-safety/" + book1SafetyAssetSHA + "/"
const book1SafetyScope = "General source reference. Age and texture examples do not establish this child's feeding readiness, prescribed texture or swallowing clearance. Food examples do not establish safety for a child's allergy. The checks and observations are blank forms, not recorded findings."
const book1SafetyTemperatureGap = "Source gap: the supplied hygiene reference gives a reheating temperature for certain prepared foods without identifying the food category or exact reference. A separate food-service source has a different temperature. Their applicable settings have not been reconciled, so no shared reheating temperature is established here."
const book1SafetyTemperatureAuditGap = "B1-57/D1678: Word 61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467 states 74°C for certain prepared foods without specifying category or exact reference. Separate Word b824e9bc9d8c9aaa7c2e0a78247a5cfa0ed0eeab8aa08e4f8a13a166499741e2 D861 and T13/D913 row 5 states 75°C for food service. Neither overlap nor exclusivity is established."
const book1SafetyJurisdictionGap = "Source gap: location-specific emergency number and food-labelling requirements are unavailable because the country is not available for this book."
const book1SafetyPlanScope = "Follow an allergy action plan if one has been prescribed. The blank fields do not establish whether a plan exists."
const book1SafetyLanguageGap = "The supplied food hygiene and allergy/choking references are available only in English; no translated source is bound."
const book1SafetyTemplate = "B1-SAFETY-SOURCE-01"

//go:embed assets/book1-safety-source.json
var book1SafetySourceData []byte

type book1SafetySourceBlock struct {
	Module string
	D, T   int
	Kind   string
	Text   string
	Style  string `json:"paragraph_style"`
	List   bool   `json:"list_item"`
	Runs   []bookdocx.Run
	Rows   [][]string
}

type book1SafetySourceDocument struct {
	ArchiveSHA string `json:"archive_sha256"`
	Member     string
	MemberSHA  string `json:"member_sha256"`
	XMLSHA     string `json:"document_xml_sha256"`
	Part       string
	Blocks     []book1SafetySourceBlock
}

type SafetySourceModuleAudit struct {
	Module     string `json:"module"`
	Expected   bool   `json:"expected"`
	Bound      bool   `json:"bound"`
	BodyFirst  int    `json:"body_first"`
	BodyLast   int    `json:"body_last"`
	TableFirst int    `json:"table_first"`
	TableLast  int    `json:"table_last"`
}

type SafetySourceAudit struct {
	Contract    string                    `json:"contract"`
	Book        int                       `json:"book"`
	Language    string                    `json:"language"`
	WordSHA256  string                    `json:"word_sha256"`
	AssetSHA256 string                    `json:"asset_sha256"`
	Modules     []SafetySourceModuleAudit `json:"modules"`
	Gaps        []string                  `json:"gaps,omitempty"`
}

var book1SafetySource = func() book1SafetySourceDocument {
	var source book1SafetySourceDocument
	if fmt.Sprintf("%x", sha256.Sum256(book1SafetySourceData)) != book1SafetyAssetSHA {
		panic("Book 1 safety source identity mismatch")
	}
	if err := json.Unmarshal(book1SafetySourceData, &source); err != nil || source.ArchiveSHA != book1SafetyArchiveSHA || source.MemberSHA != book1SafetyWordSHA || source.XMLSHA != book1SafetyXMLSHA || source.Part != "word/document.xml" || len(source.Blocks) != 231 {
		panic("Book 1 safety source structure mismatch")
	}
	return source
}()

func book1SafetyForm(table int) bool {
	switch table {
	case 103, 104, 107, 109, 111, 112:
		return true
	}
	return false
}

func book1SafetyTitle(code string) string {
	switch code {
	case "B1-57":
		return "Food and Water Hygiene"
	case "B1-58":
		return "Allergy and Choking Safety"
	}
	return ""
}

func book1SafetyScopeAfter(source book1SafetySourceBlock) bool {
	if source.Style == "Heading1" {
		return true
	}
	switch source.D {
	case 1646, 1679, 1752, 1792, 1798, 1810, 1829, 1838:
		return true
	}
	return false
}

func book1SafetyAbilityText() string {
	for _, source := range book1SafetySource.Blocks {
		if source.D == 1797 {
			return source.Text
		}
	}
	panic("Book 1 safety source lacks its ability qualifier")
}

func book1SafetySourceBlocks(code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, source := range book1SafetySource.Blocks {
		if source.Module != code {
			continue
		}
		block := bookdocx.Block{Source: book1SafetySourcePrefix + "D" + strconv.Itoa(source.D)}
		if source.Kind == "p" {
			block.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), source.Runs...)}
			if len(block.Paragraph.Runs) == 0 {
				block.Paragraph.Runs = []bookdocx.Run{{Text: ""}}
			}
			if source.Style == "Heading1" {
				block.Source = book1SafetyDisplayPrefix + "D" + strconv.Itoa(source.D)
				block.Paragraph.Runs = []bookdocx.Run{{Text: book1SafetyTitle(code), Bold: true}}
			}
			// The unresolved instruction remains only in the source asset.
			if source.D == 1678 {
				block.Source = book1SafetyDisplayPrefix + "D1678"
				block.Paragraph.Runs = []bookdocx.Run{{Text: book1SafetyTemperatureGap}}
			}
			if source.D == 1749 {
				block.Source = book1SafetyDisplayPrefix + "D1749"
				block.Paragraph.Runs = []bookdocx.Run{{Text: "Call emergency medical services and arrange immediate hospital assessment."}}
			}
			if source.D == 1777 {
				block.Source = book1SafetyDisplayPrefix + "D1777"
				block.Paragraph.Runs = []bookdocx.Run{{Text: book1SafetyJurisdictionGap}}
				block = nativeNoticeSource(code, block)
			}
		} else {
			block.Table = &bookdocx.Table{Header: true, Writable: book1SafetyForm(source.T)}
			for _, row := range source.Rows {
				block.Table.Rows = append(block.Table.Rows, append([]string(nil), row...))
			}
			if source.T == 108 {
				block.Source = book1SafetyDisplayPrefix + "D1796"
				block.Table.Rows[0][2] += "\n" + book1SafetyAbilityText() + " " + book1SafetyScope
			}
		}
		blocks = append(blocks, block)
		if book1SafetyScopeAfter(source) {
			blocks = append(blocks, bookdocx.Block{Source: book1SafetyDisplayPrefix + "D" + strconv.Itoa(source.D) + "/scope", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: book1SafetyScope}}}})
		}
		if source.T == 108 {
			for _, next := range book1SafetySource.Blocks {
				if next.D == 1797 {
					blocks = append(blocks,
						bookdocx.Block{Source: book1SafetySourcePrefix + "D1797/repeated", Paragraph: &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), next.Runs...)}},
						bookdocx.Block{Source: book1SafetyDisplayPrefix + "D1796/texture-scope", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: book1SafetyScope}}}},
					)
				}
			}
		}
		if source.D == 1840 {
			blocks = append(blocks, bookdocx.Block{Source: book1SafetyDisplayPrefix + "D1840/plan-scope", Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: book1SafetyPlanScope}}}})
		}
	}
	return blocks
}

func (n *NativeSet) nativeBook1SafetySource() {
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], "B1-57/B1-58: "+book1SafetyLanguageGap)
		return
	}
	added := false
	for _, code := range []string{"B1-57", "B1-58"} {
		module, ok := n.Books[0].Modules[code]
		if !ok {
			continue
		}
		if source, _ := book1SafetyParts(module); len(source) > 0 {
			continue
		}
		if module.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+module.Gap)
			module.Blocks = append(module.Blocks, nativeGapBlock(code, module.Gap))
			module.Gap = ""
		}
		for _, block := range book1SafetySourceBlocks(code) {
			module.Blocks = append(module.Blocks, block)
		}
		added = true
		n.Books[0].Modules[code] = module
	}
	if added {
		n.Omissions[0] = append(n.Omissions[0], book1SafetyTemperatureAuditGap)
		n.Omissions[0] = append(n.Omissions[0], "B1-58/D1749,D1777: "+book1SafetyJurisdictionGap)
	}
}

func (n *NativeSet) nativeBook1SafetyOwnership() {
	for _, code := range []string{"B1-57", "B1-58"} {
		for index, block := range n.Books[0].Modules[code].Blocks {
			if !book1SafetyIsSource(block) {
				continue
			}
			owner := "supplied-word/" + code
			revision := book1SafetyWordSHA
			if strings.HasPrefix(block.Source, book1SafetyDisplayPrefix) {
				owner = "presentation/book1-safety/" + code
				revision = book1SafetyAssetSHA
			}
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{block}, index, nativeFallbackOwner{Source: owner, Revision: revision, ArchiveSHA256: book1SafetyArchiveSHA, MemberSHA256: book1SafetyWordSHA, Field: block.Source}, true)
		}
	}
}

func book1SafetyIsSource(block bookdocx.Block) bool {
	return strings.HasPrefix(block.Source, book1SafetySourcePrefix) || strings.HasPrefix(block.Source, book1SafetyDisplayPrefix)
}

func book1SafetyParts(module bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, block := range module.Blocks {
		if book1SafetyIsSource(block) {
			source = append(source, block)
		} else {
			provider = append(provider, block)
		}
	}
	return
}

func book1SafetyExpectedBlocks(code string, options ReaderOptions) ([]bookdocx.Block, error) {
	if options.Book1 == nil || options.Book2 == nil {
		return nil, fmt.Errorf("Book 1 safety references require assembled safety context")
	}
	var blocks []bookdocx.Block
	switch code {
	case "B1-57":
		book := *options.Book2
		if options.Book1.RecipeHold != nil {
			book.RecipeHold = options.Book1.RecipeHold
		}
		blocks = nativeSafety(book)
	case "B1-58":
		var section Section
		for _, candidate := range options.Book1.Sections {
			if candidate.BlockID == "B1-018" {
				section = candidate
			}
		}
		blocks = nativeSection(section)
		if len(blocks) == 0 {
			blocks = []bookdocx.Block{nativeGapBlock(code, "No applicable provider content was assembled from B1-018 for this child's recorded age and profile.")}
		}
	default:
		return nil, fmt.Errorf("unknown Book 1 safety module")
	}
	return append(blocks, book1SafetySourceBlocks(code)...), nil
}

func validateBook1SafetySource(document bookdocx.ReaderDocument, options ReaderOptions) error {
	return validateBook1SafetyProjection(document, options, false)
}

func validateBook1SafetyProjection(document bookdocx.ReaderDocument, options ReaderOptions, prepared bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && (options.ExpectedBook != document.Book || options.ExpectedLanguage != document.Language) {
		return fmt.Errorf("Book 1 safety source context does not match document identity")
	}
	if required && options.ExpectedBook == 1 && options.ExpectedLanguage != "en" {
		return fmt.Errorf("B1-57/B1-58: %s", book1SafetyLanguageGap)
	}
	var titles map[string]string
	var titleParagraphs map[string][]bookdocx.ReaderParagraph
	if required && options.ExpectedBook == 1 {
		_, master, err := bookmasters.Read(1, "en", "v1")
		if err != nil || master.SHA256 != parentBook1MasterSHA || document.Version != "v1" || document.TemplateSHA256 != master.SHA256 {
			return fmt.Errorf("Book 1 safety master identity changed")
		}
		titles, err = bookdocx.ModuleTitles(1, "en", "v1")
		if err != nil {
			return fmt.Errorf("Book 1 safety master titles: %w", err)
		}
		titleParagraphs, err = bookdocx.ModuleTitleParagraphs(1, "en", "v1")
		if err != nil {
			return fmt.Errorf("Book 1 safety master title structure: %w", err)
		}
	}
	var labels *parentLabels
	if prepared && required && options.ExpectedBook == 1 {
		options = parentSourceOptions(options)
		labels, err = newParentLabels(options)
		if err != nil {
			return err
		}
		_, pairedMaster, err := bookmasters.Read(2, "en", "v1")
		if err != nil || pairedMaster.SHA256 != parentBook2MasterSHA {
			return fmt.Errorf("Book 1 safety paired master identity changed")
		}
		pairedTitles, err := bookdocx.ModuleTitles(2, "en", "v1")
		if err != nil {
			return fmt.Errorf("Book 1 safety paired master titles: %w", err)
		}
		for code, title := range pairedTitles {
			labels.add(code, title)
		}
		for code, title := range titles {
			labels.add(code, title)
		}
	}
	seen := map[string]bool{}
	modules := map[string]bool{}
	for _, node := range document.Nodes {
		if node.Module == nil {
			continue
		}
		module := node.Module
		if book1SafetyTitle(module.Code) != "" {
			if modules[module.Code] {
				return fmt.Errorf("Book 1 safety module is duplicated")
			}
			modules[module.Code] = true
		}
		for _, entry := range module.Content.Entries {
			for _, block := range entry.Blocks {
				if book1SafetyIsSource(block) {
					return fmt.Errorf("Book 1 safety reference cannot be a recipe entry")
				}
			}
		}
		for _, block := range module.Content.Blocks {
			if book1SafetyTitle(module.Code) != "" && block.Source != "" && !book1SafetyIsSource(block) {
				return fmt.Errorf("Book 1 safety reference has an unknown source identity")
			}
		}
		source, _ := book1SafetyParts(module.Content)
		if len(source) == 0 {
			continue
		}
		if !required {
			return fmt.Errorf("Book 1 safety source cannot be claimed under the legacy-unbound contract")
		}
		if seen[module.Code] || document.Book != 1 || document.Language != "en" || document.Version != "v1" || options.Book1 == nil || book1SafetyTitle(module.Code) == "" || module.Content.Gap != "" || module.Content.Suppressed || len(module.Content.Entries) != 0 || !reflect.DeepEqual(source, book1SafetySourceBlocks(module.Code)) {
			return fmt.Errorf("Book 1 safety reference differs from its exact English source binding")
		}
		if required {
			want, err := book1SafetyExpectedBlocks(module.Code, options)
			if err != nil {
				return err
			}
			title := titleParagraphs[module.Code]
			if prepared {
				want, err = parentBlocks(want, labels, options, module.Code, "", document.Language)
				for pi := range title {
					for ri := range title[pi].Runs {
						if err == nil {
							title[pi].Runs[ri].Text, err = labels.clean(title[pi].Runs[ri].Text, title[pi].SourceSlot)
						}
					}
				}
				if err != nil {
					return err
				}
			}
			if !reflect.DeepEqual(module.Title, title) || !reflect.DeepEqual(module.Content.Blocks, want) {
				return fmt.Errorf("Book 1 safety provider content or master title changed at %s", module.Code)
			}
		}
		seen[module.Code] = true
	}
	if seen["B1-57"] != seen["B1-58"] {
		return fmt.Errorf("Book 1 safety references must remain together")
	}
	if required && options.ExpectedBook == 1 && options.ExpectedLanguage == "en" && !seen["B1-57"] {
		return fmt.Errorf("Book 1 safety references are required for current English generation")
	}
	return nil
}

func PreparedSafetySource(document bookdocx.ReaderDocument, options ReaderOptions) (SafetySourceAudit, error) {
	if err := validateReaderIdentity(document.Book, document.Language, options); err != nil {
		return SafetySourceAudit{}, err
	}
	if document.Book != 1 {
		return SafetySourceAudit{}, fmt.Errorf("Book 1 safety audit requires Book 1")
	}
	if err := validateBook1SafetyProjection(document, options, true); err != nil {
		return SafetySourceAudit{}, err
	}
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return SafetySourceAudit{}, err
	}
	audit := SafetySourceAudit{
		Contract: "current", Book: document.Book, Language: document.Language,
		WordSHA256: book1SafetyWordSHA, AssetSHA256: book1SafetyAssetSHA,
		Modules: []SafetySourceModuleAudit{
			{Module: "B1-57", Expected: required, BodyFirst: 1599, BodyLast: 1709, TableFirst: 99, TableLast: 104},
			{Module: "B1-58", Expected: required, BodyFirst: 1722, BodyLast: 1841, TableFirst: 105, TableLast: 112},
		},
	}
	if !required {
		audit.Contract = "legacy_unbound"
	}
	for _, node := range document.Nodes {
		if node.Module == nil {
			continue
		}
		for i := range audit.Modules {
			if node.Module.Code == audit.Modules[i].Module {
				source, _ := book1SafetyParts(node.Module.Content)
				audit.Modules[i].Bound = len(source) > 0
			}
		}
	}
	if audit.Modules[0].Bound {
		audit.Gaps = []string{book1SafetyTemperatureAuditGap, book1SafetyJurisdictionGap}
	}
	return audit, nil
}

func readerBook1SafetySourceModule(out *strings.Builder, module bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := book1SafetyParts(module.Content)
	if book1SafetyTitle(module.Code) == "" || len(source) == 0 {
		return false
	}
	fmt.Fprintf(out, `<section class="reader-module" data-module="%s">`, html.EscapeString(module.Code))
	if len(provider) > 0 {
		readerContextStart(out, "Recorded information and provider guidance", "reader-safety-provider")
		readerBlocks(out, provider, module.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	book1SafetySourceHTML(out, module.Code, source)
	out.WriteString(`</section>`)
	return true
}

func book1SafetySourceHTML(out *strings.Builder, code string, blocks []bookdocx.Block) {
	fmt.Fprintf(out, `<div class="reader-safety-source" data-safety-source="%s" style="line-height:1.35">`, html.EscapeString(code))
	list := false
	for _, block := range blocks {
		if block.DisplayOmitted() {
			continue
		}
		if strings.HasSuffix(block.Source, "/scope") || strings.HasSuffix(block.Source, "/texture-scope") || strings.HasSuffix(block.Source, "/plan-scope") || strings.HasSuffix(block.Source, "/repeated") {
			if list {
				out.WriteString(`</ul>`)
				list = false
			}
			fmt.Fprintf(out, `<p class="source-reference-scope" data-source="%s">%s</p>`, html.EscapeString(block.Source), readerRuns(*block.Paragraph))
			continue
		}
		var original book1SafetySourceBlock
		for _, candidate := range book1SafetySource.Blocks {
			id := "D" + strconv.Itoa(candidate.D)
			if (block.Source == book1SafetySourcePrefix+id || block.Source == book1SafetyDisplayPrefix+id) && candidate.Module == code {
				original = candidate
				break
			}
		}
		if list && !original.List {
			out.WriteString(`</ul>`)
			list = false
		}
		if original.List && !list {
			out.WriteString(`<ul style="margin:0 0 2mm;padding-left:5mm">`)
			list = true
		}
		if block.Table != nil {
			fmt.Fprintf(out, `<div data-source="%s" data-source-table="%d">`, html.EscapeString(block.Source), original.T)
			book1SafetyTableHTML(out, *block.Table, original.T)
			out.WriteString(`</div>`)
			continue
		}
		tag := "p"
		switch {
		case original.Style == "Heading1":
			tag = "h2"
		case original.Style == "Heading2" || original.Style == "Heading3":
			tag = "h3"
		case original.List:
			tag = "li"
		}
		class := ""
		if original.D == 1678 || original.D == 1777 || original.D == 1740 || original.D == 1748 || original.D == 1749 || original.D == 1750 || original.D == 1751 || original.D == 1832 || original.D == 1833 {
			class = "source-safety-warning"
		}
		style := ""
		if class != "" {
			style = ` style="font-weight:600"`
		}
		fmt.Fprintf(out, `<%s class="%s"%s data-source="%s">%s</%s>`, tag, class, style, html.EscapeString(block.Source), readerRuns(*block.Paragraph), tag)
	}
	if list {
		out.WriteString(`</ul>`)
	}
	out.WriteString(`</div>`)
}

func book1SafetyTableHTML(out *strings.Builder, table bookdocx.Table, sourceTable int) {
	class := "reader-data"
	if table.Writable {
		class += " reader-writing"
	}
	fmt.Fprintf(out, `<table class="%s"><thead><tr>`, class)
	for _, heading := range table.Rows[0] {
		if sourceTable == 108 {
			heading, _, _ = strings.Cut(heading, "\n")
		}
		fmt.Fprintf(out, `<th scope="col">%s</th>`, html.EscapeString(heading))
	}
	out.WriteString(`</tr>`)
	if sourceTable == 108 {
		fmt.Fprintf(out, `<tr><th class="source-table-scope" scope="colgroup" colspan="3"><span data-source="%s">%s</span> <span data-source="%s">%s</span></th></tr>`, html.EscapeString(book1SafetySourcePrefix+"D1797/header"), html.EscapeString(book1SafetyAbilityText()), html.EscapeString(book1SafetyDisplayPrefix+"D1796/header-scope"), html.EscapeString(book1SafetyScope))
	}
	out.WriteString(`</thead><tbody>`)
	for _, row := range table.Rows[1:] {
		out.WriteString(`<tr>`)
		for _, cell := range row {
			if table.Writable && cell == "" {
				out.WriteString(`<td style="height:8mm;min-width:30mm"><span class="write-line"></span></td>`)
			} else if table.Writable && cell == "Yes / No" {
				out.WriteString(`<td style="height:8mm;min-width:30mm"><span class="source-unselected-choice">Yes / No</span></td>`)
			} else {
				fmt.Fprintf(out, `<td>%s</td>`, html.EscapeString(cell))
			}
		}
		out.WriteString(`</tr>`)
	}
	out.WriteString(`</tbody></table>`)
}

func book1SafetyLegacySection(code string, hold *models.RecipeHold) Section {
	return Section{BlockID: code, TemplateID: book1SafetyTemplate, Title: book1SafetyTitle(code), RecipeHold: hold}
}

func parentLegacyBook1SafetySource(model any, language string, required bool) (any, error) {
	var book Book1
	switch value := model.(type) {
	case Book1:
		book = value
	case *Book1:
		book = *value
	default:
		return model, nil
	}
	if required && language != "en" {
		return nil, fmt.Errorf("B1-57/B1-58: %s", book1SafetyLanguageGap)
	}
	if required && book.Metadata.Language != language {
		return nil, fmt.Errorf("Book 1 safety language does not match its rendering context")
	}
	var sections []Section
	anchor := -1
	seen := map[string]bool{}
	for _, section := range book.Sections {
		if book1SafetyTitle(section.BlockID) != "" || section.TemplateID == book1SafetyTemplate {
			if book1SafetyTitle(section.BlockID) == "" || seen[section.BlockID] || !reflect.DeepEqual(section, book1SafetyLegacySection(section.BlockID, book.RecipeHold)) {
				return nil, fmt.Errorf("Book 1 safety legacy source binding changed")
			}
			seen[section.BlockID] = true
			continue
		}
		sections = append(sections, section)
		if section.BlockID == "B1-018" {
			anchor = len(sections)
		}
	}
	if !required {
		return model, nil
	}
	if anchor < 0 {
		anchor = len(sections)
		for i, section := range sections {
			if section.BlockID == "B1-022" {
				anchor = i
				break
			}
		}
	}
	book.Sections = append([]Section(nil), sections[:anchor]...)
	book.Sections = append(book.Sections, book1SafetyLegacySection("B1-57", book.RecipeHold), book1SafetyLegacySection("B1-58", book.RecipeHold))
	book.Sections = append(book.Sections, sections[anchor:]...)
	return book, nil
}

func book1SafetyLegacyHTML(section Section) (template.HTML, error) {
	if book1SafetyTitle(section.BlockID) == "" || !reflect.DeepEqual(section, book1SafetyLegacySection(section.BlockID, section.RecipeHold)) {
		return "", fmt.Errorf("Book 1 safety legacy source projection changed")
	}
	var out strings.Builder
	book1SafetySourceHTML(&out, section.BlockID, book1SafetySourceBlocks(section.BlockID))
	return template.HTML(out.String()), nil
}
