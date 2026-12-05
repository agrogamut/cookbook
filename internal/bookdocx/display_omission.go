package bookdocx

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

//go:embed generated_notices.json
var generatedNoticeData []byte

type noticeDefinition struct {
	ID, Text, Source, Scope, ScopeSource string
	Modules                              []string
	Recipe, Dated                        bool
}

var generatedNotices = func() map[string]noticeDefinition {
	var definitions []noticeDefinition
	if err := json.Unmarshal(generatedNoticeData, &definitions); err != nil {
		panic(err)
	}
	byID := make(map[string]noticeDefinition, len(definitions))
	for _, d := range definitions {
		if d.ID == "" || d.Text == "" || len(d.Modules) == 0 || byID[d.ID].ID != "" {
			panic("invalid generated notice catalog")
		}
		byID[d.ID] = d
	}
	return byID
}()

type NoticeOwner struct{ Module, EntryID, SourceKey, Date string }
type displayOmission struct {
	id    string
	owner NoticeOwner
	role  string
	scope bool
}

// Bind private authority in source order, including blocks with no proof.
func (m Module) DisplayOmissionDigest(code string) ([32]byte, error) {
	if err := m.ValidateDisplayOmissions(code); err != nil {
		return [32]byte{}, err
	}
	type proofState struct {
		Present bool
		ID      string
		Owner   NoticeOwner
		Role    string
		Scope   bool
	}
	states := func(blocks []Block) []proofState {
		out := make([]proofState, len(blocks))
		for i, block := range blocks {
			if proof := block.displayOmission; proof != nil {
				out[i] = proofState{true, proof.id, proof.owner, proof.role, proof.scope}
			}
		}
		return out
	}
	type entryState struct {
		ID, SourceKey string
		Blocks        []proofState
	}
	entries := make([]entryState, len(m.Entries))
	for i, entry := range m.Entries {
		entries[i] = entryState{entry.ID, entry.SourceKey, states(entry.Blocks)}
	}
	data, err := json.Marshal(struct {
		Code    string
		Blocks  []proofState
		Entries []entryState
	}{code, states(m.Blocks), entries})
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

func noticeAllows(d noticeDefinition, code string) bool {
	for _, module := range d.Modules {
		if module == code {
			return true
		}
	}
	return false
}
func noticeText(text, date string) string { return strings.ReplaceAll(text, "{date}", date) }

// Looking up a definition does not attach display authority to supplied content.
func GeneratedNoticeID(code, source, text string) (id, date string, found bool) {
	for _, d := range generatedNotices {
		if d.Source != source || !noticeAllows(d, code) {
			continue
		}
		date := ""
		if d.Dated {
			before, after, _ := strings.Cut(d.Text, "{date}")
			if !strings.HasPrefix(text, before) || !strings.HasSuffix(text, after) || len(text) != len(before)+10+len(after) {
				continue
			}
			date = text[len(before) : len(before)+10]
			if _, err := time.Parse("2006-01-02", date); err != nil {
				continue
			}
		}
		if text == noticeText(d.Text, date) {
			return d.ID, date, true
		}
	}
	return "", "", false
}

// The constructor accepts only catalog identities, never replacement prose.
func NewGeneratedNotice(id string, owner NoticeOwner) ([]Block, error) {
	d, ok := generatedNotices[id]
	if !ok || !noticeAllows(d, owner.Module) {
		return nil, fmt.Errorf("unknown generated notice or owner")
	}
	if d.Recipe {
		if strings.TrimSpace(owner.EntryID) == "" || strings.TrimSpace(owner.SourceKey) == "" {
			return nil, fmt.Errorf("recipe notice requires its exact entry and source key")
		}
	} else if owner.EntryID != "" || owner.SourceKey != "" {
		return nil, fmt.Errorf("module notice cannot belong to a recipe entry")
	}
	if d.Dated {
		if _, err := time.Parse("2006-01-02", owner.Date); err != nil {
			return nil, fmt.Errorf("generated notice date: %w", err)
		}
	} else if owner.Date != "" {
		return nil, fmt.Errorf("undated notice cannot carry a date")
	}
	proof := &displayOmission{id: id, owner: owner}
	blocks := []Block{canonicalNoticeBlock(d, proof)}
	if d.Scope != "" {
		scope := *proof
		scope.scope = true
		blocks = append(blocks, canonicalNoticeBlock(d, &scope))
	}
	return blocks, nil
}

func canonicalNoticeBlock(d noticeDefinition, proof *displayOmission) Block {
	text, source := d.Text, d.Source
	if proof.scope {
		text, source = d.Scope, d.ScopeSource
	}
	return Block{Paragraph: &Paragraph{Runs: []Run{{Text: noticeText(text, proof.owner.Date)}}}, Source: source, Role: proof.role, displayOmission: proof}
}

func noticeRoleAllowed(d noticeDefinition, role string) bool {
	if role == "" {
		return true
	}
	if !d.Recipe {
		return false
	}
	want := map[string]string{
		"Cooked yield and household measures are not recorded.": "recipe-section-44",
		"Verified recipe nutrition is unavailable. Source estimates have no validated ingredient equivalence and are not presented as verified nutrition.": "recipe-section-46",
		"No recipe-specific storage or reheating rule was recorded; general provider SOPs are listed in B2-07.":                                            "recipe-section-48",
	}[d.Text]
	return want != "" && role == want
}

func validateNoticeBlock(block Block) error {
	proof := block.displayOmission
	if proof == nil {
		return nil
	}
	canonical, err := NewGeneratedNotice(proof.id, proof.owner)
	if err != nil {
		return err
	}
	index := 0
	if proof.scope {
		index = 1
	}
	if index >= len(canonical) || proof.scope && proof.role != "" || !noticeRoleAllowed(generatedNotices[proof.id], proof.role) {
		return fmt.Errorf("generated notice has an invalid scope or role")
	}
	expected := canonical[index]
	expected.Role = proof.role
	actual, _ := json.Marshal(block)
	want, _ := json.Marshal(expected)
	if !bytes.Equal(actual, want) {
		return fmt.Errorf("generated notice differs from its canonical source")
	}
	return nil
}

func WithGeneratedNoticeRole(block Block, role string) (Block, error) {
	if err := validateNoticeBlock(block); err != nil {
		return Block{}, err
	}
	proof := block.displayOmission
	if proof == nil || proof.scope || !noticeRoleAllowed(generatedNotices[proof.id], role) {
		return Block{}, fmt.Errorf("generated notice does not support this recipe role")
	}
	copy := *proof
	copy.role = role
	block.Role, block.displayOmission = role, &copy
	return block, nil
}

func (block Block) DisplayOmitted() bool {
	return block.displayOmission != nil && !block.displayOmission.scope
}
func (block Block) ProtectedNotice() bool { return block.displayOmission != nil }

func (block Block) HasDisplayContent() bool {
	if block.DisplayOmitted() {
		return false
	}
	if block.Image != nil {
		return true
	}
	if block.Paragraph != nil {
		for _, run := range block.Paragraph.Runs {
			if strings.TrimSpace(run.Text) != "" {
				return true
			}
		}
	}
	return block.Table != nil && len(block.Table.DisplayRows()) > 0
}

func (m Module) ValidateDisplayOmissions(code string) error {
	check := func(blocks []Block, entryID, sourceKey string) error {
		for i, block := range blocks {
			proof := block.displayOmission
			if proof == nil {
				continue
			}
			if err := validateNoticeBlock(block); err != nil {
				return fmt.Errorf("%s generated notice: %w", code, err)
			}
			if proof.owner.Module != code || proof.owner.EntryID != entryID || proof.owner.SourceKey != sourceKey {
				return fmt.Errorf("generated notice occurrence changed at %s/%s", code, entryID)
			}
			if proof.scope {
				if i == 0 || blocks[i-1].displayOmission == nil {
					return fmt.Errorf("generated scope lost its notice")
				}
				previous := *blocks[i-1].displayOmission
				previous.scope, previous.role = true, ""
				if !reflect.DeepEqual(previous, *proof) {
					return fmt.Errorf("generated scope belongs to another occurrence")
				}
			} else if generatedNotices[proof.id].Scope != "" {
				if i+1 == len(blocks) || blocks[i+1].displayOmission == nil || !blocks[i+1].displayOmission.scope {
					return fmt.Errorf("generated notice lost its required visible scope")
				}
				next := *proof
				next.scope, next.role = true, ""
				if !reflect.DeepEqual(next, *blocks[i+1].displayOmission) {
					return fmt.Errorf("generated notice scope occurrence changed")
				}
			}
		}
		return nil
	}
	if err := check(m.Blocks, "", ""); err != nil {
		return err
	}
	for _, entry := range m.Entries {
		if err := check(entry.Blocks, entry.ID, entry.SourceKey); err != nil {
			return err
		}
	}
	return nil
}

func CopyDisplayOmissions(original, copy []Block) error {
	if len(original) != len(copy) {
		return fmt.Errorf("display omission copy changed block count")
	}
	for i, block := range original {
		if err := validateNoticeBlock(block); err != nil {
			return err
		}
		from, _ := json.Marshal(block)
		to, _ := json.Marshal(copy[i])
		if !bytes.Equal(from, to) {
			return fmt.Errorf("display omission copy changed block %d", i)
		}
		copy[i].displayOmission = block.displayOmission
	}
	return nil
}

func CopyModuleDisplayOmissions(code string, original, copy Module) error {
	if err := original.ValidateDisplayOmissions(code); err != nil {
		return err
	}
	if err := CopyDisplayOmissions(original.Blocks, copy.Blocks); err != nil {
		return err
	}
	if len(original.Entries) != len(copy.Entries) {
		return fmt.Errorf("display omission copy changed entry count")
	}
	for i := range original.Entries {
		if original.Entries[i].ID != copy.Entries[i].ID || original.Entries[i].SourceKey != copy.Entries[i].SourceKey {
			return fmt.Errorf("display omission copy changed entry identity")
		}
		if err := CopyDisplayOmissions(original.Entries[i].Blocks, copy.Entries[i].Blocks); err != nil {
			return err
		}
	}
	return copy.ValidateDisplayOmissions(code)
}

func (m Module) DisplaySuppressed() bool {
	if m.Suppressed {
		return true
	}
	if m.Gap != "" || len(m.Entries) > 0 || len(m.Blocks) == 0 {
		return false
	}
	for _, block := range m.Blocks {
		if block.HasDisplayContent() {
			return false
		}
	}
	return true
}
