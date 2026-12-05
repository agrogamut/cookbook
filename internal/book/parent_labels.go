package book

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

//go:embed parent_labels.json
var parentLabelsJSON []byte

type parentLabel struct {
	ArchiveSHA256                    string `json:"archive_sha256,omitempty"`
	Part                             string `json:"part,omitempty"`
	BodyChild                        int    `json:"body_child,omitempty"`
	Code, Label, File, SHA256, Sheet string
	Row                              int
	CodeColumn                       int `json:"code_column"`
	LabelColumn                      int `json:"label_column"`
}

// Detection only. Replacements use exact source identities, never numeric patterns.
var parentCode = regexp.MustCompile(`\b(?:B[12]-[A-Z0-9-]+|MG-[A-Z0-9-]+|(?:WBING|ING|AF|NT)[0-9]+|(?:ALG|CR|CLR|CLD|CL|CUI|SC|EV|SOP|RF|DL|ILL|IF|SRC|MC|R)-[A-Z0-9_-]+)\b|\b[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)+\b|\b[[:xdigit:]]{64}\b|\b[[:xdigit:]]{8}(?:-[[:xdigit:]]{4}){3}-[[:xdigit:]]{12}\b|(?:^|\s)#[0-9]+\b`)

type parentLabels struct {
	aliases      map[string]string
	known        map[string]bool
	chartSources map[string]bool
}

