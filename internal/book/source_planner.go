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
	"github.com/madamgy/recipie/internal/bookmasters"
)

const plannerWordSHA = "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467"
const plannerSourcePrefix = "planner/" + plannerWordSHA + "/"
const plannerMissing = "No daily planner rows were selected for this generation."
const plannerHeldEmpty = "The selected food-planning rows are withheld while specialist review is needed."
const plannerScheduleGap = "A structured daily schedule was not supplied as an input for this book."

//go:embed assets/source-planner/word.json
var plannerJSON []byte

type plannerElement struct {
	D     int
	Kind  string
	Text  string
	Table int
	Rows  [][]string
}

var plannerSource = func() []plannerElement {
	if fmt.Sprintf("%x", sha256.Sum256(plannerJSON)) != "1f5aedb43dafdd000f46623cad42dfd8ef6ae5c3c90e68be4bcd88439283a0e0" {
		panic("planner source identity mismatch")
	}
	var source struct {
		SHA    string `json:"member_sha256"`
		Blocks []plannerElement
	}
	if err := json.Unmarshal(plannerJSON, &source); err != nil || source.SHA != plannerWordSHA || len(source.Blocks) != 36 {
		panic("planner source structure mismatch")
	}
	return source.Blocks
}()

type PlannerRowChoice struct {
	ID                  string   `json:"id"`
	Cells               []string `json:"cells"`
	BlankRow            int      `json:"blank_row,omitempty"`
	SuppressedUnderHold bool     `json:"suppressed_under_hold"`
}

type PlannerTableChoice struct {
	Title        string             `json:"title"`
	Header       []string           `json:"header"`
	Instructions []string           `json:"instructions"`
	Rows         []PlannerRowChoice `json:"rows"`
}

func plannerID(table, row int) string { return fmt.Sprintf("wf61e882-t%d-r%d", table, row) }

func plannerFoodRow(table, row int) bool {
	return table == 81 && (row == 5 || row == 6 || row == 8 || row == 10 || row == 13)
}

func plannerText(d int) string { return plannerSource[d-1250].Text }

func plannerHeading(table int) int {
	return map[int]int{81: 1254, 82: 1257, 83: 1260, 84: 1263, 85: 1266, 86: 1268, 87: 1278, 88: 1280, 89: 1283}[table]
}

func plannerInstructions(table int) []int {
	switch table {
	case 81:
		return []int{1253, 1256}
	case 82:
		return []int{1259}
	case 83:
		return []int{1262}
	case 84:
		return []int{1265}
	case 86:
		return []int{1269, 1271, 1272, 1273, 1274, 1275, 1276, 1277}
	case 88:
		return []int{1281}
	}
	return nil
}

func PlannerRowChoices() []PlannerTableChoice {
	var out []PlannerTableChoice
	for _, source := range plannerSource {
		if source.Table == 0 {
			continue
		}
		t := PlannerTableChoice{Title: plannerText(plannerHeading(source.Table)), Header: append([]string(nil), source.Rows[0]...)}
		for _, d := range plannerInstructions(source.Table) {
			t.Instructions = append(t.Instructions, plannerText(d))
		}
		for i, cells := range source.Rows[1:] {
			r := PlannerRowChoice{ID: plannerID(source.Table, i+2), Cells: append([]string(nil), cells...), SuppressedUnderHold: plannerFoodRow(source.Table, i+2)}
			if strings.Join(cells, "") == "" {
				r.BlankRow = i + 1
			}
			t.Rows = append(t.Rows, r)
		}
		out = append(out, t)
	}
	return out
}

