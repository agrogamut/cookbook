package book

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

const fixedGuidanceWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const fixedGuidanceArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const fixedGuidanceAssetSHA = "e54f847b74e8992a59acb5f273bb869121f4c8a37452f220da1520872cb457c0"
const fixedGuidancePrefix = "fixed-guidance/" + fixedGuidanceWordSHA + "/word/document.xml/"
const fixedGuidanceTemplate = "B1-FIXED-GUIDANCE"
const fixedGuidanceGrowthGap = "The original percentile-conversion and growth-threshold panels remain withheld pending source and reference review. Derived WHO results, where available, appear separately with their reference sources. No growth-trend interpretation or classification is calculated."
const fixedGuidancePortionGap = "This is a general portion reference. Child-specific portion prescriptions, cooked yields and conversions from recipe grams to household measures are unavailable. Recipe quantities remain unchanged."

//go:embed assets/book1-fixed-guidance.json
var fixedGuidanceJSON []byte

type fixedGuidanceElement struct {
	D, T int
	Text string
	Rows [][]string
}

var fixedGuidanceSource = func() map[int]fixedGuidanceElement {
	if fmt.Sprintf("%x", sha256.Sum256(fixedGuidanceJSON)) != fixedGuidanceAssetSHA {
		panic("fixed guidance source identity mismatch")
	}
	var source struct {
		ArchiveSHA string `json:"archive_sha256"`
		MemberSHA  string `json:"member_sha256"`
		Blocks     []fixedGuidanceElement
	}
	if err := json.Unmarshal(fixedGuidanceJSON, &source); err != nil || source.ArchiveSHA != fixedGuidanceArchiveSHA || source.MemberSHA != fixedGuidanceWordSHA || len(source.Blocks) != 84 {
		panic("fixed guidance source structure mismatch")
	}
	out := make(map[int]fixedGuidanceElement, len(source.Blocks))
	for _, block := range source.Blocks {
		if _, exists := out[block.D]; exists || block.D < 1 {
			panic("fixed guidance source locator mismatch")
		}
		out[block.D] = block
	}
	return out
}()

func fixedGuidanceSourceBlock(d int) bookdocx.Block {
	source := fixedGuidanceSource[d]
	b := bookdocx.Block{Source: fixedGuidancePrefix + "D" + strconv.Itoa(d)}
	if source.T != 0 {
		b.Table = &bookdocx.Table{Header: true}
		for _, row := range source.Rows {
			b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
		}
	} else {
		b.Paragraph = &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: source.Text}}}
	}
	return b
}

func fixedGuidanceNote(text, rule string) bookdocx.Block {
	b := nativeText(text)
	b.Source = fixedGuidancePrefix + "display/" + rule
	return b
}

func fixedGuidanceNotice(code, text, rule string) []bookdocx.Block {
	return nativeNoticeBlocks(bookdocx.NoticeOwner{Module: code}, fixedGuidancePrefix+"display/"+rule, text)
}

func fixedGuidanceExpected(code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	add := func(ds ...int) {
		for _, d := range ds {
			blocks = append(blocks, fixedGuidanceSourceBlock(d))
		}
	}
	switch code {
	case "B1-02":
		add(2, 3, 4, 5, 6, 7, 9, 10)
	case "B1-03":
		add(15, 16, 17)
		blocks[2].Paragraph.Runs[0].Text = strings.ReplaceAll(fixedGuidanceSource[17].Text, "\u2014", ":")
		blocks[2].Source += "/heading-punctuation"
		text := fixedGuidanceSource[18].Text
		text = text[strings.Index(text, "It also provides"):]
		blocks = append(blocks, fixedGuidanceNote(text, "D18/available-trackers"))
		add(19)
		blocks[len(blocks)-1].Paragraph.Runs[0].Text = strings.ReplaceAll(fixedGuidanceSource[19].Text, "\u2014", ":")
		blocks[len(blocks)-1].Source += "/heading-punctuation"
		blocks = append(blocks, fixedGuidanceNote(strings.SplitN(fixedGuidanceSource[24].Text, ". ", 2)[1], "D24/consultation-sentence"))
		add(26, 27)
	case "B1-11":
		blocks = append(blocks, fixedGuidanceNote("General growth-chart information. This explanation is not an assessment of this child's measurements.", "general-education"))
		for d := 220; d <= 237; d++ {
			add(d)
		}
		for d := 242; d <= 254; d++ {
			add(d)
		}
		blocks = append(blocks, fixedGuidanceNotice(code, fixedGuidanceGrowthGap, "numeric-panels-unavailable")...)
		blocks = append(blocks, fixedGuidanceNotice(code, "Scope of the withheld growth-threshold panels:", "withheld-threshold-scope")...)
		add(260)
	case "B1-17":
		blocks = append(blocks, fixedGuidanceNotice(code, fixedGuidancePortionGap, "general-reference-only")...)
		blocks = append(blocks, fixedGuidanceNote("The general measuring-cup convention in this guide is 250 ml. The supplied household-measure table uses a different cup convention, so its cup entries are withheld pending reconciliation. No recipe amount is changed.", "user-250ml-cup/source-cup-entries-withheld"))
		for d := 316; d <= 328; d++ {
			b := fixedGuidanceSourceBlock(d)
			if d == 319 {
				rows := b.Table.Rows
				b.Table.Rows = append(rows[:3:3], rows[6:]...)
				b.Source += "/T16/rows-1-3-7-8/cup-rows-4-6-withheld"
			}
			blocks = append(blocks, b)
		}
		add(332)
	}
	return blocks
}

