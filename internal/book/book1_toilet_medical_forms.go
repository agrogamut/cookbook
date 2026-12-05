package book

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const toiletMedicalWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const toiletMedicalArchiveSHA = "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487"
const toiletMedicalSourceFamily = "supplied-word/toilet-medical/"
const toiletMedicalSourcePrefix = toiletMedicalSourceFamily + toiletMedicalWordSHA + "/word/document.xml/"
const toiletMedicalTemplate = "B1-TOILET-MEDICAL-SOURCE-01"
const toiletMedicalGapTemplate = "B1-TOILET-MEDICAL-GAP-01"
const toiletMedicalMasterSHA = "04ac1c951c0600fc77918a761b39314281822f08e889e96dcaa0ece333376dc7"
const toiletMedicalMasterPrefix = toiletMedicalSourceFamily + toiletMedicalMasterSHA + "/word/document.xml/T9/R6/"
const toiletMedicalConstipationAgeGap = "Recorded constipation support is outside its source age range of 12 to 216 completed months."

type toiletMedicalSelection struct {
	Training, Constipation, BedWetting bool
}

func toiletMedicalSelected(b *Book1) toiletMedicalSelection {
	if b == nil {
		return toiletMedicalSelection{}
	}
	return toiletMedicalSelection{b.ToiletTrainingSelected, toiletMedicalConstipationProviderEligible(*b), b.BedWettingSelected}
}

func toiletMedicalConstipationProviderEligible(b Book1) bool {
	return b.ConstipationSelected && b.Child.AgeMonths >= 12 && b.Child.AgeMonths <= 216
}

func toiletMedicalUnmappedRecordedTracker(b Book1) bool {
	for _, section := range b.Sections {
		unmapped := section.BlockID == "B1-017" && !toiletMedicalConstipationProviderEligible(b) ||
			section.BlockID == "B1-023" || section.BlockID == "B1-024"
		if unmapped && toiletMedicalHasRecordedTracker(section) {
			return true
		}
	}
	return false
}

func (s toiletMedicalSelection) includes(code string) bool {
	switch code {
	case "B1-37", "B1-38", "B1-41":
		return s.Training
	case "B1-40":
		return s.Constipation || s.BedWetting
	}
	return false
}

//go:embed assets/toilet-medical-forms.json
var toiletMedicalSourceJSON []byte

type toiletMedicalElement struct {
	D, Table   int
	Kind, Text string
	Runs       []bookdocx.Run
	Rows       [][]string
}

var toiletMedicalSource = func() []toiletMedicalElement {
	var source struct {
		Archive     string   `json:"archive_sha256"`
		Member      string   `json:"member_sha256"`
		Master      string   `json:"master_sha256"`
		MasterCells []string `json:"master_cells"`
		Blocks      []toiletMedicalElement
	}
	if fmt.Sprintf("%x", sha256.Sum256(toiletMedicalSourceJSON)) != "7a60b58e514e61ac6993364943876241104fa27ae8fe7ccf26a175cea72ecb0e" {
		panic("toilet and medical form source identity mismatch")
	}
	if err := json.Unmarshal(toiletMedicalSourceJSON, &source); err != nil || source.Archive != toiletMedicalArchiveSHA || source.Member != toiletMedicalWordSHA || source.Master != toiletMedicalMasterSHA || !reflect.DeepEqual(source.MasterCells, []string{"B1-41", "Progress tracker", "Dates, successes, accidents, barriers and next action."}) || len(source.Blocks) != 152 {
		panic("toilet and medical form source structure mismatch")
	}
	return source.Blocks
}()

