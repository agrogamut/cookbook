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

const fixedMealtimeWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const fixedMealtimeArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const fixedMealtimeAssetSHA = "bed6605a2a7c4da5a109a8011b762b2e549dac868d83fe3ff36b7264d30fceb3"
const fixedMealtimePrefix = "supplied-word/fixed-mealtime/" + fixedMealtimeWordSHA + "/word/document.xml/"
const fixedMealtimeScopePrefix = "presentation/fixed-mealtime/hold/"
const fixedMealtimeTemplate = "B1-FIXED-MEALTIME"

//go:embed assets/feeding-forms-word.json
var fixedMealtimeData []byte

type fixedMealtimeItem struct {
	D, T  int
	Kind  string
	Text  string
	Style string `json:"paragraph_style"`
	List  bool   `json:"list_item"`
	Runs  []bookdocx.Run
	Rows  [][]string
}

type fixedMealtimeExcerpt struct {
	ArchiveSHA string `json:"archive_sha256"`
	Member     string
	MemberSHA  string `json:"member_sha256"`
	Blocks     []fixedMealtimeItem
}

var fixedMealtimeSource = func() fixedMealtimeExcerpt {
	var source fixedMealtimeExcerpt
	if fmt.Sprintf("%x", sha256.Sum256(fixedMealtimeData)) != fixedMealtimeAssetSHA {
		panic("fixed mealtime source identity mismatch")
	}
	if err := json.Unmarshal(fixedMealtimeData, &source); err != nil || source.ArchiveSHA != fixedMealtimeArchiveSHA || source.MemberSHA != fixedMealtimeWordSHA || len(source.Blocks) != 112 {
		panic("fixed mealtime source structure mismatch")
	}
	return source
}()

func fixedMealtimeModule(d int) string {
	if d >= 421 && d <= 470 {
		return "B1-29"
	}
	if d >= 471 && d <= 532 {
		return "B1-30"
	}
	return ""
}

func fixedMealtimeBlocks(code string, held bool) []bookdocx.Block {
	var blocks []bookdocx.Block
	if held {
		for i, text := range []string{models.SwallowingReviewMessage, heldStageReferenceScope} {
			b := nativeText(text)
			b.Source = fixedMealtimeScopePrefix + code + "/" + strconv.Itoa(i)
			blocks = append(blocks, b)
		}
	}
	for _, item := range fixedMealtimeSource.Blocks {
		if fixedMealtimeModule(item.D) != code || (item.Kind == "p" && item.Text == "") {
			continue
		}
		// Prospective plans cannot stand in for a recorded specialist plan.
		if held && (item.D == 444 || item.D == 445 || item.D == 491 || item.D == 492) {
			continue
		}
		block := bookdocx.Block{Source: fixedMealtimePrefix + "D" + strconv.Itoa(item.D)}
		if item.Kind == "tbl" {
			rows := make([][]string, len(item.Rows))
			for i, row := range item.Rows {
				rows[i] = append([]string(nil), row...)
			}
			block.Table = &bookdocx.Table{Header: true, Writable: item.T != 21, Rows: rows}
		} else {
			block.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), item.Runs...)}
			if item.D == 421 || item.D == 471 {
				block.Paragraph.Runs = []bookdocx.Run{{Text: strings.TrimPrefix(item.Text, code+" \u2014 "), Bold: true}}
			}
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func fixedMealtimeParts(module bookdocx.Module) (source, provider []bookdocx.Block) {
	for _, block := range module.Blocks {
		if strings.HasPrefix(block.Source, fixedMealtimePrefix) || strings.HasPrefix(block.Source, fixedMealtimeScopePrefix) {
			source = append(source, block)
		} else {
			provider = append(provider, block)
		}
	}
	return
}

