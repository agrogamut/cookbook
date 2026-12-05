package book

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const book1FixedDailyWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const book1FixedDailyArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const book1FixedDailyAssetSHA = "0a72170bf1cd6fef66268b591b34a65df060a31dd47eaf6da006c88ee919bc41"
const book1FixedDailyPrefix = "fixed-daily/" + book1FixedDailyWordSHA + "/word/document.xml/"
const book1FixedDailyLanguageGap = "The supplied development, play, activity and screen guidance is available only in English; no translated source is bound."

//go:embed assets/book1-fixed-daily.json
var book1FixedDailyJSON []byte

type book1FixedDailyElement struct {
	D    int
	T    int
	Text string
	Rows [][]string
}

var book1FixedDailyCodes = []string{"B1-31", "B1-34", "B1-35", "B1-36"}

var book1FixedDailyMaster struct {
	sync.Once
	doc bookdocx.ReaderDocument
	err error
}

func book1FixedDailyMasterDocument() (bookdocx.ReaderDocument, error) {
	book1FixedDailyMaster.Do(func() {
		manifest, err := bookdocx.Bindings(1, "en", "v1")
		if err != nil {
			book1FixedDailyMaster.err = err
			return
		}
		request := bookdocx.Request{Book: 1, Language: "en", Version: "v1", Modules: make(map[string]bookdocx.Module, len(manifest.Bindings))}
		for _, binding := range manifest.Bindings {
			request.Modules[binding.Code] = bookdocx.Module{Gap: "Source gap."}
		}
		book1FixedDailyMaster.doc, book1FixedDailyMaster.err = bookdocx.ReadContent(context.Background(), request)
	})
	return book1FixedDailyMaster.doc, book1FixedDailyMaster.err
}

var book1FixedDailySource = func() map[string][]book1FixedDailyElement {
	if fmt.Sprintf("%x", sha256.Sum256(book1FixedDailyJSON)) != book1FixedDailyAssetSHA {
		panic("fixed daily source identity mismatch")
	}
	var source struct {
		ArchiveSHA string `json:"archive_sha256"`
		MemberSHA  string `json:"member_sha256"`
		Modules    map[string][]book1FixedDailyElement
	}
	if err := json.Unmarshal(book1FixedDailyJSON, &source); err != nil || source.ArchiveSHA != book1FixedDailyArchiveSHA || source.MemberSHA != book1FixedDailyWordSHA || len(source.Modules) != len(book1FixedDailyCodes) {
		panic("fixed daily source structure mismatch")
	}
	return source.Modules
}()

func book1FixedDailyBlocks(code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for i, source := range book1FixedDailySource[code] {
		// The destination already supplies the module title; empty Word paragraphs are layout spacing.
		if i == 0 || (source.Text == "" && len(source.Rows) == 0) {
			continue
		}
		block := bookdocx.Block{Source: book1FixedDailyPrefix + "D" + strconv.Itoa(source.D)}
		if len(source.Rows) > 0 {
			table := &bookdocx.Table{Header: true}
			for ri, row := range source.Rows {
				table.Rows = append(table.Rows, append([]string(nil), row...))
				for _, cell := range row {
					if ri > 0 && cell == "" {
						table.Writable = true
					}
				}
			}
			block.Table = table
		} else {
			block = bookdocx.Block{Source: block.Source, Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: source.Text}}}}
			if len(source.Text) > 2 && source.Text[0] >= '1' && source.Text[0] <= '9' && source.Text[1:3] == ". " {
				block.Paragraph.Runs[0].Bold = true
			}
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func (n *NativeSet) nativeFixedDailyGuidance() {
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], book1FixedDailyLanguageGap)
		return
	}
	for _, code := range book1FixedDailyCodes {
		module, ok := n.Books[0].Modules[code]
		if !ok || module.Suppressed {
			continue
		}
		if source, _ := book1FixedDailyParts(module); len(source) != 0 {
			continue
		}
		if module.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+module.Gap)
			module.Blocks = append(module.Blocks, nativeGapBlock(code, module.Gap))
			module.Gap = ""
		}
		for _, block := range book1FixedDailyBlocks(code) {
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{block}, len(module.Blocks), nativeFallbackOwner{Source: "supplied-word/" + code, Revision: book1FixedDailyWordSHA, ArchiveSHA256: book1FixedDailyArchiveSHA, MemberSHA256: book1FixedDailyWordSHA, Field: block.Source}, true)
			module.Blocks = append(module.Blocks, block)
		}
		n.Books[0].Modules[code] = module
	}
}