func fixedGuidanceExpectedFor(code string, held bool) []bookdocx.Block {
	blocks := fixedGuidanceExpected(code)
	if code != "B1-03" || !held {
		return blocks
	}
	var out []bookdocx.Block
	for _, block := range blocks {
		if !strings.HasPrefix(block.Source, fixedGuidancePrefix+"D19/") {
			out = append(out, block)
		}
	}
	return out
}

func fixedGuidanceParts(blocks []bookdocx.Block) []bookdocx.Block {
	var source []bookdocx.Block
	for _, block := range blocks {
		if strings.HasPrefix(block.Source, "fixed-guidance/") {
			source = append(source, block)
		}
	}
	return source
}

func fixedGuidanceHasEntrySource(d bookdocx.ReaderDocument) bool {
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		for _, entry := range node.Module.Content.Entries {
			if len(fixedGuidanceParts(entry.Blocks)) != 0 {
				return true
			}
		}
	}
	return false
}

func fixedGuidanceDocumentHasSource(d bookdocx.ReaderDocument) bool {
	for _, node := range d.Nodes {
		if node.Module != nil && len(fixedGuidanceParts(node.Module.Content.Blocks)) != 0 {
			return true
		}
	}
	return false
}

func fixedGuidanceModuleExpected(code string, book1 *Book1, book2 *Book2, held bool) ([]bookdocx.Block, error) {
	var blocks []bookdocx.Block
	switch code {
	case "B1-02":
		if len(book1.Letter.Body) != 0 && !reflect.DeepEqual(book1.Letter, letterPage(book1.Child.DisplayName)) {
			blocks = append(blocks, nativeText(book1.Child.DisplayName), nativeText(strings.Join(book1.Letter.Body, "\n\n")))
		}
	case "B1-03":
		if held {
			blocks = append(blocks, nativeText(models.SwallowingReviewMessage))
		} else {
			if book2 == nil {
				return nil, fmt.Errorf("fixed reading guidance requires Book 2 generation context")
			}
			blocks = append(blocks, nativeRecipeIndex(book2.MealSections, nil)...)
			index := recipeLinkIndexSection(ChapterRecipeIndex(book2.MealSections))
			foundIndex := false
			for _, section := range book1.Sections {
				if section.BlockID == "B1-RECIPEINDEX-01" {
					section.StartsPart = false
					if foundIndex || !SectionHasContent(index) || !reflect.DeepEqual(section, index) {
						return nil, fmt.Errorf("fixed guidance source coverage changed at B1-03")
					}
					foundIndex = true
				}
			}
			if foundIndex {
				blocks = append(blocks, nativeSection(index)...)
			}
		}
	case "B1-11":
		var section Section
		for _, candidate := range book1.Sections {
			if candidate.BlockID == "B1-003" {
				section = candidate
			}
		}
		blocks = append(blocks, nativeSection(section)...)
		if len(blocks) == 0 {
			blocks = append(blocks, nativeGapBlock(code, "No applicable provider content was assembled from B1-003 for this child's recorded age and profile."))
		}
		blocks = append(blocks, nativeText("Entered scores and interpretations remain recorded values. Derived WHO results appear separately in the growth assessment. No growth-trend interpretation is calculated."))
	case "B1-17":
		blocks = append(blocks, nativeGapBlocks(code, "Selected recipes retain their source serving grams in Book 2's recipe cards. Recipe-specific household-measure conversions, cooked yields and child-specific portion prescriptions are unavailable.")...)
	default:
		return nil, fmt.Errorf("unknown fixed guidance module %s", code)
	}
	return append(blocks, fixedGuidanceExpectedFor(code, held)...), nil
}

