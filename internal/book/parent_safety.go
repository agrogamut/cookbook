package book

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/madamgy/recipie/internal/bookdocx"
)

//go:embed parent_safety.json
var parentSafetyJSON []byte

type parentSafetySource struct {
	File, SHA256, Sheet string
	Rows                []parentSafetyRequirement
}

type parentSafetyRequirement struct {
	SafetyGuideline
	Row                     int
	EngineCheck             string `json:"engine_check"`
	RecipeOutputRequirement string `json:"recipe_output_requirement"`
	FailureAction           string `json:"failure_action"`
}

func parentSafetyOmission(row SafetyGuideline) (bool, error) {
	var source parentSafetySource
	if err := json.Unmarshal(parentSafetyJSON, &source); err != nil {
		return false, err
	}
	for _, requirement := range source.Rows {
		if row.SOPID != requirement.SOPID {
			continue
		}
		if row.Area != requirement.Area || row.Rule != requirement.Rule || row.Status != requirement.Status {
			return false, fmt.Errorf("parent safety source changed at %s/%s/row/%d", source.File, source.Sheet, requirement.Row)
		}
		return true, nil
	}
	return false, nil
}

func parentSafetyBlockOmission(block bookdocx.Block, options ReaderOptions, slot string) (bool, error) {
	if (slot != "B1-57" && slot != "B2-07") || block.Role != "safety-record" || block.Table == nil || len(block.Table.Rows) != 2 || len(block.Table.Rows[0]) != 4 {
		return false, nil
	}
	row := block.Table.Rows[0]
	omit, err := parentSafetyOmission(SafetyGuideline{SOPID: row[0], Area: row[1], Rule: row[2], Status: row[3]})
	if err != nil || !omit {
		return omit, err
	}
	if options.Book2 != nil {
		for _, source := range options.Book2.SafetySOP {
			if source.SOPID == row[0] && reflect.DeepEqual(block.Table.Rows, [][]string{
				{source.SOPID, source.Area, source.Rule, source.Status},
				{source.EvidenceTitle, source.EvidenceAuthority, source.EvidenceYear, source.SourceURL},
			}) {
				return true, nil
			}
		}
	}
	return false, fmt.Errorf("parent safety binding differs at %s/%s", slot, row[0])
}

func parentLegacySafety(model any) (any, error) {
	switch book := model.(type) {
	case *Book1:
		return parentLegacySafetyMetadata(*book), nil
	case Book1:
		return parentLegacySafetyMetadata(book), nil
	case *Book2:
		return parentLegacySafety(*book)
	case Book2:
		var kept []SafetyGuideline
		for _, row := range book.SafetySOP {
			omit, err := parentSafetyOmission(row)
			if err != nil {
				return nil, err
			}
			if !omit {
				kept = append(kept, row)
			}
		}
		book.SafetySOP = kept
		return book, nil
	}
	return model, nil
}