func toiletMedicalBlocks(code string, selected toiletMedicalSelection) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, e := range toiletMedicalSource {
		include := false
		switch code {
		case "B1-37":
			include = e.D == 726 || e.D == 727 || e.D >= 730 && e.D <= 739
		case "B1-38":
			include = e.D >= 772 && e.D <= 804 || e.D == 807
		case "B1-40":
			include = e.D >= 869 && e.D <= 871 || e.D == 878 || e.D == 879
		case "B1-41":
			include = e.D == 805 || e.D == 806
		}
		if !include {
			continue
		}
		b := bookdocx.Block{Source: toiletMedicalSourcePrefix + "D" + strconv.Itoa(e.D)}
		if e.Kind == "tbl" {
			b.Source += "/T" + strconv.Itoa(e.Table)
			b.Table = &bookdocx.Table{Header: true, Writable: e.Table != 46}
			for i, row := range e.Rows {
				if e.Table == 46 && i > 0 && (i <= 4 && !selected.Constipation || i > 4 && !selected.BedWetting) {
					continue
				}
				b.Table.Rows = append(b.Table.Rows, append([]string(nil), row...))
			}
		} else {
			b.Paragraph = &bookdocx.Paragraph{Runs: append([]bookdocx.Run(nil), e.Runs...)}
		}
		blocks = append(blocks, b)
	}
	if code == "B1-41" {
		blocks = append(blocks, bookdocx.Block{Source: toiletMedicalMasterPrefix + "successes-barriers-next-action", Table: &bookdocx.Table{
			Header: true, Writable: true, Rows: [][]string{{"Successes", "Barriers", "Next action"}, {"", "", ""}},
		}})
	}
	return blocks
}

func toiletMedicalExpectedMedicalBlocks(b Book1) []bookdocx.Block {
	selected := toiletMedicalSelected(&b)
	ageGap := b.ConstipationSelected && !selected.Constipation
	if !selected.includes("B1-40") {
		if ageGap {
			return []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)}
		}
		return nil
	}
	sections := map[string]Section{}
	for _, section := range b.Sections {
		sections[section.BlockID] = section
	}
	var blocks []bookdocx.Block
	for _, id := range []string{"B1-017", "B1-024"} {
		if id == "B1-017" && !selected.Constipation || id == "B1-024" && !selected.BedWetting {
			continue
		}
		if section, ok := sections[id]; ok {
			if b.RecipeHold != nil {
				section.RecipeHold = b.RecipeHold
			}
			if id == "B1-024" {
				section = toiletMedicalProviderSection(section)
			}
			blocks = append(blocks, nativeSection(section)...)
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, nativeGapBlock("B1-40", "No applicable provider content was assembled from B1-017, B1-024 for this child's recorded age and profile."))
	}
	if ageGap {
		blocks = append(blocks, nativeText(toiletMedicalConstipationAgeGap))
	}
	return append(blocks, toiletMedicalBlocks("B1-40", selected)...)
}

func toiletMedicalExpectedTrainingBlocks(b Book1, code string) []bookdocx.Block {
	var section *Section
	for _, candidate := range b.Sections {
		if candidate.BlockID == "B1-023" {
			copy := candidate
			section = &copy
		}
	}
	var blocks []bookdocx.Block
	if section != nil {
		if b.RecipeHold != nil {
			section.RecipeHold = b.RecipeHold
		}
		blocks = nativeSection(toiletMedicalProviderSection(*section))
	}
	if len(blocks) == 0 {
		blocks = append(blocks, nativeGapBlock(code, "No applicable provider content was assembled from B1-023 for this child's recorded age and profile."))
	}
	return append(blocks, toiletMedicalBlocks(code, toiletMedicalSelected(&b))...)
}

func toiletMedicalExpectedDocument(options ReaderOptions, prepared bool) (map[string]bookdocx.ReaderModule, error) {
	bindings, err := bookdocx.Bindings(1, "en", "v1")
	if err != nil {
		return nil, err
	}
	b := *options.Book1
	selected := toiletMedicalSelected(&b)
	ageGap := b.ConstipationSelected && !selected.Constipation
	req := bookdocx.Request{Book: 1, Language: "en", Version: "v1", Modules: map[string]bookdocx.Module{}}
	for _, binding := range bindings.Bindings {
		req.Modules[binding.Code] = bookdocx.Module{Gap: "Source unavailable."}
	}
	for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
		if !selected.includes(code) && !(code == "B1-40" && ageGap) {
			req.Modules[code] = bookdocx.Module{Suppressed: true, Gap: "This topic was not selected for this book."}
			continue
		}
		blocks := toiletMedicalExpectedTrainingBlocks(b, code)
		if code == "B1-40" {
			blocks = toiletMedicalExpectedMedicalBlocks(b)
		}
		req.Modules[code] = bookdocx.Module{Blocks: blocks}
	}
	expected, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		return nil, fmt.Errorf("independent toilet source document: %w", err)
	}
	if expected.TemplateSHA256 != toiletMedicalMasterSHA {
		return nil, fmt.Errorf("independent toilet source master identity changed")
	}
	if prepared {
		expected, err = PrepareParentReader(specialCareExpectedRows(expected, options), options)
		if err != nil {
			return nil, fmt.Errorf("independent prepared toilet source: %w", err)
		}
	}
	modules := map[string]bookdocx.ReaderModule{}
	for _, node := range expected.Nodes {
		if node.Module != nil {
			modules[node.Module.Code] = *node.Module
		}
	}
	return modules, nil
}