func fixedGuidanceOwner(code string, block bookdocx.Block) nativeFallbackOwner {
	if strings.HasPrefix(block.Source, fixedGuidancePrefix+"display/") {
		return nativeFallbackOwner{Source: "presentation/book1-fixed-guidance", Revision: fixedGuidanceAssetSHA, Field: block.Source}
	}
	return nativeFallbackOwner{Source: "supplied-word/" + code, Revision: fixedGuidanceWordSHA, ArchiveSHA256: fixedGuidanceArchiveSHA, MemberSHA256: fixedGuidanceWordSHA, Field: block.Source}
}

func (n *NativeSet) nativeFixedGuidance(set Set) {
	if n.Books[0].Language != "en" {
		n.Omissions[0] = append(n.Omissions[0], "B1-02/03/11/17: fixed guidance has an English source only; no translated source is bound.")
		return
	}
	held := n.recipeHold != nil || set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		m, ok := n.Books[0].Modules[code]
		if !ok || m.Suppressed || (code == "B1-17" && (n.recipeHold != nil || set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil)) || len(fixedGuidanceParts(m.Blocks)) != 0 {
			continue
		}
		if code == "B1-02" && (len(set.Book1.Letter.Body) == 0 || reflect.DeepEqual(set.Book1.Letter, letterPage(set.Book1.Child.DisplayName))) {
			m.Blocks = nil
		}
		if code == "B1-17" {
			if err := m.ValidateDisplayOmissions(code); err != nil {
				panic(err)
			}
			const old = "Selected recipes retain their source serving grams in Book 2's recipe cards. Household-measure conversions, cooked yields and child-specific portion prescriptions are unavailable."
			for i, b := range m.Blocks {
				if b.Source == "" && b.Paragraph != nil && parentBook2Runs(b.Paragraph.Runs) == old {
					m.Blocks = append([]bookdocx.Block(nil), m.Blocks...)
					replacement := nativeAbsentScope(code, strings.Replace(old, "Household-measure conversions", "Recipe-specific household-measure conversions", 1), "Selected recipes retain their source serving grams in Book 2's recipe cards.")
					if i+1 >= len(m.Blocks) || !m.Blocks[i+1].ProtectedNotice() {
						panic("portion scope is unavailable")
					}
					m.Blocks[i], m.Blocks[i+1] = replacement[0], replacement[1]
				}
			}
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeGapBlock(code, m.Gap))
			m.Gap = ""
		}
		for _, b := range fixedGuidanceExpectedFor(code, held) {
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), fixedGuidanceOwner(code, b), true)
			m.Blocks = append(m.Blocks, b)
		}
		n.Books[0].Modules[code] = m
		switch code {
		case "B1-11":
			n.Omissions[0] = append(n.Omissions[0], "B1-11: supplied D238-241/T9 and D255, D256 first sentence, D257-259/T11/T12 are withheld pending conversion, source-age and reference decisions.")
		case "B1-17":
			n.Omissions[0] = append(n.Omissions[0], "B1-17: supplied T16 cup entries are withheld pending reconciliation; the separately stated 250 ml general convention is an explicit decision. D329-331/T18 requires personal plan data that this input does not provide and is withheld.")
		}
	}
}

