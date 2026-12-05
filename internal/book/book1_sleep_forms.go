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

const sleepWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const sleepArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const sleepAssetSHA = "da5c346da06b97c988db433e9bfd94c5c4ca3d01535e128f413925b1bbdf6217"
const sleepSourcePrefix = "supplied-word/sleep/"
const sleepGapPrefix = "sleep-presentation/record-gap/"
const sleepLegacyTemplate = "B1-SLEEP-SOURCE"
const sleepLegacyGap = "The fixed sleep source was not bound in this earlier book."

const sleepAgeReferenceScope = "Source reference: some age ranges in this table overlap. The original labels are preserved; no age row or personal sleep target has been selected."
const bedtimeAgeReferenceScope = "Source reference: some age ranges in this table overlap. The original labels are preserved; no age row or personal bedtime plan has been selected."
const sleepHeldRoutineScope = "General bedtime reference only. These activities do not establish this child's prescribed feeding plan or swallowing clearance."
const sleepHeldPlanScope = "The dinner-time field is omitted while recipes are on hold. The remaining fields are blank for completion."
const sleepHeldPlanDisplayScope = "The dinner-time field is omitted while recipes are on hold."

//go:embed assets/book1-sleep-forms.json
var sleepSourceJSON []byte

//go:embed templates/book1-sleep.css
var sleepSourceCSS string

type sleepSourceElement struct {
	D      int
	Module string
	Kind   string
	Text   string
	Style  string
	List   bool
	Runs   []bookdocx.Run
	Table  int
	Rows   [][]string
}

type sleepSourceDocument struct {
	ArchiveSHA string `json:"archive_sha256"`
	Member     string
	MemberSHA  string `json:"member_sha256"`
	Part       string
	Blocks     []sleepSourceElement
}

func parseSleepSource(data []byte) (sleepSourceDocument, error) {
	var source sleepSourceDocument
	if fmt.Sprintf("%x", sha256.Sum256(data)) != sleepAssetSHA {
		return source, fmt.Errorf("sleep source asset identity mismatch")
	}
	if err := json.Unmarshal(data, &source); err != nil {
		return source, fmt.Errorf("read sleep source: %w", err)
	}
	if source.ArchiveSHA != sleepArchiveSHA || source.MemberSHA != sleepWordSHA || source.Member != "Book 1 Eng- FIXED content for all.docx" || source.Part != "word/document.xml" || len(source.Blocks) != 60 {
		return source, fmt.Errorf("sleep source document identity mismatch")
	}
	return source, nil
}

var sleepSource = func() sleepSourceDocument {
	source, err := parseSleepSource(sleepSourceJSON)
	if err != nil {
		panic(err)
	}
	return source
}()

func sleepRecordGap(module string) string {
	if module == "B1-47" {
		return "This profile does not collect personal sleep observations. The sleep record and weekly summary are blank for completion."
	}
	return "This profile does not collect a bedtime plan or routine checks. The plan and tracker are blank for completion."
}

func sleepGapBlock(module string) bookdocx.Block {
	block := nativeText(sleepRecordGap(module))
	block.Source = sleepGapPrefix + module
	return nativeNoticeSource(module, block)
}

func sleepTableScope(table int, held bool) string {
	switch table {
	case 72:
		return sleepAgeReferenceScope
	case 78:
		return bedtimeAgeReferenceScope
	case 76:
		if held {
			return sleepHeldRoutineScope
		}
	case 79:
		if held {
			return sleepHeldPlanDisplayScope
		}
	}
	return ""
}

