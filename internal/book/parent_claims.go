package book

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

//go:embed parent_claims.json
var parentClaimsJSON []byte

type parentClaimSource struct {
	Book                      int
	Language, Version, SHA256 string
	Slots                     map[string]string
}

func prepareParentClaims(doc *bookdocx.ReaderDocument) error {
	var sources []parentClaimSource
	if err := json.Unmarshal(parentClaimsJSON, &sources); err != nil {
		return err
	}
	var source parentClaimSource
	for _, candidate := range sources {
		if candidate.Book == doc.Book && candidate.Language == doc.Language && candidate.Version == doc.Version {
			source = candidate
			break
		}
	}
	omit := func(p bookdocx.ReaderParagraph) (bool, error) {
		want, ok := source.Slots[p.SourceSlot]
		if !ok {
			return false, nil
		}
		var text strings.Builder
		for _, run := range p.Runs {
			text.WriteString(run.Text)
		}
		if doc.TemplateSHA256 != source.SHA256 || text.String() != want {
			return false, fmt.Errorf("parent claim source changed at %s", p.SourceSlot)
		}
		return true, nil
	}
	var nodes []bookdocx.ReaderNode
	for _, node := range doc.Nodes {
		if node.Paragraph != nil {
			remove, err := omit(*node.Paragraph)
			if err != nil {
				return err
			}
			if remove {
				continue
			}
		}
		if node.Table != nil {
			for ri := range node.Table.Rows {
				for ci, cell := range node.Table.Rows[ri].Cells {
					var kept []bookdocx.ReaderParagraph
					for _, p := range cell {
						remove, err := omit(p)
						if err != nil {
							return err
						}
						if !remove {
							kept = append(kept, p)
						}
					}
					node.Table.Rows[ri].Cells[ci] = kept
				}
			}
		}
		nodes = append(nodes, node)
	}
	doc.Nodes = nodes
	return nil
}

func parentCoverSummary(language, text string) string {
	suffix := map[string]string{
		"en": " Prepared after consultation.",
		"bn": " পরামর্শের পর প্রস্তুত করা হয়েছে।",
		"hi": " परामर्श के बाद तैयार की गई।",
	}[language]
	if suffix != "" {
		return strings.TrimSuffix(text, suffix)
	}
	return text
}
