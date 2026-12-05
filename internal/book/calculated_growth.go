package book

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/growth"
	"github.com/madamgy/recipie/internal/profile"
)

const historicalGrowthLegend = "A z-score compares a measurement with a reference distribution. " +
	"This table preserves entered scores; their reference version was not recorded. " +
	"Separately derived results identify their WHO reference. Reading a trend across " +
	"visits remains a clinical judgement. Ask your clinician what a specific number means for this child."

const calculatedGrowthID = "B1-CALCULATED-GROWTH-01"
const calculatedGrowthSource = "growth-calculation/"

type calculatedGrowthSnapshot struct {
	identity        string
	visits          string
	recorded        string
	recordedPresent bool
}

func growthIdentity(b Book1) string {
	raw, _ := json.Marshal([]string{b.Child.DisplayName, b.Child.DateOfBirth, b.Child.Sex})
	return string(raw)
}

func attachCalculatedGrowth(b *Book1, s profile.Stored) {
	b.Sections = insertCalculatedGrowth(b.Sections, s)
	if len(s.Growth) == 0 {
		return
	}
	visits, _ := json.Marshal(profile.CalculateGrowth(s))
	recorded, _ := json.Marshal(growthRows(s.Growth))
	snapshot := &calculatedGrowthSnapshot{identity: growthIdentity(*b), visits: string(visits), recorded: string(recorded)}
	for _, section := range b.Sections {
		if section.BlockID == "B1-003" {
			snapshot.recordedPresent = true
		}
	}
	b.calculatedGrowth = snapshot
}

func validateCalculatedGrowthBook(b *Book1) error {
	if b == nil {
		return nil
	}
	snapshot := b.calculatedGrowth
	found, recorded := 0, 0
	for _, section := range b.Sections {
		if section.BlockID == "B1-003" && snapshot != nil {
			recorded++
			raw, err := json.Marshal(section.Growth)
			if err != nil || string(raw) != snapshot.recorded {
				return fmt.Errorf("recorded growth differs from calculation assembly source")
			}
		}
		if len(section.GrowthCalculations) == 0 && section.BlockID != calculatedGrowthID {
			continue
		}
		found++
		if snapshot == nil || section.BlockID != calculatedGrowthID || section.TemplateID != calculatedGrowthID {
			return fmt.Errorf("growth calculation has no canonical assembly source")
		}
		raw, err := json.Marshal(section.GrowthCalculations)
		if err != nil || string(raw) != snapshot.visits {
			return fmt.Errorf("growth calculation belongs to a different visit")
		}
		for _, visit := range section.GrowthCalculations {
			if !visit.Valid() {
				return fmt.Errorf("growth calculation differs from its inputs or pinned reference")
			}
		}
	}
	if snapshot != nil {
		if found != 1 || snapshot.identity != growthIdentity(*b) {
			return fmt.Errorf("growth calculation differs from its child or assembly source")
		}
		if (snapshot.recordedPresent && recorded != 1) || (!snapshot.recordedPresent && recorded != 0) {
			return fmt.Errorf("recorded growth assembly source changed")
		}
	}
	return nil
}

func insertCalculatedGrowth(sections []Section, s profile.Stored) []Section {
	if len(s.Growth) == 0 {
		return sections
	}
	section := Section{BlockID: calculatedGrowthID, TemplateID: calculatedGrowthID, Title: "Derived WHO growth calculations", GrowthCalculations: profile.CalculateGrowth(s)}
	for i, old := range sections {
		if old.BlockID == "B1-003" {
			section.Part = old.Part
			out := append([]Section(nil), sections[:i+1]...)
			out = append(out, section)
			return append(out, sections[i+1:]...)
		}
	}
	return append(sections, section)
}

func (s Section) CalculatedGrowthHeaders() []string {
	return []string{"Visit", "Indicator", "Derived z", "Percentile", "Status", "Reference rows"}
}

func (s Section) CalculatedGrowthRows() [][]string {
	var rows [][]string
	for _, visit := range s.GrowthCalculations {
		for _, score := range visit.Result.Scores {
			z, percentile, status, source := "Not available", "Not available", strings.ReplaceAll(score.Reason, "_", " "), "Not selected"
			if score.ZScore != nil {
				z = fmt.Sprintf("%.2f", *score.ZScore)
				status = "Derived"
				if score.Flagged != nil && *score.Flagged {
					status = "Derived; quality flag"
				}
			}
			if score.Percentile != nil {
				percentile = fmt.Sprintf("%.2f", *score.Percentile)
			}
			if score.PercentileReason != "" {
				percentile = strings.ReplaceAll(score.PercentileReason, "_", " ")
			}
			if p := score.Provenance; p != nil {
				source = p.Source.ID + "; " + strings.Join(p.RowIDs, ", ") + "; revision " + p.Source.Revision
			}
			rows = append(rows, []string{visit.MeasuredOn, strings.ReplaceAll(string(score.Indicator), "_", " "), z, percentile, status, source})
		}
	}
	return rows
}

func calculatedGrowthBlocks(b Book1) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, s := range b.Sections {
		if s.BlockID != calculatedGrowthID {
			continue
		}
		rows := append([][]string{s.CalculatedGrowthHeaders()}, s.CalculatedGrowthRows()...)
		blocks = append(blocks, nativeText("Derived WHO growth calculations. Entered scores remain separate. Quality flags are measurement checks, not diagnoses. Percentiles only within -3 to +3 z. Formula: "+growth.MethodID), nativeClinicalTable(rows...))
	}
	for i := range blocks {
		blocks[i].Source = fmt.Sprintf("%s%s/%d", calculatedGrowthSource, growth.MethodID, i)
	}
	return blocks
}

func (n *NativeSet) nativeCalculatedGrowth(b Book1) {
	blocks := calculatedGrowthBlocks(b)
	if len(blocks) == 0 {
		return
	}
	const key = "B1-09"
	m := n.Books[0].Modules[key]
	offset := len(m.Blocks)
	m.Suppressed, m.Gap = false, ""
	m.Blocks = append(m.Blocks, blocks...)
	n.Books[0].Modules[key] = m
	derived := map[*string]bool{}
	for _, value := range nativeTextCells(m.Blocks[offset:]) {
		derived[value] = true
	}
	for _, cell := range nativeBlockCells(m.Blocks, nativeModulePath(1, key)) {
		if !derived[cell.Value] {
			continue
		}
		value := *cell.Value
		n.fallback.Bindings[cell.Path] = nativeFallbackBinding{Identity: &nativeIdentitySpan{0, len(value), value, true}}
	}
}

func validateCalculatedGrowth(d bookdocx.ReaderDocument, options ReaderOptions) error {
	var expected []bookdocx.Block
	if d.Book == 1 && options.Book1 != nil {
		if err := validateCalculatedGrowthBook(options.Book1); err != nil {
			return err
		}
		expected = calculatedGrowthBlocks(*options.Book1)
	}
	var actual []bookdocx.Block
	for _, node := range d.Nodes {
		if node.Module == nil {
			continue
		}
		for _, block := range node.Module.Content.Blocks {
			if strings.HasPrefix(block.Source, calculatedGrowthSource) {
				if d.Book != 1 || node.Module.Code != "B1-09" {
					return fmt.Errorf("growth calculation in unexpected module")
				}
				actual = append(actual, block)
			}
		}
	}
	if !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("growth calculation book content differs from its source")
	}
	return nil
}
