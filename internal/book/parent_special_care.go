package book

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

const specialCareWorkbook = "MadamGY_Special_Care_Condition_Feeding_Recipe_Engine_Master_V1.xlsx"
const specialCareWorkbookSHA256 = "06b4108a7772fcc6f8cd988eb27696991f894f04a54f81d9262ce721e8d52047"
const specialCareSheet = "Condition Stop Gates"
const specialCareField = "Special_Care_Condition"
const specialCareFieldLabel = "Condition"

type specialCareLabel struct {
	ID, Label string
	Row       int
}

func specialCareSourceLabels() []specialCareLabel {
	return []specialCareLabel{
		{"SC-DS", "Down syndrome", 5},
		{"SC-CP", "Cerebral palsy", 6},
		{"SC-CHD", "Congenital heart disease", 7},
		{"SC-CLP", "Cleft lip/palate", 8},
		{"SC-ASD", "Autism spectrum disorder", 9},
		{"SC-ID", "Intellectual disability", 10},
	}
}

type specialCareSnapshot struct {
	SourceSHA256, ChildID, ChildName, DateOfBirth, Language string
	Labels                                                  []specialCareLabel
	Rows                                                    [][]string
}

type specialCareContext struct {
	snapshot specialCareSnapshot
	seal     string
}

func specialCareLabelMap(labels []specialCareLabel) (map[string]string, error) {
	want := specialCareSourceLabels()
	if len(labels) != len(want) {
		return nil, fmt.Errorf("special-care label source is incomplete")
	}
	byID := make(map[string]string, len(labels))
	for _, label := range labels {
		if _, duplicate := byID[label.ID]; duplicate {
			return nil, fmt.Errorf("special-care label source has duplicate identity %q", label.ID)
		}
		matched := false
		for _, source := range want {
			if label == source {
				matched = true
				break
			}
		}
		if !matched || parentCode.MatchString(label.Label) {
			return nil, fmt.Errorf("special-care label source changed at %q", label.ID)
		}
		byID[label.ID] = label.Label
	}
	return byID, nil
}

func hasSpecialCare(conditions []profile.ClinicalCondition) bool {
	for _, condition := range conditions {
		if condition.TriggerField == specialCareField {
			return true
		}
	}
	return false
}

type specialCareQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func loadSpecialCareContext(ctx context.Context, pool specialCareQuerier, conditions []profile.ClinicalCondition, childID string, child ChildSummary, language string) (*specialCareContext, error) {
	if !hasSpecialCare(conditions) {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `SELECT condition_id, condition FROM special_care_condition_gate ORDER BY condition_id`)
	if err != nil {
		return nil, fmt.Errorf("special-care label source: %w", err)
	}
	defer rows.Close()
	var labels []specialCareLabel
	for rows.Next() {
		var label specialCareLabel
		if err := rows.Scan(&label.ID, &label.Label); err != nil {
			return nil, fmt.Errorf("special-care label source: %w", err)
		}
		for _, source := range specialCareSourceLabels() {
			if source.ID == label.ID {
				label.Row = source.Row
			}
		}
		labels = append(labels, label)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("special-care label source: %w", err)
	}
	return newSpecialCareContext(conditions, childID, child, language, labels)
}

func newSpecialCareContext(conditions []profile.ClinicalCondition, childID string, child ChildSummary, language string, labels []specialCareLabel) (*specialCareContext, error) {
	byID, err := specialCareLabelMap(labels)
	if err != nil {
		return nil, err
	}
	snapshot := specialCareSnapshot{
		SourceSHA256: specialCareWorkbookSHA256, ChildID: childID, ChildName: child.DisplayName, DateOfBirth: child.DateOfBirth, Language: language,
		Labels: append([]specialCareLabel(nil), labels...),
		Rows:   [][]string{{"Recorded field", "Recorded value", "Class"}},
	}
	for _, condition := range conditions {
		if condition.TriggerField == specialCareField && byID[condition.FlagValue] == "" {
			return nil, fmt.Errorf("special-care label source has no condition %q", condition.FlagValue)
		}
		snapshot.Rows = append(snapshot.Rows, []string{condition.TriggerField, condition.FlagValue, condition.Class})
	}
	return &specialCareContext{snapshot: snapshot, seal: nativeObjectHash(snapshot)}, nil
}

func specialCareTable(table *bookdocx.Table) bool {
	if table != nil {
		for _, row := range table.Rows {
			for _, value := range row {
				if value == specialCareField {
					return true
				}
			}
		}
	}
	return false
}

func clinicalRecordedTable(table *bookdocx.Table) bool {
	return table != nil && len(table.Rows) > 0 && reflect.DeepEqual(table.Rows[0], []string{"Recorded field", "Recorded value", "Class"})
}