func (n *NativeSet) nativeToiletMedicalForms(b Book1) {
	selected := toiletMedicalSelected(&b)
	ageGap := b.ConstipationSelected && !selected.Constipation
	if ageGap {
		n.Omissions[0] = append(n.Omissions[0], "B1-40: "+toiletMedicalConstipationAgeGap)
	}
	for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
		if !selected.includes(code) {
			if code == "B1-40" && ageGap {
				n.Books[0].Modules[code] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)}}
				continue
			}
			reason := "This topic was not selected for this book."
			n.Books[0].Modules[code] = bookdocx.Module{Suppressed: true, Gap: reason}
			continue
		}
		for _, section := range b.Sections {
			if ((code == "B1-37" || code == "B1-38" || code == "B1-41") && section.BlockID == "B1-023" || code == "B1-40" && selected.BedWetting && section.BlockID == "B1-024") && toiletMedicalHasRecordedTracker(section) {
				reason := "Recorded tracker values require a verified mapping before these forms can be rendered."
				n.Omissions[0] = append(n.Omissions[0], code+": "+reason)
				n.Books[0].Modules[code] = bookdocx.Module{Gap: reason}
				break
			}
		}
		if m := n.Books[0].Modules[code]; m.Gap == "Recorded tracker values require a verified mapping before these forms can be rendered." {
			continue
		}
		if n.Books[0].Language != "en" {
			n.Omissions[0] = append(n.Omissions[0], code+": exact supplied toilet and medical forms are available only in English; no translated source is bound.")
			if code == "B1-40" && selected.Constipation != selected.BedWetting {
				if ageGap {
					n.Books[0].Modules[code] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)}}
				} else {
					n.Books[0].Modules[code] = bookdocx.Module{Suppressed: true, Gap: "The selected medical topic is not available in this language."}
				}
			}
			continue
		}
		m, ok := n.Books[0].Modules[code]
		if !ok || m.Suppressed {
			n.Omissions[0] = append(n.Omissions[0], code+": supplied form destination is unavailable.")
			continue
		}
		present := false
		for _, b := range m.Blocks {
			present = present || strings.HasPrefix(b.Source, toiletMedicalSourceFamily)
		}
		if present {
			continue
		}
		if m.Gap != "" {
			n.Omissions[0] = append(n.Omissions[0], code+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeGapBlock(code, m.Gap))
			m.Gap = ""
		}
		if code == "B1-40" && ageGap {
			m.Blocks = append(m.Blocks, nativeText(toiletMedicalConstipationAgeGap))
		}
		for _, b := range toiletMedicalBlocks(code, selected) {
			owner := nativeFallbackOwner{
				Source: "supplied-word/" + code, Revision: toiletMedicalWordSHA,
				ArchiveSHA256: toiletMedicalArchiveSHA, MemberSHA256: toiletMedicalWordSHA, Field: b.Source,
			}
			if strings.HasPrefix(b.Source, toiletMedicalMasterPrefix) {
				owner = nativeFallbackOwner{Source: "supplied-master/" + code, Revision: toiletMedicalMasterSHA, MemberSHA256: toiletMedicalMasterSHA, Field: b.Source}
			}
			n.nativeOwnBlocks(nativeModulePath(1, code), []bookdocx.Block{b}, len(m.Blocks), owner, true)
			m.Blocks = append(m.Blocks, b)
		}
		n.Books[0].Modules[code] = m
	}
}

func validateToiletMedicalSource(d bookdocx.ReaderDocument, options ReaderOptions) error {
	return validateToiletMedicalProjection(d, options, false)
}