func (n *NativeSet) nativeFixedMealtimeSource(selected bool) {
	for _, code := range []string{"B1-29", "B1-30"} {
		module, ok := n.Books[0].Modules[code]
		if !ok || module.Suppressed {
			continue
		}
		if code == "B1-29" && !selected {
			n.Books[0].Modules[code] = bookdocx.Module{Suppressed: true, Gap: "Picky eating or food refusal guidance was not selected for this copy."}
			continue
		}
		if n.Books[0].Language != "en" {
			n.Omissions[0] = append(n.Omissions[0], code+": fixed mealtime source is English only; no translated source is bound.")
			continue
		}
		if source, _ := fixedMealtimeParts(module); len(source) > 0 {
			continue
		}
		if module.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+module.Gap)
			module.Blocks = append(module.Blocks, nativeGapBlock(code, module.Gap))
			module.Gap = ""
		}
		if n.recipeHold != nil {
			omission := "D444-D445/T23 food exposure plan"
			if code == "B1-30" {
				omission = "D491-D492/T25 planned meal timing table"
			}
			n.Omissions[0] = append(n.Omissions[0], code+": "+omission+" omitted while recipes are held; structured prescribed-plan input is unavailable.")
		}
		for _, block := range fixedMealtimeBlocks(code, n.recipeHold != nil) {
			owner := nativeFallbackOwner{Source: "supplied-word/fixed-mealtime", Revision: fixedMealtimeWordSHA, ArchiveSHA256: fixedMealtimeArchiveSHA, MemberSHA256: fixedMealtimeWordSHA, Field: block.Source}
			if strings.HasPrefix(block.Source, fixedMealtimeScopePrefix) {
				owner = nativeFallbackOwner{Source: "presentation/recipe-hold", Revision: nativeObjectHash(block), Field: block.Source}
			}
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{block}, len(module.Blocks), owner, true)
			module.Blocks = append(module.Blocks, block)
		}
		n.Books[0].Modules[code] = module
	}
}

func fixedMealtimeProviderBlocks(code string, b Book1) []bookdocx.Block {
	if b.RecipeHold != nil {
		applyBook1RecipeHold(&b, b.RecipeHold)
	}
	sections := make(map[string]Section, len(b.Sections))
	for _, section := range b.Sections {
		sections[section.BlockID] = section
	}
	ids := []string{"B1-007"}
	if code == "B1-29" {
		ids = append(ids, "B1-019")
	}
	var blocks []bookdocx.Block
	for _, id := range ids {
		if section, ok := sections[id]; ok {
			blocks = append(blocks, nativeSection(section)...)
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, nativeGapBlock(code, "No applicable provider content was assembled from "+strings.Join(ids, ", ")+" for this child's recorded age and profile."))
	}
	return blocks
}

func fixedMealtimeLabels(language string, options ReaderOptions) (*parentLabels, error) {
	labels, err := newParentLabels(options)
	if err != nil {
		return nil, err
	}
	identity := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: language, Version: "v1"}}
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return nil, err
	}
	if err := prepareParentNavigation(&identity, labels, current); err != nil {
		return nil, err
	}
	titles, err := bookdocx.ModuleTitles(1, language, "v1")
	if err != nil {
		return nil, err
	}
	for id, title := range titles {
		labels.add(id, title)
	}
	return labels, nil
}

func fixedMealtimePreparedProviderBlocks(code string, b Book1, options ReaderOptions) ([]bookdocx.Block, error) {
	labels, err := fixedMealtimeLabels(b.Metadata.Language, options)
	if err != nil {
		return nil, err
	}
	return parentBlocks(fixedMealtimeProviderBlocks(code, b), labels, options, code, "", b.Metadata.Language)
}

func validateFixedMealtimeSource(doc bookdocx.ReaderDocument, options ReaderOptions) error {
	return validateFixedMealtimeProjection(doc, options, false)
}

func fixedMealtimeClaims(doc bookdocx.ReaderDocument) map[string]bool {
	claims := map[string]bool{}
	for _, node := range doc.Nodes {
		if node.Module != nil {
			source, _ := fixedMealtimeParts(node.Module.Content)
			if len(source) > 0 {
				claims[node.Module.Code] = true
			}
		}
	}
	return claims
}

func validateFixedMealtimePrepared(doc bookdocx.ReaderDocument, options ReaderOptions, claims map[string]bool) error {
	if err := validateFixedMealtimeProjection(doc, options, true); err != nil {
		return err
	}
	if !reflect.DeepEqual(claims, fixedMealtimeClaims(doc)) {
		return fmt.Errorf("fixed mealtime claimed source changed during preparation")
	}
	return nil
}

func fixedMealtimeReserved(block bookdocx.Block) bool {
	return strings.HasPrefix(block.Source, "supplied-word/fixed-mealtime") || strings.HasPrefix(block.Source, "presentation/fixed-mealtime") || strings.HasPrefix(block.Role, "fixed-mealtime")
}

