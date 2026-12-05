package book

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/growth"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/madamgy/recipie/internal/whochart"
)

const whoChartGap = "No eligible WHO chart points. See generation omissions for the exact reasons."

type chartVisit struct {
	calculation profile.GrowthCalculation
	score       growth.Score
	point       whochart.Observation
}

func (n *NativeSet) nativeWHOCharts(s profile.Stored) {
	blocks, gaps, err := growthChartBlocks(profile.CalculateGrowth(s))
	if err != nil {
		gaps = append(gaps, "Chart source or geometry validation failed: "+err.Error())
		blocks = nil
	}
	if len(blocks) == 0 {
		n.Books[0].Modules["B1-10"] = bookdocx.Module{Suppressed: true, Gap: whoChartGap}
	} else {
		n.Books[0].Modules["B1-10"] = bookdocx.Module{Blocks: blocks}
		// Source citations and measured facts must survive localization unchanged.
		for _, cell := range nativeBlockCells(blocks, nativeModulePath(1, "B1-10")) {
			value := *cell.Value
			n.fallback.Bindings[cell.Path] = nativeFallbackBinding{Identity: &nativeIdentitySpan{0, len(value), value, true}}
		}
	}
	for _, gap := range gaps {
		n.Omissions[0] = append(n.Omissions[0], "B1-10: "+gap)
	}
}

func growthChartBlocks(calculations []profile.GrowthCalculation) ([]bookdocx.Block, []string, error) {
	tables, err := whochart.Tables()
	if err != nil {
		return nil, nil, err
	}
	points := make([][]chartVisit, len(tables))
	var gaps []string
	if len(calculations) == 0 {
		return nil, []string{"No growth measurements recorded."}, nil
	}
	for _, visit := range calculations {
		valid := visit.Valid()
		for _, score := range visit.Result.Scores {
			prefix := visit.MeasuredOn + " " + string(score.Indicator) + ": "
			if !valid {
				gaps = append(gaps, prefix+"validated calculation snapshot unavailable")
				continue
			}
			if score.Status != "derived" {
				gaps = append(gaps, prefix+score.Reason)
				continue
			}
			p := score.Provenance
			if p == nil || score.ZScore == nil || score.Flagged == nil || p.ValueSource != "derived" || p.FormulaID != growth.MethodID || p.Sex != visit.Input.Sex || visit.Result.AgeDays == nil || p.AgeDays != *visit.Result.AgeDays || len(p.Source.SHA256) != 64 || len(p.RowIDs) == 0 {
				gaps = append(gaps, prefix+"validated calculation provenance unavailable")
				continue
			}
			if *score.Flagged {
				gaps = append(gaps, prefix+"calculation flagged; point not plotted")
				continue
			}
			ageUnit := "days"
			age := float64(p.AgeDays)
			if p.AgeDays > growth.MaxAgeDays {
				ageUnit = "months"
				age /= 30.4375
			}
			if score.Indicator == growth.WeightForLength || score.Indicator == growth.WeightForHeight {
				if p.AdjustedLengthHeightCm == nil {
					gaps = append(gaps, prefix+"effective length/height unavailable")
					continue
				}
				age = *p.AdjustedLengthHeightCm
				ageUnit = "length_cm"
				if score.Indicator == growth.WeightForHeight {
					ageUnit = "height_cm"
				}
			}
			matched := false
			for i, table := range tables {
				source := table.Source
				if source.Indicator != string(score.Indicator) || source.Sex != p.Sex || source.Axis != ageUnit {
					continue
				}
				matched = true
				if age < source.MinIndex || age > source.MaxIndex {
					gaps = append(gaps, prefix+fmt.Sprintf("outside published chart axis %g to %g %s; no extrapolation", source.MinIndex, source.MaxIndex, source.Axis))
					break
				}
				g, err := table.Geometry()
				if err != nil {
					return nil, gaps, err
				}
				if p.Unit != source.Unit || math.IsNaN(*score.ZScore) || math.IsInf(*score.ZScore, 0) {
					gaps = append(gaps, prefix+"calculation unit or score invalid")
					break
				}
				if _, ok := g.Position(age, p.Measurement); !ok {
					gaps = append(gaps, prefix+"outside visible measurement range; point not clamped")
					break
				}
				points[i] = append(points[i], chartVisit{visit, score, whochart.Observation{Index: age, Value: p.Measurement}})
				break
			}
			if !matched {
				gaps = append(gaps, prefix+"no published chart source installed for this reference")
			}
		}
	}
	var blocks []bookdocx.Block
	for i, table := range tables {
		if len(points[i]) == 0 {
			continue
		}
		source := table.Source
		title := source.Title + " (" + source.Sex + ", " + source.Year + ")"
		observations := make([]whochart.Observation, len(points[i]))
		rows := [][]string{{"Visit", "Horizontal value (derived)", "Plotted value (derived)"}}
		for j, point := range points[i] {
			observations[j] = point.point
			p := point.score.Provenance
			rows = append(rows, []string{point.calculation.MeasuredOn, strconv.FormatFloat(point.point.Index, 'g', -1, 64) + " " + strings.ReplaceAll(source.Axis, "_", " "), strconv.FormatFloat(p.Measurement, 'g', -1, 64) + " " + p.Unit})
		}
		png, _, err := whochart.Render(title, source.Unit, source.Axis, table.Rows, observations, table.Breaks())
		if err != nil {
			return nil, gaps, err
		}
		image := bookdocx.Block{Source: "who-chart/" + source.SHA256 + "/" + source.Sheet,
			Image: &bookdocx.Image{Data: png, MIMEType: "image/png", Alt: title + ". Published SD reference lines; black dots are eligible visit measurements.", WidthTwips: 7200, HeightTwips: 4680}}
		blocks = append(blocks, nativeText(title), image, nativeClinicalTable(rows...))
		blocks = append(blocks, nativeText("Reference curves: "+source.Attribution+" Accessed "+source.Accessed+". "+source.Page),
			nativeText(fmt.Sprintf("Reference worksheet %s, rows 2 to %d, SD -3 to +3; SHA-256 %s. Original numeric-data rendering; WHO does not endorse this product.", source.Sheet, source.Rows+1, source.SHA256)))
		for _, point := range points[i] {
			p := point.score.Provenance
			text := point.calculation.MeasuredOn + ": derived comparison value from method " + p.FormulaID + "; " + strings.Join(p.RowIDs, ", ") + "; source " + p.Source.URL + "; SHA-256 " + p.Source.SHA256 + "."
			if p.LengthHeightAdjustmentCm != 0 {
				text += fmt.Sprintf(" Length/height adjustment: %+g cm from the recorded %s measurement.", p.LengthHeightAdjustmentCm, point.calculation.Input.MeasurementPosition)
			}
			blocks = append(blocks, nativeText(text))
		}
	}
	if len(blocks) > 0 {
		blocks = append([]bookdocx.Block{nativeText("Published reference curves and eligible visit measurements. Dots do not replace the recorded growth history or assign a diagnosis. No future measurements are predicted; a line between reference rows is not an individual percentile calculation.")}, blocks...)
		if len(gaps) > 0 {
			blocks = append(blocks, nativeText("Not plotted"))
			for _, gap := range gaps {
				blocks = append(blocks, nativeText(strings.ReplaceAll(gap, "_", " ")))
			}
		}
	}
	return blocks, gaps, nil
}