func validateToiletMedicalProjection(d bookdocx.ReaderDocument, options ReaderOptions, prepared bool) error {
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if required && d.Book == 1 && options.Book1 == nil {
		return fmt.Errorf("toilet and medical selection context is missing")
	}
	if required && d.Book == 1 && options.Book1 != nil && toiletMedicalUnmappedRecordedTracker(*options.Book1) {
		return fmt.Errorf("tracker values require a verified mapping")
	}
	if required && ((options.ExpectedBook != 1 && options.ExpectedBook != 2) || options.ExpectedLanguage == "" || d.Book != options.ExpectedBook || d.Language != options.ExpectedLanguage) {
		return fmt.Errorf("reader document differs from its expected book or language")
	}
	selected := toiletMedicalSelected(options.Book1)
	ageGap := options.Book1 != nil && options.Book1.ConstipationSelected && !selected.Constipation
	if required && d.Book == 1 && d.Language != "en" && (ageGap || selected.Training || selected.Constipation || selected.BedWetting) {
		return fmt.Errorf("selected toilet or medical source is unavailable in this language")
	}
	var expectedModules map[string]bookdocx.ReaderModule
	if required && d.Book == 1 && d.Language == "en" && (selected.Training || selected.Constipation || selected.BedWetting || ageGap) {
		expectedModules, err = toiletMedicalExpectedDocument(options, prepared)
		if err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	modules := map[string]bool{}
	if required && d.Book == 1 && d.Language == "en" && (selected.Training || selected.Constipation || selected.BedWetting || ageGap) && (d.Version != "v1" || d.TemplateSHA256 != toiletMedicalMasterSHA) {
		return fmt.Errorf("toilet and medical master identity changed")
	}
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		owned := m.Code == "B1-37" || m.Code == "B1-38" || m.Code == "B1-40" || m.Code == "B1-41"
		if owned {
			if modules[m.Code] {
				return fmt.Errorf("duplicate toilet or medical module")
			}
			modules[m.Code] = true
		}
		ageGapOnly := m.Code == "B1-40" && ageGap && reflect.DeepEqual(m.Content.Blocks, []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)}) && m.Content.Gap == "" && len(m.Content.Entries) == 0
		if required && owned && !selected.includes(m.Code) && !m.Content.Suppressed && !ageGapOnly {
			return fmt.Errorf("unselected toilet or medical module is present")
		}
		if required && owned && d.Book == 1 && d.Language == "en" && !m.Content.Suppressed {
			expected, exists := expectedModules[m.Code]
			if !exists || !reflect.DeepEqual(*m, expected) {
				return fmt.Errorf("toilet or medical provider and source projection differs")
			}
		}
		if required && m.Code == "B1-40" {
			gapCount := 0
			for _, b := range m.Content.Blocks {
				if reflect.DeepEqual(b, nativeText(toiletMedicalConstipationAgeGap)) {
					gapCount++
				}
			}
			if ageGap != (gapCount == 1) || gapCount > 1 {
				return fmt.Errorf("constipation source age gap differs from its selection")
			}
		}
		for _, entry := range m.Content.Entries {
			for _, b := range entry.Blocks {
				if strings.HasPrefix(b.Source, toiletMedicalSourceFamily) {
					return fmt.Errorf("toilet and medical forms cannot bind to an entry")
				}
			}
		}
		for i := 0; i < len(m.Content.Blocks); i++ {
			b := m.Content.Blocks[i]
			if !strings.HasPrefix(b.Source, toiletMedicalSourceFamily) {
				if owned && b.Source != "" {
					return fmt.Errorf("toilet and medical form source identity is unknown")
				}
				continue
			}
			if !required {
				return fmt.Errorf("unbound legacy document cannot claim toilet or medical source")
			}
			want := toiletMedicalBlocks(m.Code, selected)
			if d.Book != 1 || d.Language != "en" || d.TemplateSHA256 != toiletMedicalMasterSHA || seen[m.Code] || len(want) == 0 || m.Content.Suppressed || m.Content.Gap != "" || len(m.Content.Entries) != 0 || !selected.includes(m.Code) || i+len(want) > len(m.Content.Blocks) || !reflect.DeepEqual(m.Content.Blocks[i:i+len(want)], want) {
				return fmt.Errorf("toilet and medical forms differ from their selected English Word binding")
			}
			seen[m.Code] = true
			i += len(want) - 1
		}
		if required && owned && d.Language == "en" && !m.Content.Suppressed && !seen[m.Code] && !ageGapOnly {
			return fmt.Errorf("selected toilet or medical source form is missing")
		}
	}
	if required && d.Book == 1 && d.Language == "en" && d.Version == "v1" && d.TemplateSHA256 == toiletMedicalMasterSHA {
		for _, code := range []string{"B1-37", "B1-38", "B1-40", "B1-41"} {
			if selected.includes(code) && !seen[code] {
				return fmt.Errorf("selected toilet or medical module %s is missing", code)
			}
		}
	}
	if required && d.Book == 1 && ageGap && !modules["B1-40"] {
		return fmt.Errorf("constipation source age gap is missing")
	}
	return nil
}