func validateFixedMealtimeProjection(doc bookdocx.ReaderDocument, options ReaderOptions, prepared bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && ((options.ExpectedBook != 1 && options.ExpectedBook != 2) || options.ExpectedBook != doc.Book || options.ExpectedLanguage == "" || options.ExpectedLanguage != doc.Language) {
		return fmt.Errorf("fixed mealtime document identity differs from generation context")
	}
	if required && doc.Book == 1 && options.Book1 == nil {
		return fmt.Errorf("fixed mealtime source requires Book 1 generation context")
	}
	if required && doc.Book == 1 && options.Book1.Metadata.Language != doc.Language {
		return fmt.Errorf("fixed mealtime source language differs from generation context")
	}
	if required && doc.Book == 1 && doc.Language != "en" {
		return fmt.Errorf("fixed mealtime source unavailable: supplied English source has no translation for %s", doc.Language)
	}
	held := options.Book1 != nil && options.Book1.RecipeHold != nil
	if required && doc.Book == 1 && !held {
		for _, node := range doc.Nodes {
			if node.Module == nil || node.Module.Code != "B1-03" {
				continue
			}
			for _, block := range node.Module.Content.Blocks {
				if block.Paragraph != nil && parentBook2Runs(block.Paragraph.Runs) == models.SwallowingReviewMessage {
					return fmt.Errorf("fixed mealtime hold notice differs from generation context")
				}
			}
		}
	}
	seen := map[string]bool{}
	var expectedTitles map[string][]bookdocx.ReaderParagraph
	destinations := map[string]bool{}
	for _, node := range doc.Nodes {
		m := node.Module
		if m == nil {
			continue
		}
		for _, entry := range m.Content.Entries {
			for _, block := range entry.Blocks {
				if fixedMealtimeReserved(block) {
					return fmt.Errorf("fixed mealtime source claim is misplaced in an entry")
				}
			}
		}
		for _, block := range m.Content.Blocks {
			if fixedMealtimeReserved(block) && (m.Code != "B1-29" && m.Code != "B1-30" || block.Role != "" || !strings.HasPrefix(block.Source, fixedMealtimePrefix) && !strings.HasPrefix(block.Source, fixedMealtimeScopePrefix)) {
				return fmt.Errorf("fixed mealtime source claim is misplaced or unknown in %s", m.Code)
			}
		}
		if m.Code == "B1-29" || m.Code == "B1-30" {
			if destinations[m.Code] {
				return fmt.Errorf("fixed mealtime destination is duplicated in %s", m.Code)
			}
			destinations[m.Code] = true
		}
		source, provider := fixedMealtimeParts(m.Content)
		if required && doc.Book == 1 && m.Code == "B1-29" && !options.Book1.FoodRefusalSelected {
			return fmt.Errorf("fixed mealtime unselected B1-29 was present")
		}
		if m.Code == "B1-29" || m.Code == "B1-30" {
			for _, b := range provider {
				if b.Source != "" {
					return fmt.Errorf("fixed mealtime source identity is unknown in %s", m.Code)
				}
			}
		}
		if len(source) == 0 {
			continue
		}
		if options.Book1 == nil || options.Book1.Metadata.Language != doc.Language {
			return fmt.Errorf("fixed mealtime claimed source requires matching Book 1 generation context")
		}
		if m.Code == "B1-29" || m.Code == "B1-30" {
			manifest, manifestErr := bookdocx.Bindings(1, doc.Language, "v1")
			if manifestErr != nil || doc.Version != "v1" || doc.TemplateSHA256 != manifest.SHA256 {
				return fmt.Errorf("fixed mealtime master identity differs from pinned binding")
			}
			if expectedTitles == nil {
				expectedTitles, err = bookdocx.FixedMealtimeMasterTitles(doc.Language, "v1")
				if err != nil {
					return fmt.Errorf("fixed mealtime title source: %w", err)
				}
				if prepared {
					labels, labelErr := fixedMealtimeLabels(doc.Language, options)
					if labelErr != nil {
						return fmt.Errorf("fixed mealtime prepared title labels: %w", labelErr)
					}
					for code, paragraphs := range expectedTitles {
						for i := range paragraphs {
							for j := range paragraphs[i].Runs {
								paragraphs[i].Runs[j].Text, labelErr = labels.clean(paragraphs[i].Runs[j].Text, paragraphs[i].SourceSlot)
								if labelErr != nil {
									return fmt.Errorf("fixed mealtime prepared title: %w", labelErr)
								}
							}
						}
						expectedTitles[code] = paragraphs
					}
				}
			}
			if !reflect.DeepEqual(m.Title, expectedTitles[m.Code]) {
				return fmt.Errorf("fixed mealtime title differs from pinned master in %s", m.Code)
			}
		}
		if options.Book1 != nil {
			expected := fixedMealtimeProviderBlocks(m.Code, *options.Book1)
			if prepared {
				expected, err = fixedMealtimePreparedProviderBlocks(m.Code, *options.Book1, options)
				if err != nil {
					return fmt.Errorf("fixed mealtime prepared provider context: %w", err)
				}
			}
			if !reflect.DeepEqual(provider, expected) {
				return fmt.Errorf("fixed mealtime provider context differs from Book 1 in %s", m.Code)
			}
		}
		if m.Code == "B1-29" && (options.Book1 == nil || !options.Book1.FoodRefusalSelected) {
			return fmt.Errorf("fixed mealtime food refusal source was not selected")
		}
		if seen[m.Code] || (m.Code != "B1-29" && m.Code != "B1-30") || doc.Book != 1 || doc.Language != "en" || m.Content.Gap != "" || len(m.Content.Entries) > 0 || !reflect.DeepEqual(source, fixedMealtimeBlocks(m.Code, held)) {
			return fmt.Errorf("fixed mealtime source differs from its English Book 1 binding in %s", m.Code)
		}
		seen[m.Code] = true
	}
	if required && doc.Book == 1 && doc.Language == "en" {
		if !seen["B1-30"] {
			return fmt.Errorf("fixed mealtime source missing from B1-30")
		}
		if options.Book1.FoodRefusalSelected && !seen["B1-29"] {
			return fmt.Errorf("fixed mealtime source missing from B1-29")
		}
	}
	return nil
}