func book1FixedDailyParts(module bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, block := range module.Blocks {
		if strings.HasPrefix(block.Source, "fixed-daily/") || strings.HasPrefix(block.Role, "fixed-daily-") {
			source = append(source, block)
		} else {
			provider = append(provider, block)
		}
	}
	return
}

func validateBook1FixedDailySource(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	return validateBook1FixedDailyDocument(doc, required, options.Book1)
}

func validateBook1FixedDailyDocument(doc bookdocx.ReaderDocument, required bool, book *Book1) error {
	bound := required && doc.Book == 1 || fixedDailyDocumentClaimsSource(doc)
	if bound && (doc.Book != 1 || doc.Language != "en") {
		return fmt.Errorf("fixed daily source gap: %s", book1FixedDailyLanguageGap)
	}
	if bound && (book == nil || book.Metadata.Language != doc.Language) {
		return fmt.Errorf("fixed daily trusted Book 1 context is missing or has a different language")
	}
	var master bookdocx.ReaderDocument
	var titles map[string][]bookdocx.ReaderParagraph
	if doc.Book == 1 && doc.Language == "en" {
		var err error
		master, err = book1FixedDailyMasterDocument()
		if err != nil {
			return fmt.Errorf("fixed daily master: %w", err)
		}
		titles = make(map[string][]bookdocx.ReaderParagraph, len(book1FixedDailyCodes))
		for _, node := range master.Nodes {
			if node.Module != nil {
				if _, owned := book1FixedDailySource[node.Module.Code]; owned {
					titles[node.Module.Code] = node.Module.Title
				}
			}
		}
	}
	seen := map[string]bool{}
	destinations := map[string]bool{}
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		module := node.Module
		if _, owned := book1FixedDailySource[module.Code]; owned {
			if destinations[module.Code] {
				return fmt.Errorf("fixed daily destination duplicated in %s", module.Code)
			}
			destinations[module.Code] = true
			if bound &&
				(doc.Version != master.Version || doc.TemplateSHA256 != master.TemplateSHA256 || !reflect.DeepEqual(module.Title, titles[module.Code])) {
				return fmt.Errorf("fixed daily title differs from pinned master in %s", module.Code)
			}
		}
		for _, entry := range module.Content.Entries {
			for _, block := range entry.Blocks {
				if strings.HasPrefix(block.Source, "fixed-daily/") || strings.HasPrefix(block.Role, "fixed-daily-") {
					return fmt.Errorf("fixed daily source cannot be bound to an entry")
				}
			}
		}
		source, provider := book1FixedDailyParts(module.Content)
		if _, owned := book1FixedDailySource[module.Code]; owned {
			for _, block := range provider {
				if block.Source != "" {
					return fmt.Errorf("fixed daily source identity is unknown in %s", module.Code)
				}
			}
		}
		if len(source) == 0 {
			continue
		}
		if doc.Book != 1 || doc.Language != "en" || seen[module.Code] || module.Content.Suppressed || module.Content.Gap != "" || len(module.Content.Entries) != 0 || !reflect.DeepEqual(source, book1FixedDailyBlocks(module.Code)) {
			return fmt.Errorf("fixed daily content differs from its supplied Word source in %s", module.Code)
		}
		if bound {
			expected := append(book1FixedDailyProviderBlocks(module.Code, *book), book1FixedDailyBlocks(module.Code)...)
			if !reflect.DeepEqual(module.Content.Blocks, expected) {
				return fmt.Errorf("fixed daily provider content differs from trusted Book 1 in %s", module.Code)
			}
		}
		seen[module.Code] = true
	}
	if bound {
		for _, code := range book1FixedDailyCodes {
			if !seen[code] {
				return fmt.Errorf("fixed daily required source missing in %s", code)
			}
		}
	}
	return nil
}