// Component expectations need bound clinical rows to pass the same complete-document projection guard.
func specialCareExpectedRows(doc bookdocx.ReaderDocument, options ReaderOptions) bookdocx.ReaderDocument {
	if doc.Book != 1 || options.Book1 == nil || options.Book1.specialCare == nil {
		return doc
	}
	doc.Nodes = append([]bookdocx.ReaderNode(nil), doc.Nodes...)
	for i, node := range doc.Nodes {
		if node.Module == nil || (node.Module.Code != "B1-05" && node.Module.Code != "B1-52" && node.Module.Code != "B1-60") {
			continue
		}
		module := *node.Module
		var rows [][]string
		for _, row := range options.Book1.specialCare.snapshot.Rows {
			rows = append(rows, append([]string(nil), row...))
		}
		module.Content.Blocks = []bookdocx.Block{nativeClinicalTable(rows...)}
		doc.Nodes[i].Module = &module
	}
	return doc
}

func prepareParentSpecialCare(doc *bookdocx.ReaderDocument, options ReaderOptions) error {
	var binding *specialCareContext
	if options.Book1 != nil && doc.Book == 1 {
		binding = options.Book1.specialCare
		if binding == nil && options.Book1.specialCareSeal != "" || binding != nil && options.Book1.specialCareSeal != binding.seal {
			return fmt.Errorf("special-care recorded source context is unavailable or changed")
		}
	}
	var labels map[string]string
	if binding != nil {
		snapshot := binding.snapshot
		if snapshot.SourceSHA256 != specialCareWorkbookSHA256 || binding.seal != nativeObjectHash(snapshot) ||
			options.ExpectedChildID == nil || snapshot.ChildID != *options.ExpectedChildID ||
			snapshot.ChildName != options.Book1.Child.DisplayName || snapshot.DateOfBirth != options.Book1.Child.DateOfBirth ||
			snapshot.Language != options.Book1.Metadata.Language || snapshot.Language != doc.Language || doc.Language != "en" {
			return fmt.Errorf("special-care recorded source context is unavailable or changed")
		}
		var err error
		labels, err = specialCareLabelMap(snapshot.Labels)
		if err != nil {
			return err
		}
	}
	seen := map[string]int{}
	var project []*bookdocx.Table
	for _, node := range doc.Nodes {
		if node.Table != nil {
			for _, row := range node.Table.Rows {
				for _, cell := range row.Cells {
					var text strings.Builder
					for _, paragraph := range cell {
						for _, run := range paragraph.Runs {
							text.WriteString(run.Text)
						}
					}
					if text.String() == specialCareField {
						return fmt.Errorf("special-care recorded source has an unbound table")
					}
				}
			}
		}
		if node.Module == nil {
			continue
		}
		module := node.Module
		clinicalSlot := module.Code == "B1-05" || module.Code == "B1-52" || module.Code == "B1-60"
		if binding != nil && clinicalSlot {
			seen[module.Code]++
			if len(module.Content.Blocks) == 0 {
				return fmt.Errorf("special-care recorded source coverage changed at %s", module.Code)
			}
		}
		for i := range module.Content.Blocks {
			block := &module.Content.Blocks[i]
			canonical := binding != nil && i == 0 && clinicalSlot
			if !specialCareTable(block.Table) && !(binding != nil && clinicalSlot && clinicalRecordedTable(block.Table)) && !canonical {
				continue
			}
			if !canonical || !reflect.DeepEqual(*block, nativeClinicalTable(binding.snapshot.Rows...)) {
				return fmt.Errorf("special-care recorded source changed at %s/block/%d", module.Code, i)
			}
			project = append(project, block.Table)
		}
		for _, entry := range module.Content.Entries {
			for _, block := range entry.Blocks {
				if specialCareTable(block.Table) || binding != nil && clinicalSlot && clinicalRecordedTable(block.Table) {
					return fmt.Errorf("special-care recorded source changed at %s/entry/%s", module.Code, entry.ID)
				}
			}
		}
	}
	if binding == nil {
		return nil
	}
	for _, slot := range []string{"B1-05", "B1-52", "B1-60"} {
		if seen[slot] != 1 {
			return fmt.Errorf("special-care recorded source coverage changed at %s", slot)
		}
	}
	for _, table := range project {
		for _, row := range table.Rows[1:] {
			if row[0] == specialCareField {
				label := labels[row[1]]
				if label == "" {
					return fmt.Errorf("special-care label source has no condition %q", row[1])
				}
				row[0] = specialCareFieldLabel
				row[1] = label
			}
		}
	}
	return nil
}