func prepareToiletMedicalTitle(d *bookdocx.ReaderDocument, selected toiletMedicalSelection) error {
	for _, node := range d.Nodes {
		m := node.Module
		if m == nil || m.Code != "B1-40" || !hasToiletMedicalSource(m.Content.Blocks) && !reflect.DeepEqual(m.Content.Blocks, []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)}) {
			continue
		}
		gapOnly := reflect.DeepEqual(m.Content.Blocks, []bookdocx.Block{nativeText(toiletMedicalConstipationAgeGap)})
		if d.Book != 1 || d.Language != "en" || d.TemplateSHA256 != toiletMedicalMasterSHA || len(m.Title) != 1 || parentBook2Runs(m.Title[0].Runs) != "Constipation and bed-wetting" || !selected.includes(m.Code) && !gapOnly {
			return fmt.Errorf("medical topic heading differs from its selected master binding")
		}
		title := "Constipation and bed-wetting"
		if gapOnly || selected.Constipation && !selected.BedWetting {
			title = "Constipation"
		} else if selected.BedWetting && !selected.Constipation {
			title = "Bed-wetting"
		}
		parentBook2Replace(&m.Title[0].Runs, title)
	}
	return nil
}

func hasToiletMedicalSource(blocks []bookdocx.Block) bool {
	for _, b := range blocks {
		if strings.HasPrefix(b.Source, toiletMedicalSourceFamily) {
			return true
		}
	}
	return false
}

func parentLegacyToiletMedicalForms(data any, required bool) (any, error) {
	switch b := data.(type) {
	case *Book1:
		if b == nil {
			return data, nil
		}
		return parentLegacyToiletMedicalForms(*b, required)
	case Book1:
		selected := toiletMedicalSelected(&b)
		for _, section := range b.Sections {
			if section.TemplateID == toiletMedicalTemplate || section.TemplateID == toiletMedicalGapTemplate || section.TemplateID == "B1-TOILET-PROVIDER-01" {
				return nil, fmt.Errorf("unexpected preexisting toilet or medical source section")
			}
		}
		if !required {
			return b, nil
		}
		if b.Metadata.Language != "en" && (b.ConstipationSelected || selected.Training || selected.BedWetting) {
			return nil, fmt.Errorf("selected toilet or medical source is unavailable in this language")
		}
		if toiletMedicalUnmappedRecordedTracker(b) {
			return nil, fmt.Errorf("tracker values require a verified mapping")
		}
		var sections []Section
		for _, section := range b.Sections {
			if section.BlockID == "B1-017" && !toiletMedicalConstipationProviderEligible(b) {
				continue
			}
			if section.BlockID == "B1-023" || section.BlockID == "B1-024" {
				if section.BlockID == "B1-023" && !selected.Training || section.BlockID == "B1-024" && !selected.BedWetting {
					continue
				}
				if toiletMedicalHasRecordedTracker(section) {
					return nil, fmt.Errorf("recorded tracker values require a verified mapping")
				}
				section = toiletMedicalProviderSection(section)
				section.TemplateID = "B1-TOILET-PROVIDER-01"
			}
			sections = append(sections, section)
		}
		if b.ConstipationSelected && !selected.Constipation {
			sections = append(sections, Section{BlockID: "B1-40-GAP", TemplateID: toiletMedicalGapTemplate, Title: "Constipation", Purpose: toiletMedicalConstipationAgeGap})
		}
		if b.Metadata.Language != "en" {
			b.Sections = sections
			return b, nil
		}
		for _, spec := range []struct{ code, title, anchor, fallback string }{
			{"B1-37", "Toilet training readiness assessment", "B1-023", ""},
			{"B1-38", "Toilet training routine", "B1-37", "B1-023"},
			{"B1-40", "Medical review record", "B1-024", "B1-017"},
			{"B1-41", "Toilet-training progress tracker", "B1-38", "B1-023"},
		} {
			if !selected.includes(spec.code) {
				continue
			}
			position, fallback := -1, -1
			for i, section := range sections {
				if section.BlockID == spec.anchor {
					position = i + 1
				}
				if section.BlockID == spec.fallback {
					fallback = i + 1
				}
			}
			if position < 0 {
				position = fallback
			}
			if position < 0 {
				position = len(sections)
			}
			section := Section{BlockID: spec.code, TemplateID: toiletMedicalTemplate, Title: spec.title, RecipeHold: b.RecipeHold}
			if spec.code == "B1-40" {
				section.Rows = []Row{{Label: toiletMedicalTopicKey(selected)}}
			}
			sections = append(sections, Section{})
			copy(sections[position+1:], sections[position:])
			sections[position] = section
		}
		b.Sections = sections
		return b, nil
	}
	return data, nil
}