func sleepSourceBlocks(module string, held bool) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, el := range sleepSource.Blocks {
		if el.Module != module {
			continue
		}
		b := bookdocx.Block{Source: sleepSourcePrefix + sleepWordSHA + "/word/document.xml/D" + strconv.Itoa(el.D)}
		if el.Kind == "p" {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), el.Runs...)}
			if el.Style == "Heading1" {
				b.Paragraph.Runs = []bookdocx.Run{{Text: strings.TrimPrefix(el.Text, module+" | "), Bold: true}}
			}
		} else {
			b.Table = &bookdocx.Table{Header: true, Writable: el.Table == 74 || el.Table == 75 || el.Table == 79 || el.Table == 80}
			for i, row := range el.Rows {
				if held && el.Table == 79 && i == 1 {
					continue
				}
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		}
		if scope := sleepTableScope(el.Table, held); scope != "" {
			note := nativeText(scope)
			note.Source = b.Source + "/presentation-scope"
			blocks = append(blocks, note)
			b.Table.Rows[0][0] = scope + "\n" + b.Table.Rows[0][0]
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func sleepParts(m bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, b := range m.Blocks {
		if strings.HasPrefix(b.Source, sleepSourcePrefix) {
			source = append(source, b)
		} else {
			provider = append(provider, b)
		}
	}
	return
}

func sleepProviderBlocks(options ReaderOptions, module string) ([]bookdocx.Block, error) {
	if options.Book1 == nil {
		return nil, fmt.Errorf("sleep source requires the trusted Book 1 model")
	}
	var section Section
	for _, candidate := range options.Book1.Sections {
		if candidate.BlockID == "B1-025" {
			section = candidate
		}
	}
	blocks := nativeSection(section)
	if len(blocks) == 0 {
		blocks = append(blocks, nativeGapBlock(module, "No applicable provider content was assembled from B1-025 for this child's recorded age and profile."))
	}
	return append(blocks, sleepGapBlock(module)), nil
}

func (n *NativeSet) nativeSleepForms() {
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], "B1-47/B1-48: the supplied sleep forms are English only; no translated source is bound.")
		return
	}
	for _, code := range []string{"B1-47", "B1-48"} {
		m, ok := n.Books[0].Modules[code]
		if !ok || m.Suppressed {
			continue
		}
		if source, _ := sleepParts(m); len(source) != 0 {
			continue
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeGapBlock(code, m.Gap))
			m.Gap = ""
		}
		gap := sleepRecordGap(code)
		gapBlock := sleepGapBlock(code)
		n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{gapBlock}, len(m.Blocks), nativeFallbackOwner{Source: "sleep-presentation/" + code, Revision: sleepWordSHA, Field: gapBlock.Source}, true)
		m.Blocks = append(m.Blocks, gapBlock)
		n.Omissions[0] = append(n.Omissions[0], code+": "+gap)
		if code == "B1-48" && n.recipeHold != nil {
			n.Omissions[0] = append(n.Omissions[0], code+": "+sleepHeldPlanScope)
			n.Omissions[0] = append(n.Omissions[0], code+": T79/D1208/R2 dinner-time field omitted under the recorded recipe hold; original source retained.")
		}
		for _, block := range sleepSourceBlocks(code, n.recipeHold != nil) {
			path := nativeModulePath(1, code)
			offset := len(m.Blocks)
			owner := nativeFallbackOwner{
				Source: "supplied-word/" + code, Revision: sleepWordSHA,
				ArchiveSHA256: sleepArchiveSHA, MemberSHA256: sleepWordSHA, Field: block.Source,
			}
			if strings.HasSuffix(block.Source, "/presentation-scope") {
				owner.Source = "sleep-presentation/" + code
			}
			n.nativeOwnBlocks(path, []bookdocx.Block{block}, offset, owner, true)
			if block.Table != nil && (strings.HasPrefix(block.Table.Rows[0][0], sleepAgeReferenceScope) || strings.HasPrefix(block.Table.Rows[0][0], bedtimeAgeReferenceScope) || strings.HasPrefix(block.Table.Rows[0][0], sleepHeldRoutineScope) || strings.HasPrefix(block.Table.Rows[0][0], sleepHeldPlanDisplayScope)) {
				cellPath := fmt.Sprintf("%s/Blocks/%d/Table/Rows/0/0", path, offset)
				binding := n.fallback.Bindings[cellPath]
				binding.Owner.Source = "sleep-presentation/" + code
				binding.Owner.Field = block.Source + "/presentation-scope/header"
				n.fallback.Bindings[cellPath] = binding
			}
			m.Blocks = append(m.Blocks, block)
		}
		n.Books[0].Modules[code] = m
	}
}

func sleepReaderHeld(options ReaderOptions) bool {
	if options.Book1 != nil && options.Book1.RecipeHold != nil {
		return true
	}
	if options.Book2 != nil && options.Book2.RecipeHold != nil {
		return true
	}
	return false
}

func validateSleepSource(d bookdocx.ReaderDocument, options ReaderOptions) error {
	return validateSleepProjection(d, options, false)
}