func parentLegacyFixedMealtime(model any, meta Metadata, required bool) (any, error) {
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
		if section.TemplateID == fixedMealtimeTemplate || section.BlockID == "B1-29" || section.BlockID == "B1-30" {
			return nil, fmt.Errorf("fixed mealtime legacy source must be bound from the verified excerpt")
		}
	}
	if !required {
		return model, nil
	}
	if b.Metadata.Language != "" && b.Metadata.Language != meta.Language {
		return nil, fmt.Errorf("fixed mealtime legacy language differs from model")
	}
	if meta.Language != "en" {
		return nil, fmt.Errorf("fixed mealtime source unavailable: supplied English source has no translation for %s", meta.Language)
	}
	sections := make([]Section, 0, len(b.Sections)+2)
	if b.Sections == nil {
		sections = nil
	}
	appendForms := func() {
		if meta.Language != "en" {
			return
		}
		for _, code := range []string{"B1-29", "B1-30"} {
			if code == "B1-29" && !b.FoodRefusalSelected {
				continue
			}
			blocks := fixedMealtimeBlocks(code, false)
			sections = append(sections, Section{BlockID: code, TemplateID: fixedMealtimeTemplate, Title: parentBook2Runs(blocks[0].Paragraph.Runs), RecipeHold: b.RecipeHold})
		}
	}
	inserted := false
	hasAnchor := false
	for _, section := range b.Sections {
		hasAnchor = hasAnchor || section.BlockID == "B1-007"
	}
	for _, section := range b.Sections {
		if section.BlockID == "B1-019" && !b.FoodRefusalSelected {
			continue
		}
		if !hasAnchor && !inserted && section.BookOrder > 7 {
			appendForms()
			inserted = true
		}
		sections = append(sections, section)
		if section.BlockID == "B1-007" && !inserted {
			appendForms()
			inserted = true
		}
	}
	if !inserted {
		appendForms()
	}
	b.Sections = sections
	return b, nil
}

type FoodRefusalSelectionAudit struct {
	ExpectedBook     int      `json:"expected_book"`
	ExpectedLanguage string   `json:"expected_language"`
	Contract         string   `json:"contract"`
	Expected         []string `json:"expected_modules"`
	Gaps             []string `json:"gaps"`
	Requested        bool     `json:"requested"`
	Effective        bool     `json:"effective"`
	State            string   `json:"state"`
	PrintedModules   []string `json:"printed_modules"`
}