func validateLegacyToiletMedicalLanguage(data any, meta Metadata, required bool) error {
	if !required {
		return nil
	}
	var b *Book1
	switch value := data.(type) {
	case Book1:
		b = &value
	case *Book1:
		b = value
	}
	selected := toiletMedicalSelected(b)
	if b != nil && (selected.Training || selected.Constipation || selected.BedWetting) && b.Metadata.Language != meta.Language {
		return fmt.Errorf("toilet and medical source language does not match book metadata")
	}
	return nil
}

func toiletMedicalFormPair(blocks []bookdocx.Block) bool {
	if len(blocks) < 2 || blocks[0].Paragraph == nil || blocks[1].Table == nil {
		return false
	}
	for _, pair := range [][2]string{{"D730", "D731/T40"}, {"D732", "D733/T41"}, {"D878", "D879/T49"}, {"D805", "D806/T43"}} {
		if blocks[0].Source == toiletMedicalSourcePrefix+pair[0] && blocks[1].Source == toiletMedicalSourcePrefix+pair[1] {
			return true
		}
	}
	return false
}

func readerToiletMedicalForm(out *strings.Builder, blocks []bookdocx.Block) bool {
	if !toiletMedicalFormPair(blocks) {
		return false
	}
	readerRow(out, readerWritingTable(*blocks[1].Table, *blocks[0].Paragraph))
	return true
}

func legacyToiletMedicalHTML(s Section) template.HTML {
	key := ""
	if len(s.Rows) > 0 {
		key = s.Rows[0].Label
	}
	selected := toiletMedicalSelection{Training: true, Constipation: key == "constipation" || key == "both", BedWetting: key == "bed-wetting" || key == "both"}
	blocks := toiletMedicalBlocks(s.BlockID, selected)
	var out strings.Builder
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if toiletMedicalFormPair(blocks[i:]) {
			out.WriteString(readerWritingTable(*blocks[i+1].Table, *b.Paragraph))
			i++
		} else if b.Paragraph != nil {
			out.WriteString("<p>" + readerRuns(*b.Paragraph) + "</p>")
		} else if b.Table != nil {
			out.WriteString(readerTable(*b.Table))
		}
	}
	return template.HTML(out.String())
}

func toiletMedicalTopicKey(s toiletMedicalSelection) string {
	if s.Constipation && s.BedWetting {
		return "both"
	}
	if s.Constipation {
		return "constipation"
	}
	if s.BedWetting {
		return "bed-wetting"
	}
	return ""
}

func toiletMedicalProviderSection(s Section) Section {
	s.Trackers = append([]TrackerSpec(nil), s.Trackers...)
	for i := range s.Trackers {
		s.Trackers[i].Columns = nil
	}
	s.Domains = append([]DailyDomain(nil), s.Domains...)
	for i := range s.Domains {
		if t := s.Domains[i].Tracker; t != nil {
			copy := *t
			copy.Columns = nil
			s.Domains[i].Tracker = &copy
		}
	}
	return s
}

func toiletMedicalHasRecordedTracker(s Section) bool {
	trackers := append([]TrackerSpec(nil), s.Trackers...)
	for _, domain := range s.Domains {
		if domain.Tracker != nil {
			trackers = append(trackers, *domain.Tracker)
		}
	}
	for _, tracker := range trackers {
		for _, row := range tracker.Prefilled {
			for _, value := range row {
				if strings.TrimSpace(value) != "" {
					return true
				}
			}
		}
	}
	return false
}