func validatePreparedSleepSource(d bookdocx.ReaderDocument, options ReaderOptions) error {
	return validateSleepProjection(d, options, true)
}

func sleepSourceBindings(d bookdocx.ReaderDocument) [2]bool {
	var bound [2]bool
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		source, _ := sleepParts(node.Module.Content)
		if len(source) == 0 {
			continue
		}
		switch node.Module.Code {
		case "B1-47":
			bound[0] = true
		case "B1-48":
			bound[1] = true
		}
	}
	return bound
}

func validatePreparedSleepBindings(d bookdocx.ReaderDocument, options ReaderOptions, rawBindings [2]bool) error {
	if err := validatePreparedSleepSource(d, options); err != nil {
		return err
	}
	if sleepSourceBindings(d) != rawBindings {
		return fmt.Errorf("sleep source bindings changed during preparation")
	}
	return nil
}

func validateSleepMaster(d bookdocx.ReaderDocument) error {
	const version = "v1"
	if d.Book != 1 || d.Language != "en" {
		return fmt.Errorf("sleep source requires the English Book 1 master")
	}
	manifest, err := bookdocx.Bindings(1, "en", version)
	if err != nil {
		return fmt.Errorf("sleep master identity: %w", err)
	}
	_, master, err := bookmasters.Read(1, "en", version)
	if err != nil {
		return fmt.Errorf("sleep master identity: %w", err)
	}
	if d.Version != version || d.TemplateSHA256 != master.SHA256 || manifest.SHA256 != master.SHA256 {
		return fmt.Errorf("sleep master identity differs from the fixed source contract")
	}
	return nil
}

func validateSleepProjection(d bookdocx.ReaderDocument, options ReaderOptions, prepared bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && d.Book == 1 && d.Language != "en" {
		return fmt.Errorf("sleep source has no verified translation for %q", d.Language)
	}
	masterChecked := false
	if required && d.Book == 1 {
		if err := validateSleepMaster(d); err != nil {
			return err
		}
		masterChecked = true
	}
	seen := map[string]bool{}
	var titles map[string][]bookdocx.ReaderParagraph
	held := sleepReaderHeld(options)
	for _, node := range d.Nodes {
		m := node.Module
		if m == nil {
			continue
		}
		source, provider := sleepParts(m.Content)
		if len(source) > 0 && !masterChecked {
			if err := validateSleepMaster(d); err != nil {
				return err
			}
			masterChecked = true
		}
		for _, entry := range m.Content.Entries {
			for _, b := range entry.Blocks {
				if strings.HasPrefix(b.Source, sleepSourcePrefix) {
					return fmt.Errorf("sleep source cannot be bound to an entry")
				}
			}
		}
		target := m.Code == "B1-47" || m.Code == "B1-48"
		if target && d.Book == 1 && d.Language == "en" {
			if seen[m.Code] {
				return fmt.Errorf("duplicate sleep module %s", m.Code)
			}
			seen[m.Code] = true
			if required || len(source) > 0 {
				if titles == nil {
					titles, err = bookdocx.ModuleTitleParagraphs(1, "en", "v1")
					if err != nil {
						return fmt.Errorf("sleep module title source: %w", err)
					}
				}
				if len(titles[m.Code]) == 0 || !reflect.DeepEqual(m.Title, titles[m.Code]) {
					return fmt.Errorf("sleep module title differs from its fixed master in %s", m.Code)
				}
			}
		}
		gapCount := 0
		if target && d.Book == 1 {
			for _, b := range provider {
				if b.Source == sleepGapPrefix+m.Code {
					if !reflect.DeepEqual(b, sleepGapBlock(m.Code)) {
						return fmt.Errorf("sleep record gap differs in %s", m.Code)
					}
					gapCount++
					continue
				}
				if b.Source != "" {
					return fmt.Errorf("sleep source identity is unknown in %s", m.Code)
				}
			}
		}
		if !required && len(source) == 0 {
			continue
		}
		expectedModule := target && d.Book == 1 && d.Language == "en"
		if len(source) == 0 && !expectedModule {
			continue
		}
		if expectedModule && len(source) > 0 {
			expected, err := sleepProviderBlocks(options, m.Code)
			if err != nil {
				return err
			}
			if prepared {
				preparedOptions := parentSourceOptions(options)
				labels, err := newParentLabels(preparedOptions)
				if err != nil {
					return err
				}
				for _, book := range []int{2, 1} {
					titles, err := bookdocx.ModuleTitles(book, "en", "v1")
					if err != nil {
						return fmt.Errorf("sleep provider title source: %w", err)
					}
					for code, title := range titles {
						labels.add(code, title)
					}
				}
				expected, err = parentBlocks(expected, labels, preparedOptions, m.Code, "", d.Language)
				if err != nil {
					return err
				}
			}
			if !reflect.DeepEqual(provider, expected) {
				return fmt.Errorf("sleep provider content differs in %s", m.Code)
			}
		}
		if !target || d.Book != 1 || d.Language != "en" || m.Content.Suppressed || m.Content.Gap != "" || len(m.Content.Entries) != 0 || gapCount != 1 || !reflect.DeepEqual(source, sleepSourceBlocks(m.Code, held)) {
			return fmt.Errorf("sleep content in %s differs from its fixed Word source", m.Code)
		}
	}
	if required && d.Book == 1 && d.Language == "en" && (!seen["B1-47"] || !seen["B1-48"]) {
		return fmt.Errorf("sleep source module is missing")
	}
	return nil
}

