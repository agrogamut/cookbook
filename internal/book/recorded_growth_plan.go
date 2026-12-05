package book

import (
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

const recordedGrowthPlanID = "B1-RECORDED-GROWTH-01"

func recordedGrowthPlanSection(p *profile.GrowthPlan) Section {
	if !p.HasContent() || p.Validate() != nil {
		return Section{}
	}
	s := Section{BlockID: recordedGrowthPlanID, TemplateID: recordedGrowthPlanID,
		Title: "Recorded growth target and plan"}
	for _, row := range []Row{
		{Label: "Recorded growth target", Note: p.Target},
		{Label: "Recorded target date", Note: p.TargetDate},
		{Label: "Recorded measurement plan", Note: p.Plan},
		{Label: "Recorded by", Note: p.RecordedBy},
		{Label: "Recorded source", Note: p.Source},
	} {
		if strings.TrimSpace(row.Note) != "" {
			s.Rows = append(s.Rows, row)
		}
	}
	return s
}

func insertRecordedGrowthPlan(sections []Section, p *profile.GrowthPlan) []Section {
	s := recordedGrowthPlanSection(p)
	if len(s.Rows) == 0 {
		return sections
	}
	for i, section := range sections {
		if section.BlockID == "B1-003" {
			s.Part = section.Part
			out := append([]Section(nil), sections[:i+1]...)
			out = append(out, s)
			return append(out, sections[i+1:]...)
		}
	}
	return append(sections, s)
}

func (n *NativeSet) nativeRecordedGrowthPlan(p *profile.GrowthPlan) {
	s := recordedGrowthPlanSection(p)
	const key = "B1-12"
	if len(s.Rows) == 0 {
		n.Books[0].Modules[key] = bookdocx.Module{Suppressed: true, Gap: "No child-specific growth target, target date or next-measurement plan was recorded."}
		return
	}
	var rows [][]string
	for _, row := range s.Rows {
		rows = append(rows, []string{row.Label, row.Note})
	}
	blocks := []bookdocx.Block{nativeFields(rows...)}
	n.Books[0].Modules[key] = bookdocx.Module{Blocks: blocks}
	// Preserve recorded clinical wording, units and attribution through localization.
	for _, cell := range nativeBlockCells(blocks, nativeModulePath(1, key)) {
		value := *cell.Value
		n.fallback.Bindings[cell.Path] = nativeFallbackBinding{Identity: &nativeIdentitySpan{0, len(value), value, true}}
	}
}