func legacyToiletProviderHTML(s Section) template.HTML {
	var out strings.Builder
	out.WriteString(`<table><tbody>`)
	readerBlocks(&out, nativeSection(s), s.BlockID, map[string]string{})
	out.WriteString(`</tbody></table>`)
	return template.HTML(out.String())
}

type ToiletSelectionAudit struct {
	Contract              string   `json:"contract"`
	Requested             bool     `json:"requested"`
	Effective             bool     `json:"effective"`
	ExpectedModules       []string `json:"expected_modules"`
	PrintedModules        []string `json:"printed_modules"`
	State                 string   `json:"state"`
	ConstipationSelected  bool     `json:"constipation_selected"`
	ConstipationEffective bool     `json:"constipation_effective"`
	BedWettingSelected    bool     `json:"bed_wetting_selected"`
	BedWettingEffective   bool     `json:"bed_wetting_effective"`
	MedicalReviewPrinted  bool     `json:"medical_review_printed"`
	MedicalReviewState    string   `json:"medical_review_state"`
	Gaps                  []string `json:"gaps"`
}

func PreparedToiletSelection(d bookdocx.ReaderDocument, options ReaderOptions) (ToiletSelectionAudit, error) {
	selected := toiletMedicalSelected(options.Book1)
	required, err := book1FixedSourceRequired(options)
	if err != nil {
		return ToiletSelectionAudit{}, err
	}
	if err := validateToiletMedicalProjection(d, options, true); err != nil {
		return ToiletSelectionAudit{}, err
	}
	if d.Book != 1 {
		return ToiletSelectionAudit{}, fmt.Errorf("toilet selection audit requires Book 1")
	}
	requestedConstipation := options.Book1 != nil && options.Book1.ConstipationSelected
	audit := ToiletSelectionAudit{Contract: "current", Requested: selected.Training, State: "not_selected", ExpectedModules: []string{}, PrintedModules: []string{}, Gaps: []string{}, ConstipationSelected: requestedConstipation, BedWettingSelected: selected.BedWetting, MedicalReviewState: "not_selected"}
	if requestedConstipation && !selected.Constipation {
		audit.Gaps = append(audit.Gaps, toiletMedicalConstipationAgeGap)
		audit.MedicalReviewState = "unavailable"
	}
	if !required {
		audit.Contract = "legacy_unbound"
	}
	if selected.Training {
		audit.ExpectedModules = append(audit.ExpectedModules, "B1-37", "B1-38", "B1-41")
	}
	if selected.Constipation || selected.BedWetting {
		audit.ExpectedModules = append(audit.ExpectedModules, "B1-40")
	}
	for _, node := range d.Nodes {
		if node.Module == nil || node.Module.Content.Suppressed {
			continue
		}
		m := node.Module
		for _, block := range m.Content.Blocks {
			if !strings.HasPrefix(block.Source, toiletMedicalSourcePrefix) {
				continue
			}
			if m.Code == "B1-40" {
				audit.MedicalReviewPrinted = true
			} else {
				audit.PrintedModules = append(audit.PrintedModules, m.Code)
			}
			break
		}
	}
	if selected.Training {
		audit.State = "unavailable"
		if !required {
			audit.State = "legacy_unbound"
		}
		if reflect.DeepEqual(audit.PrintedModules, []string{"B1-37", "B1-38", "B1-41"}) {
			audit.Effective, audit.State = true, "selected"
		}
	}
	if selected.Constipation || selected.BedWetting {
		audit.MedicalReviewState = "unavailable"
		if !required {
			audit.MedicalReviewState = "legacy_unbound"
		}
		if audit.MedicalReviewPrinted {
			audit.MedicalReviewState = "selected"
			audit.ConstipationEffective = selected.Constipation
			audit.BedWettingEffective = selected.BedWetting
		}
	}
	if required && d.Book == 1 && d.Language != "en" {
		if selected.Training {
			audit.Gaps = append(audit.Gaps, "Selected toilet-training forms are unavailable in this language.")
		}
		if selected.Constipation || selected.BedWetting {
			audit.Gaps = append(audit.Gaps, "The selected medical-review form is unavailable in this language.")
		}
	}
	return audit, nil
}