type SleepSourceAudit struct {
	Contract        string   `json:"contract"`
	Continuity      string   `json:"continuity"`
	ExpectedModules []string `json:"expected_modules"`
	BoundModules    []string `json:"bound_modules"`
	Gaps            []string `json:"gaps"`
	ArchiveSHA256   string   `json:"archive_sha256"`
	MemberSHA256    string   `json:"member_sha256"`
	AssetSHA256     string   `json:"asset_sha256"`
}

func PreparedSleepSource(d bookdocx.ReaderDocument, options ReaderOptions) (SleepSourceAudit, error) {
	if err := validateReaderIdentity(d.Book, d.Language, options); err != nil {
		return SleepSourceAudit{}, err
	}
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return SleepSourceAudit{}, err
	}
	if d.Book != 1 {
		return SleepSourceAudit{}, fmt.Errorf("sleep source audit requires Book 1")
	}
	if err := validatePreparedSleepSource(d, options); err != nil {
		return SleepSourceAudit{}, err
	}
	audit := SleepSourceAudit{Contract: "current", Continuity: "required_by_contract", ExpectedModules: []string{}, BoundModules: []string{}, Gaps: []string{}, ArchiveSHA256: sleepArchiveSHA, MemberSHA256: sleepWordSHA, AssetSHA256: sleepAssetSHA}
	if required {
		audit.ExpectedModules = append(audit.ExpectedModules, "B1-47", "B1-48")
	} else {
		audit.Contract = "legacy_unbound"
		audit.Continuity = "not_checked"
	}
	for _, code := range []string{"B1-47", "B1-48"} {
		bound := false
		for _, node := range d.Nodes {
			if node.Module != nil && node.Module.Code == code {
				source, _ := sleepParts(node.Module.Content)
				bound = len(source) > 0
			}
		}
		if bound {
			audit.BoundModules = append(audit.BoundModules, code)
			audit.Gaps = append(audit.Gaps, code+": "+sleepRecordGap(code))
		} else if !required {
			audit.Gaps = append(audit.Gaps, code+": fixed sleep source is not bound in the supplied prepared view.")
		}
	}
	if sleepReaderHeld(options) && len(audit.BoundModules) > 0 {
		for _, code := range audit.BoundModules {
			if code == "B1-48" {
				audit.Gaps = append(audit.Gaps, "B1-48: T79/D1208/R2 dinner-time field omitted under the recorded recipe hold; original source retained.")
			}
		}
	}
	return audit, nil
}

func parentLegacySleepForms(model any, language string, required bool) (any, error) {
	var b Book1
	switch value := model.(type) {
	case Book1:
		b = value
	case *Book1:
		if value == nil {
			return model, nil
		}
		b = *value
	default:
		return model, nil
	}
	for _, section := range b.Sections {
		if section.TemplateID == sleepLegacyTemplate || section.BlockID == "B1-47" || section.BlockID == "B1-48" {
			return nil, fmt.Errorf("sleep source sections must be constructed from the fixed source")
		}
	}
	if !required {
		return model, nil
	}
	if language != "en" {
		return nil, fmt.Errorf("sleep source has no verified translation for %q", language)
	}
	sections := make([]Section, 0, len(b.Sections)+2)
	inserted := false
	insert := func(part string) {
		for _, code := range []string{"B1-47", "B1-48"} {
			blocks := sleepSourceBlocks(code, b.RecipeHold != nil)
			sections = append(sections, Section{BlockID: code, TemplateID: sleepLegacyTemplate, Title: blocks[0].Paragraph.Runs[0].Text, Part: part, RecipeHold: b.RecipeHold})
		}
		inserted = true
	}
	for _, section := range b.Sections {
		sections = append(sections, section)
		if section.BlockID == "B1-025" && !inserted {
			insert(section.Part)
		}
	}
	if !inserted {
		insert("")
	}
	b.Sections = sections
	return b, nil
}