func fixedDailyDocumentClaimsSource(doc bookdocx.ReaderDocument) bool {
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		module := node.Module.Content
		if source, _ := book1FixedDailyParts(module); len(source) > 0 {
			return true
		}
		for _, entry := range module.Entries {
			if source, _ := book1FixedDailyParts(bookdocx.Module{Blocks: entry.Blocks}); len(source) > 0 {
				return true
			}
		}
	}
	return false
}

func validateBook1FixedDailyPrepared(doc bookdocx.ReaderDocument, options ReaderOptions, claimed bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	bound := required && doc.Book == 1 || claimed || fixedDailyDocumentClaimsSource(doc)
	if !bound {
		return nil
	}
	if options.Book1 == nil || doc.Book != 1 || doc.Language != "en" || options.Book1.Metadata.Language != doc.Language {
		return fmt.Errorf("fixed daily prepared source context unavailable")
	}
	master, err := book1FixedDailyMasterDocument()
	if err != nil {
		return fmt.Errorf("fixed daily master: %w", err)
	}
	expected := master
	expected.Nodes = make([]bookdocx.ReaderNode, 0, len(master.Nodes))
	for _, node := range master.Nodes {
		if node.Module == nil {
			continue
		}
		module := *node.Module
		if _, owned := book1FixedDailySource[module.Code]; owned {
			module.Content = bookdocx.Module{Blocks: append(book1FixedDailyProviderBlocks(module.Code, *options.Book1), book1FixedDailyBlocks(module.Code)...)}
		}
		expected.Nodes = append(expected.Nodes, bookdocx.ReaderNode{Module: &module})
	}
	expected, err = PrepareParentReader(specialCareExpectedRows(expected, options), options)
	if err != nil {
		return fmt.Errorf("fixed daily expected prepared content: %w", err)
	}
	want := make(map[string]bookdocx.ReaderModule, len(book1FixedDailyCodes))
	for _, node := range expected.Nodes {
		if node.Module != nil {
			if _, owned := book1FixedDailySource[node.Module.Code]; owned {
				want[node.Module.Code] = *node.Module
			}
		}
	}
	seen := map[string]bool{}
	for _, node := range doc.Nodes {
		if node.Module == nil {
			continue
		}
		if reference, owned := want[node.Module.Code]; owned {
			if seen[node.Module.Code] || !reflect.DeepEqual(*node.Module, reference) {
				return fmt.Errorf("fixed daily prepared content differs from trusted source in %s", node.Module.Code)
			}
			seen[node.Module.Code] = true
		}
	}
	for _, code := range book1FixedDailyCodes {
		if !seen[code] {
			return fmt.Errorf("fixed daily prepared content missing in %s", code)
		}
	}
	return nil
}

func book1FixedDailyProviderBlocks(code string, book Book1) []bookdocx.Block {
	primary := map[string]string{"B1-31": "B1-014", "B1-34": "B1-029", "B1-35": "B1-029", "B1-36": "B1-028"}[code]
	var section Section
	found := false
	for _, candidate := range book.Sections {
		if candidate.BlockID == primary {
			section, found = candidate, true
		}
	}
	var blocks []bookdocx.Block
	if found {
		blocks = append(blocks, nativeSection(section)...)
	} else {
		blocks = append(blocks, nativeGapBlock(code, "No applicable provider content was assembled from "+primary+" for this child's recorded age and profile."))
	}
	if code == "B1-35" {
		for _, candidate := range book.Sections {
			if candidate.BlockID == "B1-030" || candidate.BlockID == "B1-CONNECT-01" {
				blocks = append(blocks, nativeSection(candidate)...)
			}
		}
	}
	return blocks
}

const book1FixedDailyTemplate = "B1-FIXED-DAILY-01"

func book1FixedDailySection(code string) Section {
	return Section{BlockID: "fixed-daily/" + code, TemplateID: book1FixedDailyTemplate, StartsPart: true,
		Title: strings.TrimPrefix(book1FixedDailySource[code][0].Text, code+" \u2014 ")}
}

func (s Section) FixedDailyBlocks() []bookdocx.Block {
	return book1FixedDailyBlocks(strings.TrimPrefix(s.BlockID, "fixed-daily/"))
}