func ValidatePlannerRows(ids []string) error {
	known := map[string]bool{}
	for _, table := range PlannerRowChoices() {
		for _, row := range table.Rows {
			known[row.ID] = true
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !known[id] {
			return fmt.Errorf("unknown planner row %q", id)
		}
		if seen[id] {
			return fmt.Errorf("duplicate planner row %q", id)
		}
		seen[id] = true
	}
	return nil
}

func WithPlannerRows(ids []string) AssembleOption {
	rows := append([]string(nil), ids...)
	return func(o *assembleOptions) { o.plannerRows = append([]string(nil), rows...) }
}

type PlannerSelectionAudit struct {
	SourceSHA256 string   `json:"source_sha256"`
	Requested    []string `json:"requested_rows"`
	Expected     []string `json:"expected_rows"`
	Effective    []string `json:"effective_rows"`
	Suppressed   []string `json:"suppressed_rows"`
	State        string   `json:"state"`
	Gap          string   `json:"gap,omitempty"`
}

func plannerSelection(b Book1) (PlannerSelectionAudit, error) {
	a := PlannerSelectionAudit{SourceSHA256: plannerWordSHA, Requested: append([]string{}, b.PlannerRows...), Expected: []string{}, Effective: []string{}, Suppressed: []string{}, State: "not_selected"}
	if err := ValidatePlannerRows(b.PlannerRows); err != nil {
		return a, err
	}
	if len(b.PlannerRows) == 0 {
		a.Gap = plannerMissing
		return a, nil
	}
	if b.Metadata.Language != "en" {
		return a, fmt.Errorf("selected daily planner forms are available only in the supplied English source")
	}
	selected := map[string]bool{}
	for _, id := range b.PlannerRows {
		selected[id] = true
	}
	for _, t := range PlannerRowChoices() {
		for _, row := range t.Rows {
			if !selected[row.ID] {
				continue
			}
			if b.RecipeHold != nil && row.SuppressedUnderHold {
				a.Suppressed = append(a.Suppressed, row.ID)
			} else {
				a.Effective = append(a.Effective, row.ID)
			}
		}
	}
	a.State = "selected"
	if len(a.Suppressed) > 0 {
		a.State = "selected_with_hold_omissions"
	}
	if len(a.Effective) == 0 {
		a.State = "all_selected_rows_withheld"
		a.Gap = plannerHeldEmpty
	}
	a.Expected = append(a.Expected, a.Effective...)
	return a, nil
}

func plannerBlocks(b Book1) ([]bookdocx.Block, string, error) {
	a, err := plannerSelection(b)
	if err != nil {
		return nil, "", err
	}
	if len(a.Requested) == 0 {
		return nil, plannerMissing, nil
	}
	if len(a.Effective) == 0 {
		return nil, plannerHeldEmpty, nil
	}
	selected := map[string]bool{}
	for _, id := range a.Effective {
		selected[id] = true
	}
	paragraph := func(d int) bookdocx.Block {
		block := nativeText(plannerText(d))
		block.Source = plannerSourcePrefix + "D" + strconv.Itoa(d)
		return block
	}
	blocks := []bookdocx.Block{paragraph(1250), paragraph(1251), paragraph(1252), paragraph(1253)}
	for _, source := range plannerSource {
		if source.Table == 0 {
			continue
		}
		rows := [][]string{append([]string(nil), source.Rows[0]...)}
		var ids []string
		for ri, cells := range source.Rows[1:] {
			id := plannerID(source.Table, ri+2)
			if selected[id] {
				rows = append(rows, append([]string(nil), cells...))
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		blocks = append(blocks, paragraph(plannerHeading(source.Table)))
		for _, d := range plannerInstructions(source.Table) {
			blocks = append(blocks, paragraph(d))
		}
		blocks = append(blocks, bookdocx.Block{Source: plannerSourcePrefix + "T" + strconv.Itoa(source.Table) + "/" + strings.Join(ids, ","), Table: &bookdocx.Table{Header: true, Writable: true, Rows: rows}})
	}
	blocks = append(blocks, paragraph(1285))
	return blocks, "", nil
}

func (n *NativeSet) nativePlanner(b Book1) {
	blocks, gap, err := plannerBlocks(b)
	if err != nil {
		gap = err.Error()
	}
	m := n.Books[0].Modules["B1-49"]
	if len(blocks) > 0 && m.Gap != "" {
		prior := []bookdocx.Block{nativeGapBlock("B1-49", m.Gap)}
		n.nativeOwnBlocks(nativeModulePath(1, "B1-49"), prior, len(m.Blocks), nativeFallbackOwner{Source: "builder", Revision: nativeContentHash(prior), Field: "B1-49/schedule-gap"}, true)
		m.Blocks = append(m.Blocks, prior...)
		m.Gap = ""
	}
	if gap != "" {
		if len(m.Blocks) == 0 {
			m.Gap = gap
		} else {
			m.Blocks = append(m.Blocks, nativeGapBlock("B1-49", gap))
		}
	}
	n.nativeOwnBlocks(nativeModulePath(1, "B1-49"), blocks, len(m.Blocks), nativeFallbackOwner{Source: "supplied-word/B1-49", Revision: plannerWordSHA, Field: "D1250..1285;T81..89;selected rows"}, true)
	m.Blocks = append(m.Blocks, blocks...)
	n.Books[0].Modules["B1-49"] = m
}

func plannerExpectedOther(b Book1, selected []bookdocx.Block, gap string) ([]bookdocx.Block, string, error) {
	var other []bookdocx.Block
	for _, section := range b.Sections {
		if section.BlockID != "B1-032" {
			continue
		}
		if b.RecipeHold != nil {
			return nil, "", fmt.Errorf("unscoped daily planner content requires review during the feeding hold")
		}
		if len(other) == 0 {
			other = append(other, nativeGapBlock("B1-49", plannerScheduleGap))
		}
		other = append(other, nativeSection(section)...)
	}
	if len(other) == 0 && len(selected) > 0 {
		other = append(other, nativeGapBlock("B1-49", plannerScheduleGap))
	}
	if gap != "" && len(other) > 0 {
		other = append(other, nativeGapBlock("B1-49", gap))
		gap = ""
	}
	return other, gap, nil
}

func plannerSourceLabels(d bookdocx.ReaderDocument, options ReaderOptions) (*parentLabels, string, error) {
	labels, err := newParentLabels(options)
	if err != nil {
		return nil, "", err
	}
	language := options.ExpectedLanguage
	if language == "" && options.Book1SourceContract == Book1SourceLegacyUnbound {
		language = d.Language
	}
	if d.Version != "" {
		if d.Version != "v1" {
			return nil, "", fmt.Errorf("daily planner source version is unsupported")
		}
		for bookNumber := 1; bookNumber <= 2; bookNumber++ {
			titles, err := bookdocx.ModuleTitles(bookNumber, language, "v1")
			if err != nil {
				return nil, "", err
			}
			for code, title := range titles {
				labels.add(code, title)
			}
		}
	}
	return labels, language, nil
}

func plannerProjectedOther(d bookdocx.ReaderDocument, options ReaderOptions, other []bookdocx.Block) ([]bookdocx.Block, error) {
	labels, language, err := plannerSourceLabels(d, options)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(other)
	if err != nil {
		return nil, err
	}
	var copyBlocks []bookdocx.Block
	if err := json.Unmarshal(raw, &copyBlocks); err != nil {
		return nil, err
	}
	if err := bookdocx.CopyDisplayOmissions(other, copyBlocks); err != nil {
		return nil, err
	}
	return parentBlocks(copyBlocks, labels, options, "B1-49", "", language)
}

func plannerExpectedTitle(d bookdocx.ReaderDocument, options ReaderOptions, projection plannerProjection) ([]bookdocx.ReaderParagraph, error) {
	titles, err := bookdocx.ModuleTitleParagraphs(1, options.ExpectedLanguage, "v1")
	if err != nil {
		return nil, err
	}
	title, ok := titles["B1-49"]
	if !ok {
		return nil, fmt.Errorf("daily planner title is unavailable")
	}
	if projection == plannerRaw {
		return title, nil
	}
	if projection != plannerPrepared {
		return nil, fmt.Errorf("daily planner projection is unknown")
	}
	labels, _, err := plannerSourceLabels(d, options)
	if err != nil {
		return nil, err
	}
	for i := range title {
		for j := range title[i].Runs {
			title[i].Runs[j].Text, err = labels.clean(title[i].Runs[j].Text, title[i].SourceSlot)
			if err != nil {
				return nil, err
			}
		}
	}
	return title, nil
}

type plannerProjection uint8

const (
	plannerRaw plannerProjection = iota
	plannerPrepared
)

func validatePlannerSource(d bookdocx.ReaderDocument, options ReaderOptions, projection plannerProjection) error {
	current, err := book1FixedSourceRequired(options)
	if err != nil {
		return err
	}
	if current && options.ExpectedBook == 1 {
		_, master, err := bookmasters.Read(1, options.ExpectedLanguage, "v1")
		if err != nil {
			return fmt.Errorf("daily planner master identity: %w", err)
		}
		if d.Version != "v1" || d.TemplateSHA256 != master.SHA256 {
			return fmt.Errorf("daily planner master identity does not match the expected source")
		}
	}
	if current && options.ExpectedBook == 1 && options.Book1 == nil {
		return fmt.Errorf("daily planner requires its generation context")
	}
	if !current && options.Book1 != nil && len(options.Book1.PlannerRows) != 0 {
		return fmt.Errorf("legacy unbound document cannot establish selected daily planner rows")
	}
	var expected []bookdocx.Block
	gap := ""
	if d.Book == 1 && options.Book1 != nil {
		expected, gap, err = plannerBlocks(*options.Book1)
		if err != nil {
			return err
		}
		if len(options.Book1.PlannerRows) > 0 && d.Language != "en" {
			return fmt.Errorf("selected daily planner forms require the supplied English source")
		}
	}
	found := false
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		m := node.Module
		if m.Code == "B1-49" && d.Book == 1 && options.Book1 != nil {
			if found {
				return fmt.Errorf("daily planner destination occurs more than once")
			}
			found = true
			if current {
				title, err := plannerExpectedTitle(d, options, projection)
				if err != nil {
					return fmt.Errorf("daily planner title source: %w", err)
				}
				if !reflect.DeepEqual(m.Title, title) {
					return fmt.Errorf("daily planner title differs from its source")
				}
			}
			var source, other []bookdocx.Block
			seenSource := false
			for _, block := range m.Content.Blocks {
				if strings.HasPrefix(block.Source, plannerSourcePrefix) {
					if !current {
						return fmt.Errorf("legacy unbound document cannot claim daily planner source")
					}
					seenSource = true
					source = append(source, block)
				} else {
					if seenSource {
						return fmt.Errorf("daily planner provider content is out of source order")
					}
					other = append(other, block)
				}
			}
			legacyUnbound := !current && len(options.Book1.PlannerRows) == 0 && options.Book1.RecipeHold == nil && len(source) == 0
			if !legacyUnbound {
				wantOther, wantGap, err := plannerExpectedOther(*options.Book1, expected, gap)
				if err != nil {
					return err
				}
				if projection == plannerPrepared {
					wantOther, err = plannerProjectedOther(d, options, wantOther)
					if err != nil {
						return fmt.Errorf("daily planner provider projection: %w", err)
					}
				} else if projection != plannerRaw {
					return fmt.Errorf("daily planner projection is unknown")
				}
				if !reflect.DeepEqual(other, wantOther) {
					return fmt.Errorf("daily planner provider content differs from the assembled source")
				}
				if len(m.Content.Entries) > 0 || !reflect.DeepEqual(source, expected) || m.Content.Gap != wantGap {
					return fmt.Errorf("daily planner differs from the selected Word source rows")
				}
			}
		}
		check := func(blocks []bookdocx.Block) error {
			for _, block := range blocks {
				if strings.HasPrefix(block.Source, "planner/") && (!current || d.Book != 1 || d.Language != "en" || m.Code != "B1-49" || options.Book1 == nil) {
					return fmt.Errorf("daily planner source is bound outside its selected destination")
				}
			}
			return nil
		}
		if err := check(m.Content.Blocks); err != nil {
			return err
		}
		for _, entry := range m.Content.Entries {
			if err := check(entry.Blocks); err != nil {
				return err
			}
		}
	}
	if d.Book == 1 && options.Book1 != nil && (current || len(options.Book1.PlannerRows) > 0) && !found {
		return fmt.Errorf("selected daily planner rows are missing from the document")
	}
	return nil
}

func PreparedPlannerSelection(d bookdocx.ReaderDocument, options ReaderOptions) (PlannerSelectionAudit, error) {
	if err := validateReaderIdentity(d.Book, d.Language, options); err != nil {
		return PlannerSelectionAudit{}, err
	}
	if options.Book1 == nil {
		return PlannerSelectionAudit{}, fmt.Errorf("daily planner requires its generation context")
	}
	b := *options.Book1
	a, err := plannerSelection(b)
	if err != nil {
		return a, err
	}
	if err := validatePlannerSource(d, options, plannerPrepared); err != nil {
		return a, err
	}
	var observed []string
	for _, node := range d.Nodes {
		if node.Module == nil || node.Module.Code != "B1-49" {
			continue
		}
		for _, block := range node.Module.Content.Blocks {
			if block.Table == nil || !strings.HasPrefix(block.Source, plannerSourcePrefix) {
				continue
			}
			parts := strings.Split(block.Source, "/")
			observed = append(observed, strings.Split(parts[len(parts)-1], ",")...)
		}
	}
	if strings.Join(observed, "\x00") != strings.Join(a.Effective, "\x00") {
		return a, fmt.Errorf("prepared daily planner rows do not match the effective selection")
	}
	return a, nil
}