func sleepFormsHTML(module string, held bool) template.HTML {
	var out strings.Builder
	out.WriteString(`<div class="book1-sleep-source" data-sleep-module="` + html.EscapeString(module) + `">`)
	blocks := map[string]bookdocx.Block{}
	for _, block := range sleepSourceBlocks(module, held) {
		blocks[block.Source] = block
	}
	list, warning := false, false
	closeList := func() {
		if list {
			out.WriteString("</ul>")
			list = false
		}
	}
	for _, el := range sleepSource.Blocks {
		if el.Module != module {
			continue
		}
		b := blocks[sleepSourcePrefix+sleepWordSHA+"/word/document.xml/D"+strconv.Itoa(el.D)]
		if el.Style == "Heading1" {
			continue
		}
		if !el.List {
			closeList()
		}
		if el.D == 1144 || el.D == 1218 {
			out.WriteString("</div>")
			warning = false
		}
		if el.D == 1135 || el.D == 1211 {
			out.WriteString(`<div class="sleep-warning">`)
			warning = true
		}
		if b.Table != nil {
			fmt.Fprintf(&out, `<table class="sleep-table" data-sleep-table="%d"><thead>`, el.Table)
			if scope := sleepTableScope(el.Table, held); scope != "" {
				fmt.Fprintf(&out, `<tr><th class="sleep-scope" colspan="%d">%s</th></tr>`, len(b.Table.Rows[0]), html.EscapeString(scope))
			}
			out.WriteString("<tr>")
			for _, cell := range el.Rows[0] {
				fmt.Fprintf(&out, `<th scope="col">%s</th>`, html.EscapeString(cell))
			}
			out.WriteString(`</tr></thead><tbody>`)
			for _, row := range b.Table.Rows[1:] {
				out.WriteString("<tr>")
				for _, cell := range row {
					if b.Table.Writable && cell == "" {
						out.WriteString(`<td><span class="write-line"></span></td>`)
					} else {
						out.WriteString("<td>" + html.EscapeString(cell) + "</td>")
					}
				}
				out.WriteString("</tr>")
			}
			out.WriteString("</tbody></table>")
			continue
		}
		tag := "p"
		if el.Style == "Heading2" {
			tag = "h3"
		} else if el.List {
			tag = "li"
			if !list {
				out.WriteString("<ul>")
				list = true
			}
		}
		class := ""
		if el.D == 1199 {
			class = ` class="sleep-warning"`
		}
		fmt.Fprintf(&out, "<%s%s>%s</%s>", tag, class, readerRuns(*b.Paragraph), tag)
	}
	closeList()
	if warning {
		out.WriteString("</div>")
	}
	out.WriteString("</div>")
	return template.HTML(out.String())
}

func readerSleepForms(out *strings.Builder, m bookdocx.ReaderModule, copy map[string]string, context readerBlockContext) bool {
	source, provider := sleepParts(m.Content)
	if (m.Code != "B1-47" && m.Code != "B1-48") || len(source) == 0 {
		return false
	}
	fmt.Fprintf(out, `<section class="reader-module" data-module="%s"><h2>%s</h2>`, m.Code, readerRuns(*source[0].Paragraph))
	held := false
	for _, b := range source {
		if b.Source == sleepSourcePrefix+sleepWordSHA+"/word/document.xml/D1208/presentation-scope" {
			held = true
		}
	}
	out.WriteString(string(sleepFormsHTML(m.Code, held)))
	if len(provider) > 0 {
		out.WriteString(`<table class="reader-context"><tbody>`)
		readerBlocks(out, provider, m.Code, copy, context)
		out.WriteString(`</tbody></table>`)
	}
	out.WriteString(`</section>`)
	return true
}
