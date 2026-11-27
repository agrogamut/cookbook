package book

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

//go:embed parent_technical.json
var parentTechnicalJSON []byte

type parentTechnicalSource struct {
	Book                      int
	Language, Version, SHA256 string
	Slots                     map[string]parentTechnicalText
}

type parentTechnicalText struct {
	Text, Omit string
}

func prepareParentTechnical(doc *bookdocx.ReaderDocument) error {
	var sources []parentTechnicalSource
	if err := json.Unmarshal(parentTechnicalJSON, &sources); err != nil {
		return err
	}
	var source parentTechnicalSource
	for _, candidate := range sources {
		if candidate.Book == doc.Book && candidate.Language == doc.Language && candidate.Version == doc.Version {
			source = candidate
			break
		}
	}
	var kept []bookdocx.ReaderNode
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil {
			if rule, ok := source.Slots[p.SourceSlot]; ok {
				var text strings.Builder
				for _, run := range p.Runs {
					text.WriteString(run.Text)
				}
				if doc.TemplateSHA256 != source.SHA256 || text.String() != rule.Text || rule.Omit == "" || strings.Count(rule.Text, rule.Omit) != 1 {
					return fmt.Errorf("parent technical source changed at %s", p.SourceSlot)
				}
				if rule.Text == rule.Omit {
					continue
				}
				start := strings.Index(rule.Text, rule.Omit)
				end, offset := start+len(rule.Omit), 0
				for i, run := range p.Runs {
					from, to := max(0, start-offset), min(len(run.Text), end-offset)
					if from < to {
						p.Runs[i].Text = run.Text[:from] + run.Text[to:]
					}
					offset += len(run.Text)
				}
			}
		}
		kept = append(kept, node)
	}
	doc.Nodes = kept
	return nil
}