func validateFixedGuidance(d bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && (options.ExpectedBook != d.Book || options.ExpectedLanguage != d.Language || (options.ExpectedBook != 1 && options.ExpectedBook != 2) || options.ExpectedLanguage == "") {
		return fmt.Errorf("fixed guidance document identity differs from generation context")
	}
	if d.Book != 1 {
		if fixedGuidanceDocumentHasSource(d) || fixedGuidanceHasEntrySource(d) {
			return fmt.Errorf("fixed Book 1 guidance cannot appear in another book")
		}
		return nil
	}
	if fixedGuidanceHasEntrySource(d) {
		return fmt.Errorf("fixed guidance source cannot appear inside an entry")
	}
	if required && options.Book1 == nil {
		return fmt.Errorf("fixed guidance requires Book 1 generation context")
	}
	if required && d.Language != options.Book1.Metadata.Language {
		return fmt.Errorf("fixed guidance language differs from generation context")
	}
	if required && d.Language != "en" {
		return fmt.Errorf("fixed Book 1 guidance is unavailable in the requested language")
	}
	titles, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
	if err != nil {
		return fmt.Errorf("fixed guidance master titles: %w", err)
	}
	modules := map[string]bookdocx.Module{}
	held := options.Book1 != nil && options.Book1.RecipeHold != nil
	documentHeld := false
	found := false
	bound := fixedGuidanceDocumentHasSource(d)
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		if (required || bound) && (m.Code == "B1-02" || m.Code == "B1-03" || m.Code == "B1-11" || m.Code == "B1-17") {
			if !reflect.DeepEqual(m.Title, titles[m.Code]) {
				return fmt.Errorf("fixed guidance master title changed at %s", m.Code)
			}
		}
		if _, exists := modules[m.Code]; exists && (required || bound) && (m.Code == "B1-02" || m.Code == "B1-03" || m.Code == "B1-11" || m.Code == "B1-17") {
			return fmt.Errorf("fixed guidance module duplicated")
		}
		modules[m.Code] = m.Content
		if m.Code == "B1-03" {
			for _, b := range m.Content.Blocks {
				if b.Paragraph != nil && parentBook2Runs(b.Paragraph.Runs) == models.SwallowingReviewMessage {
					documentHeld = true
				}
			}
		}
		source := fixedGuidanceParts(m.Content.Blocks)
		if len(source) == 0 {
			continue
		}
		found = true
		if d.Book != 1 || d.Language != "en" || d.Version != "v1" || d.TemplateSHA256 != parentBook1MasterSHA || m.Content.Suppressed || m.Content.Gap != "" || len(m.Content.Entries) != 0 {
			return fmt.Errorf("fixed guidance differs from its English Word source at %s", m.Code)
		}
	}
	if (required || bound) && documentHeld != held {
		return fmt.Errorf("fixed guidance hold differs from generation context")
	}
	if required && d.Language == "en" && !found {
		return fmt.Errorf("fixed guidance is absent from the current Book 1 source contract")
	}
	if !found {
		return nil
	}
	if options.Book1 == nil {
		return fmt.Errorf("bound fixed guidance requires Book 1 generation context")
	}
	for code, module := range modules {
		source := fixedGuidanceParts(module.Blocks)
		if len(source) != 0 && !reflect.DeepEqual(source, fixedGuidanceExpectedFor(code, held)) {
			return fmt.Errorf("fixed guidance differs from its English Word source at %s", code)
		}
	}
	if held {
		var other []bookdocx.Block
		for _, b := range modules["B1-03"].Blocks {
			if len(fixedGuidanceParts([]bookdocx.Block{b})) == 0 {
				other = append(other, b)
			}
		}
		if len(d.RecipeReferences) != 0 || !reflect.DeepEqual(other, []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}) {
			return fmt.Errorf("fixed reading guidance must preserve the recipe hold without recipe placeholders")
		}
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		m, exists := modules[code]
		if code == "B1-17" && held {
			if exists && (!m.Suppressed || len(m.Blocks) != 0 || len(m.Entries) != 0 || m.Gap != models.SwallowingReviewMessage) {
				return fmt.Errorf("fixed portion guidance cannot appear during recipe hold")
			}
			continue
		}
		expected, err := fixedGuidanceModuleExpected(code, options.Book1, options.Book2, held)
		if err != nil {
			return err
		}
		if !exists || !reflect.DeepEqual(m.Blocks, expected) {
			return fmt.Errorf("fixed guidance source coverage changed at %s", code)
		}
		for _, b := range m.Blocks {
			if b.Source != "" && !strings.HasPrefix(b.Source, fixedGuidancePrefix) {
				return fmt.Errorf("fixed guidance source identity is unknown at %s", code)
			}
		}
	}
	return nil
}