func parentLegacyFixedDaily(data any, required bool) (any, error) {
	var book Book1
	switch value := data.(type) {
	case Book1:
		book = value
	case *Book1:
		if value == nil {
			return data, nil
		}
		book = *value
	default:
		return data, nil
	}
	seen := map[string]bool{}
	var original []Section
	for _, section := range book.Sections {
		if strings.HasPrefix(section.BlockID, "fixed-daily/") || strings.HasPrefix(section.TemplateID, "B1-FIXED-DAILY") {
			code := strings.TrimPrefix(section.BlockID, "fixed-daily/")
			if _, ok := book1FixedDailySource[code]; !ok || book.Metadata.Language != "en" || seen[code] || !reflect.DeepEqual(section, book1FixedDailySection(code)) {
				return nil, fmt.Errorf("legacy fixed daily source binding changed")
			}
			seen[code] = true
			continue
		}
		original = append(original, section)
	}
	if !required {
		return book, nil
	}
	book.Sections = original
	if book.Metadata.Language != "en" {
		return nil, fmt.Errorf("fixed daily source gap: %s", book1FixedDailyLanguageGap)
	}
	anchors := map[string][]string{"B1-014": {"B1-31"}, "B1-029": {"B1-34", "B1-35"}, "B1-028": {"B1-36"}}
	book.Sections = nil
	added := map[string]bool{}
	for _, section := range original {
		book.Sections = append(book.Sections, section)
		for _, code := range anchors[section.BlockID] {
			if !added[code] {
				book.Sections = append(book.Sections, book1FixedDailySection(code))
				added[code] = true
			}
		}
	}
	for _, code := range book1FixedDailyCodes {
		if !added[code] {
			book.Sections = append(book.Sections, book1FixedDailySection(code))
		}
	}
	return book, nil
}

func readerFixedDailyBlock(out *strings.Builder, block bookdocx.Block, headings ...bookdocx.Paragraph) bool {
	if !strings.HasPrefix(block.Source, book1FixedDailyPrefix) {
		return false
	}
	var body strings.Builder
	if block.Paragraph != nil {
		tag := "p"
		if book1FixedDailyHeading(block) {
			tag = "h3"
		}
		fmt.Fprintf(&body, "<%s>%s</%s>", tag, readerRuns(*block.Paragraph), tag)
	} else if table := block.Table; table != nil {
		presented := *table
		presented.Widths = book1FixedDailyWidths(len(table.Rows[0]))
		if table.Writable {
			body.WriteString(readerWritingTable(presented, headings...))
		} else {
			body.WriteString(`<table class="reader-data"><colgroup>`)
			for _, width := range presented.Widths {
				fmt.Fprintf(&body, `<col style="width:%d%%">`, width)
			}
			body.WriteString(`</colgroup><thead>`)
			for _, heading := range headings {
				fmt.Fprintf(&body, `<tr><th colspan="%d" scope="colgroup">%s</th></tr>`, len(table.Rows[0]), readerRuns(heading))
			}
			for ri, row := range table.Rows {
				if ri == 1 {
					body.WriteString(`</thead><tbody>`)
				}
				body.WriteString(`<tr>`)
				for _, text := range row {
					if ri == 0 {
						fmt.Fprintf(&body, `<th scope="col">%s</th>`, html.EscapeString(text))
					} else {
						fmt.Fprintf(&body, `<td>%s</td>`, html.EscapeString(text))
					}
				}
				body.WriteString(`</tr>`)
			}
			body.WriteString(`</tbody></table>`)
		}
	}
	readerRow(out, body.String())
	return true
}

func book1FixedDailyHeading(block bookdocx.Block) bool {
	return block.Paragraph != nil && len(block.Paragraph.Runs) == 1 && block.Paragraph.Runs[0].Bold
}

func (s Section) FixedDailyWidths(columns int) []int {
	return book1FixedDailyWidths(columns)
}

func book1FixedDailyWidths(columns int) []int {
	switch columns {
	case 2:
		return []int{32, 68}
	case 3:
		return []int{24, 50, 26}
	case 4:
		return []int{25, 35, 20, 20}
	}
	return nil
}