func newParentLabels(options ReaderOptions) (*parentLabels, error) {
	options = parentSourceOptions(options)
	p := &parentLabels{aliases: map[string]string{}, known: map[string]bool{}}
	var labels []parentLabel
	if err := json.Unmarshal(parentLabelsJSON, &labels); err != nil {
		return nil, fmt.Errorf("parent labels: %w", err)
	}
	for _, label := range labels {
		p.add(label.Code, label.Label)
	}
	// These are the existing declared-allergen source labels in the input form.
	// web/src/components/allergen-details.tsx keeps the stored values separate.
	p.add("parent_reported", "Parent reported")
	p.add("clinician_documented", "Clinician documented")
	p.add("Force_Feeding_or_Cue_Issue", strings.TrimPrefix(feedingCueSource.Blocks[0].Text, "MC-014 \u2014 "))
	if b := options.Book1; b != nil {
		p.know(b.Metadata.ReleaseID)
		for _, s := range b.Sections {
			p.add(s.BlockID, s.Title)
			for _, d := range s.Domains {
				p.add(d.ID, d.Domain)
			}
			for _, i := range s.Illness {
				p.add(i.ID, i.Situation)
			}
			for _, r := range s.Refs {
				p.add(r.SourceID, r.Reference)
			}
			if s.Stage != nil {
				for _, stage := range []*AgeStage{s.Stage.Prev, s.Stage.Current, s.Stage.Next} {
					if stage != nil {
						p.add(stage.StageCode, stage.StageName)
					}
				}
			}
		}
	}
	if b := options.Book2; b != nil {
		p.know(b.Metadata.ReleaseID)
		for _, row := range b.SafetySOP {
			p.know(row.SOPID)
		}
		for _, meal := range b.MealSections {
			p.add(meal.MealCategoryID, meal.Title)
			for _, card := range meal.Recipes {
				p.add(card.RecipeID, card.Title)
				p.know(card.SourceCandidateID)
				if strings.Contains(card.Source, "_") {
					p.know(card.Source)
				}
				for key := range card.SourceFields {
					if strings.Contains(key, "_") {
						p.know(key)
					}
				}
				for _, ingredient := range card.Ingredients {
					// Ingredient IDs are occurrence-scoped; their names are not global aliases.
					p.know(ingredient.SourceID)
					p.know(ingredient.SourceMeaningID)
				}
			}
		}
	}
	if b := options.Book2; b != nil {
		for _, meal := range b.MealSections {
			for _, card := range meal.Recipes {
				if err := p.check(card.Title, card.RecipeID+"/title"); err != nil {
					return nil, err
				}
				for i, ingredient := range card.Ingredients {
					if err := p.check(ingredient.Name, fmt.Sprintf("%s/ingredient/%d/name", card.RecipeID, i+1)); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if err := validateParentRecordedOptions(options, p); err != nil {
		return nil, err
	}
	if err := validateParentFeedingSafety(options); err != nil {
		return nil, err
	}
	var err error
	p.chartSources, err = chartSourceLiterals(options.Book1)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func parentSourceOptions(options ReaderOptions) ReaderOptions {
	if options.Book2 != nil {
		b, _ := nativeSourceLanguage(*options.Book2)
		options.Book2 = &b
	}
	return options
}

func (p *parentLabels) know(code string) {
	if code != "" {
		p.known[code] = true
	}
}

func (p *parentLabels) add(code, label string) {
	if code == "" {
		return
	}
	p.know(code)
	if old, exists := p.aliases[code]; exists && old != label {
		p.aliases[code] = ""
		return
	}
	if strings.TrimSpace(label) != "" && !parentCode.MatchString(label) && !containsParentToken(label, code) {
		p.aliases[code] = label
	}
}

func parentWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

func parentTokenAt(text, token string, start int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if parentWord(r) {
			return false
		}
	}
	if end := start + len(token); end < len(text) {
		r, _ := utf8.DecodeRuneInString(text[end:])
		if parentWord(r) {
			return false
		}
	}
	return true
}

func replaceParentToken(text, token, label string) string {
	var out strings.Builder
	for from := 0; ; {
		i := strings.Index(text[from:], token)
		if i < 0 {
			out.WriteString(text[from:])
			return out.String()
		}
		i += from
		out.WriteString(text[from:i])
		if parentTokenAt(text, token, i) {
			out.WriteString(label)
		} else {
			out.WriteString(token)
		}
		from = i + len(token)
	}
}

func containsParentToken(text, token string) bool {
	return token != "" && replaceParentToken(text, token, "") != text
}

func (p *parentLabels) clean(text, slot string) (string, error) {
	keys := make([]string, 0, len(p.aliases))
	for code, label := range p.aliases {
		if label != "" {
			keys = append(keys, code)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	for _, code := range keys {
		text = replaceParentToken(text, code, p.aliases[code])
	}
	return text, p.check(text, slot)
}

func (p *parentLabels) check(text, slot string) error {
	for source := range p.chartSources {
		text = replaceParentToken(text, source, "")
	}
	if code := parentCode.FindString(text); code != "" {
		return fmt.Errorf("parent page blocked at %s: unresolved code %q", slot, strings.TrimSpace(code))
	}
	for code := range p.known {
		if containsParentToken(text, code) {
			return fmt.Errorf("parent page blocked at %s: unresolved source identity %q", slot, code)
		}
	}
	return nil
}

// Inspect visible text and captions only; audit anchors and source slots stay internal.
func validateParentHTML(data []byte, labels *parentLabels) error {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	var visit func(*html.Node, string) error
	visit = func(n *html.Node, slot string) error {
		if n.Type == html.ElementNode && (n.Data == "style" || n.Data == "script") {
			return nil
		}
		for _, attr := range n.Attr {
			if attr.Key == "data-slot" {
				slot = attr.Val
			}
			if attr.Key == "alt" || attr.Key == "title" || attr.Key == "aria-label" {
				if err := labels.check(attr.Val, slot+"/"+attr.Key); err != nil {
					return err
				}
			}
		}
		if n.Type == html.TextNode {
			return labels.check(n.Data, slot)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "h1", "h2", "h3", "h4", "h5", "h6", "td", "th", "caption", "figcaption", "title":
				var text strings.Builder
				var collect func(*html.Node)
				collect = func(child *html.Node) {
					if child.Type == html.TextNode {
						text.WriteString(child.Data)
					}
					for c := child.FirstChild; c != nil; c = c.NextSibling {
						collect(c)
					}
				}
				collect(n)
				if err := labels.check(text.String(), slot+"/"+n.Data); err != nil {
					return err
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child, slot); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(root, "document")
}

func writeParentHTML(w io.Writer, data []byte, labels *parentLabels) error {
	if err := validateParentHTML(data, labels); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}