func validateFixedMealtimeAudit(d bookdocx.ReaderDocument, options ReaderOptions) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if !required || options.Book1 == nil || options.ExpectedBook != 1 {
		return fmt.Errorf("prepared fixed mealtime audit requires current Book 1 generation context")
	}
	if options.Book2 == nil || options.Book2.Metadata.Language != options.ExpectedLanguage {
		return fmt.Errorf("prepared fixed mealtime audit requires matching paired Book 2 generation context")
	}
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
	return validateFixedMealtimeProjection(d, options, true)
}

func PreparedFoodRefusalSelection(d bookdocx.ReaderDocument, options ReaderOptions) (FoodRefusalSelectionAudit, error) {
	if options.Book1 == nil {
		return FoodRefusalSelectionAudit{}, fmt.Errorf("prepared fixed mealtime audit requires Book 1 generation context")
	}
	b := *options.Book1
	a := FoodRefusalSelectionAudit{ExpectedBook: 1, ExpectedLanguage: b.Metadata.Language, Contract: "current", Requested: b.FoodRefusalSelected, State: "not_selected", Expected: []string{}, Gaps: []string{}, PrintedModules: []string{}}
	if b.FoodRefusalSelected {
		a.State = "unavailable"
		a.Expected = append(a.Expected, "B1-29")
		if b.Metadata.Language != "en" {
			a.Gaps = append(a.Gaps, "B1-29: supplied English source has no translation")
		} else if b.RecipeHold != nil {
			a.Gaps = append(a.Gaps, "B1-29: D444-D445/T23 omitted during swallowing hold")
		}
	}
	if err := validateFixedMealtimeAudit(d, options); err != nil {
		return a, err
	}
	for _, node := range d.Nodes {
		if node.Module == nil || node.Module.Code != "B1-29" {
			continue
		}
		source, _ := fixedMealtimeParts(node.Module.Content)
		if len(source) > 0 {
			a.PrintedModules = append(a.PrintedModules, "B1-29")
			a.Effective = true
		}
	}
	if a.Requested {
		a.State = "unavailable"
		if a.Effective {
			a.State = "selected"
		}
	}
	return a, nil
}

type FeedingFormsSourceAudit struct {
	Contract         string   `json:"contract"`
	ExpectedBook     int      `json:"expected_book"`
	ExpectedLanguage string   `json:"expected_language"`
	ExpectedModules  []string `json:"expected_modules"`
	PrintedModules   []string `json:"printed_modules"`
	Gaps             []string `json:"gaps"`
}

func PreparedFeedingFormsSource(d bookdocx.ReaderDocument, options ReaderOptions) (FeedingFormsSourceAudit, error) {
	if options.Book1 == nil {
		return FeedingFormsSourceAudit{}, fmt.Errorf("prepared fixed mealtime audit requires Book 1 generation context")
	}
	b := *options.Book1
	a := FeedingFormsSourceAudit{Contract: "current", ExpectedBook: 1, ExpectedLanguage: b.Metadata.Language, ExpectedModules: []string{}, PrintedModules: []string{}, Gaps: []string{}}
	if b.FoodRefusalSelected {
		a.ExpectedModules = append(a.ExpectedModules, "B1-29")
	}
	a.ExpectedModules = append(a.ExpectedModules, "B1-30")
	if b.Metadata.Language != "en" {
		for _, code := range a.ExpectedModules {
			a.Gaps = append(a.Gaps, code+": supplied English source has no translation")
		}
	} else if b.RecipeHold != nil {
		if b.FoodRefusalSelected {
			a.Gaps = append(a.Gaps, "B1-29: D444-D445/T23 omitted during swallowing hold")
		}
		a.Gaps = append(a.Gaps, "B1-30: D491-D492/T25 omitted during swallowing hold")
	}
	if err := validateFixedMealtimeAudit(d, options); err != nil {
		return a, err
	}
	for _, node := range d.Nodes {
		if node.Module == nil || (node.Module.Code != "B1-29" && node.Module.Code != "B1-30") {
			continue
		}
		source, _ := fixedMealtimeParts(node.Module.Content)
		if len(source) > 0 {
			a.PrintedModules = append(a.PrintedModules, node.Module.Code)
		}
	}
	return a, nil
}