func validateWHOChartSource(document bookdocx.ReaderDocument, options ReaderOptions) error {
	var calculations []profile.GrowthCalculation
	if document.Book == 1 && options.Book1 != nil {
		for _, section := range options.Book1.Sections {
			if section.TemplateID == "B1-CALCULATED-GROWTH-01" {
				calculations = append(calculations, section.GrowthCalculations...)
			}
		}
	}
	expected, _, err := growthChartBlocks(calculations)
	if err != nil {
		return err
	}
	found := false
	for _, node := range document.Nodes {
		if node.Module == nil {
			continue
		}
		if document.Book == 1 && node.Module.Code == "B1-10" {
			if found || node.Module.Content.Suppressed || len(node.Module.Content.Entries) != 0 || len(node.Module.Content.Blocks) != len(expected) || (len(expected) > 0 && !reflect.DeepEqual(node.Module.Content.Blocks, expected)) {
				return fmt.Errorf("WHO chart content differs from its verified visit and reference sources")
			}
			found = true
		} else {
			for _, block := range node.Module.Content.Blocks {
				if strings.HasPrefix(block.Source, "who-chart/") {
					return fmt.Errorf("WHO chart in unexpected module")
				}
			}
		}
	}
	if !found && len(expected) != 0 {
		return fmt.Errorf("WHO chart content is missing for eligible visits")
	}
	return nil
}

func chartSourceLiterals(book *Book1) (map[string]bool, error) {
	literals := map[string]bool{}
	if book == nil {
		return literals, nil
	}
	bound := false
	for _, section := range book.Sections {
		if section.TemplateID != "B1-CALCULATED-GROWTH-01" {
			continue
		}
		for _, visit := range section.GrowthCalculations {
			if !visit.Valid() {
				return nil, fmt.Errorf("chart source calculation differs from its snapshot")
			}
			bound = true
			for _, score := range visit.Result.Scores {
				if p := score.Provenance; p != nil {
					for _, value := range append([]string{p.Source.ID, p.Source.URL, p.Source.SHA256, p.Source.Revision}, p.RowIDs...) {
						if value != "" {
							literals[value] = true
						}
					}
				}
			}
		}
	}
	if bound {
		tables, err := whochart.Tables()
		if err != nil {
			return nil, err
		}
		for _, table := range tables {
			literals[table.Source.Sheet] = true
			literals[table.Source.SHA256] = true
		}
	}
	return literals, nil
}