// ValidatePreparedFixedGuidance checks the prepared view against trusted source and generation context.
func ValidatePreparedFixedGuidance(d bookdocx.ReaderDocument, options ReaderOptions) error {
	return validatePreparedFixedGuidance(d, options, false)
}

// ValidatePreparedFixedGuidanceFromRaw preserves any verified source claim across preparation.
func ValidatePreparedFixedGuidanceFromRaw(raw, prepared bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required {
		if err := validateReaderIdentity(raw.Book, raw.Language, options); err != nil {
			return err
		}
		if err := validateReaderContext(options); err != nil {
			return err
		}
		if err := validateReaderMaster(raw, options); err != nil {
			return err
		}
		if err := validatePairedReferences(raw.RecipeReferences, options); err != nil {
			return err
		}
	}
	if err := validateFixedGuidance(raw, options); err != nil {
		return err
	}
	return validatePreparedFixedGuidance(prepared, options, fixedGuidanceDocumentHasSource(raw))
}

func validatePreparedFixedGuidance(d bookdocx.ReaderDocument, options ReaderOptions, boundBeforePrepare bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required {
		if err := validateReaderIdentity(d.Book, d.Language, options); err != nil {
			return err
		}
		if err := validateReaderContext(options); err != nil {
			return err
		}
		if err := validateReaderMaster(d, options); err != nil {
			return err
		}
		if err := validatePairedReferences(d.RecipeReferences, options); err != nil {
			return err
		}
	}
	if d.Book != 1 {
		if boundBeforePrepare || fixedGuidanceDocumentHasSource(d) || fixedGuidanceHasEntrySource(d) {
			return fmt.Errorf("prepared fixed Book 1 guidance cannot appear in another book")
		}
		return nil
	}
	if fixedGuidanceHasEntrySource(d) {
		return fmt.Errorf("prepared fixed guidance source cannot appear inside an entry")
	}
	bound := fixedGuidanceDocumentHasSource(d)
	if !required && !bound {
		if boundBeforePrepare {
			return fmt.Errorf("prepared fixed guidance lost its verified source binding")
		}
		return nil
	}
	if (required && (options.ExpectedBook != 1 || options.ExpectedLanguage != "en")) || d.Language != "en" || d.Version != "v1" || d.TemplateSHA256 != parentBook1MasterSHA || options.Book1 == nil || options.Book1.Metadata.Language != "en" {
		return fmt.Errorf("prepared fixed guidance identity differs from generation context")
	}
	titles, err := bookdocx.ModuleTitles(1, "en", "v1")
	if err != nil {
		return fmt.Errorf("prepared fixed guidance master titles: %w", err)
	}
	titleParagraphs, err := bookdocx.ModuleTitleParagraphs(1, "en", "v1")
	if err != nil {
		return fmt.Errorf("prepared fixed guidance master title structure: %w", err)
	}
	pairedTitles, err := bookdocx.ModuleTitles(2, "en", "v1")
	if err != nil {
		return fmt.Errorf("prepared fixed guidance paired titles: %w", err)
	}
	options = parentSourceOptions(options)
	labels, err := newParentLabels(options)
	if err != nil {
		return err
	}
	for code, title := range pairedTitles {
		labels.add(code, title)
	}
	for code, title := range titles {
		labels.add(code, title)
	}
	held := options.Book1.RecipeHold != nil
	seen := map[string]bool{}
	for _, node := range d.Nodes {
		m := node.Module
		if m == nil {
			continue
		}
		if m.Code != "B1-02" && m.Code != "B1-03" && m.Code != "B1-11" && m.Code != "B1-17" {
			if len(fixedGuidanceParts(m.Content.Blocks)) != 0 {
				return fmt.Errorf("prepared fixed guidance source is in an unexpected module")
			}
			continue
		}
		if seen[m.Code] {
			return fmt.Errorf("prepared fixed guidance module duplicated")
		}
		seen[m.Code] = true
		if held && m.Code == "B1-17" {
			return fmt.Errorf("prepared fixed portion guidance cannot appear during recipe hold")
		}
		masterTitle := titleParagraphs[m.Code]
		wantTitle := make([]bookdocx.ReaderParagraph, len(masterTitle))
		for i, paragraph := range masterTitle {
			wantTitle[i] = paragraph
			wantTitle[i].Runs = append([]bookdocx.Run(nil), paragraph.Runs...)
			for j := range wantTitle[i].Runs {
				wantTitle[i].Runs[j].Text, err = labels.clean(wantTitle[i].Runs[j].Text, paragraph.SourceSlot)
				if err != nil {
					return fmt.Errorf("prepared fixed guidance title projection: %w", err)
				}
			}
		}
		if !reflect.DeepEqual(m.Title, wantTitle) {
			return fmt.Errorf("prepared fixed guidance master title changed at %s", m.Code)
		}
		expected, err := fixedGuidanceModuleExpected(m.Code, options.Book1, options.Book2, held)
		if err != nil {
			return err
		}
		expected, err = parentBlocks(expected, labels, options, m.Code, "", d.Language)
		if err != nil {
			return fmt.Errorf("prepared fixed guidance projection: %w", err)
		}
		if m.Content.Suppressed || m.Content.Gap != "" || len(m.Content.Entries) != 0 || !reflect.DeepEqual(m.Content.Blocks, expected) {
			return fmt.Errorf("prepared fixed guidance changed at %s", m.Code)
		}
	}
	for _, code := range []string{"B1-02", "B1-03", "B1-11", "B1-17"} {
		if !(held && code == "B1-17") && !seen[code] {
			return fmt.Errorf("prepared fixed guidance is absent at %s", code)
		}
	}
	if held && len(d.RecipeReferences) != 0 {
		return fmt.Errorf("prepared fixed guidance restored held recipe references")
	}
	return nil
}

func fixedGuidanceLegacyBlocks(section Section) ([]bookdocx.Block, error) {
	code := strings.Replace(section.BlockID, "B1-FIXED-", "B1-", 1)
	if section.TemplateID != fixedGuidanceTemplate || (code != "B1-03" && code != "B1-11" && code != "B1-17") || (code == "B1-17" && section.RecipeHold != nil) {
		return nil, fmt.Errorf("unknown or held fixed guidance section")
	}
	return fixedGuidanceExpectedFor(code, section.RecipeHold != nil), nil
}

func parentLegacyFixedGuidance(model any, language string, required bool) (any, error) {
	var b Book1
	switch value := model.(type) {
	case Book1:
		b = value
	case *Book1:
		b = *value
	default:
		return model, nil
	}
	for _, section := range b.Sections {
		if strings.HasPrefix(section.BlockID, "B1-FIXED-") || section.TemplateID == fixedGuidanceTemplate {
			return nil, fmt.Errorf("fixed guidance sections must come from the verified source projection")
		}
		if section.TemplateID == dentalTemplate && !exactDentalSection(section) {
			return nil, fmt.Errorf("legacy dental source section identity changed")
		}
	}
	if !required {
		return model, nil
	}
	if language != "en" || b.Metadata.Language != "en" {
		return nil, fmt.Errorf("fixed Book 1 guidance is unavailable in the requested language")
	}
	if b.RecipeHold != nil {
		applyBook1RecipeHold(&b, b.RecipeHold)
	}
	var letter []string
	for _, block := range fixedGuidanceExpected("B1-02") {
		letter = append(letter, parentBook2Runs(block.Paragraph.Runs))
	}
	if len(b.Letter.Body) != 0 && !reflect.DeepEqual(b.Letter, letterPage(b.Child.DisplayName)) {
		letter = append(letter, b.Letter.Body...)
	}
	b.Letter.Body = letter
	section := func(code, title string) Section {
		return Section{BlockID: strings.Replace(code, "B1-", "B1-FIXED-", 1), TemplateID: fixedGuidanceTemplate, Title: title, RecipeHold: b.RecipeHold, StartsPart: true}
	}
	sections := []Section{section("B1-03", "How to use both books")}
	growth, portion := false, b.RecipeHold != nil
	for _, original := range b.Sections {
		sections = append(sections, original)
		if original.BlockID == "B1-003" && !growth {
			sections = append(sections, section("B1-11", "Percentile and Z-score"))
			growth = true
		}
		if original.BlockID == "B1-005" && !portion {
			sections = append(sections, section("B1-17", "Portion guide"))
			portion = true
		}
	}
	if !growth {
		sections = append(sections, section("B1-11", "Percentile and Z-score"))
	}
	if !portion {
		sections = append(sections, section("B1-17", "Portion guide"))
	}
	b.Sections = sections
	return b, nil
}
