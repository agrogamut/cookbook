package bookdocx

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDisplayOmissionDigestBindsPrivateState(t *testing.T) {
	for _, change := range []string{"trusted_copy", "lost", "moved", "id", "module", "entry", "source", "date", "role", "scope"} {
		t.Run(change, func(t *testing.T) {
			owner := NoticeOwner{Module: "B2-09", EntryID: "synthetic-recipe", SourceKey: "synthetic-source"}
			blocks := testGeneratedNotice(t, owner, "Cooked yield and household measures are not recorded.")
			m := Module{Blocks: []Block{}, Entries: []Entry{{ID: owner.EntryID, SourceKey: owner.SourceKey, Blocks: append(blocks, Block{Paragraph: &Paragraph{Runs: []Run{{Text: "Synthetic record"}}}})}}}
			before, err := m.DisplayOmissionDigest(owner.Module)
			if err != nil {
				t.Fatal(err)
			}
			public, _ := json.Marshal(m)
			changed := copyModule(m)
			proof := *changed.Entries[0].Blocks[0].displayOmission
			changed.Entries[0].Blocks[0].displayOmission = &proof
			switch change {
			case "lost":
				changed.Entries[0].Blocks[0].displayOmission = nil
			case "moved":
				b := changed.Entries[0].Blocks
				b[0], b[1] = b[1], b[0]
			case "id":
				proof.id += "-other"
			case "module":
				proof.owner.Module = "B2-10"
			case "entry":
				proof.owner.EntryID += "-other"
			case "source":
				proof.owner.SourceKey += "-other"
			case "date":
				proof.owner.Date = "2026-12-02"
			case "role":
				proof.role = "recipe-section-44"
			case "scope":
				proof.scope = true
			}
			afterPublic, _ := json.Marshal(changed)
			if change != "moved" && !bytes.Equal(public, afterPublic) {
				t.Fatal("private state control changed serialized content")
			}
			after, err := changed.DisplayOmissionDigest(owner.Module)
			if change == "trusted_copy" {
				if err != nil || before != after {
					t.Fatalf("exact copy changed proof identity: %v", err)
				}
			} else if err == nil && before == after {
				t.Fatal("private identity or position was not bound")
			}
			if err != nil {
				t.Logf("rejected proof: %v", err)
			}
			original, err := m.DisplayOmissionDigest(owner.Module)
			if err != nil || original != before {
				t.Fatal("mutation changed the original proof")
			}
		})
	}
}

func TestDisplayOmissionDigestAndOccurrenceGuardsCompose(t *testing.T) {
	owner := NoticeOwner{Module: "B2-09", EntryID: "synthetic-recipe", SourceKey: "synthetic-source"}
	blocks := testGeneratedNotice(t, owner, "Cooked yield and household measures are not recorded.")
	blocks[0].RecipeOccurrences = []RecipeOccurrence{{RecipeID: owner.EntryID, SourceKey: owner.SourceKey, Number: 1}}
	m := Module{Entries: []Entry{{ID: owner.EntryID, SourceKey: owner.SourceKey, Blocks: blocks}}}
	if _, err := m.DisplayOmissionDigest(owner.Module); err == nil || !strings.Contains(err.Error(), "canonical") {
		t.Fatalf("a selected occurrence acquired omission authority: %v", err)
	}
	blocks = testGeneratedNotice(t, owner, "Cooked yield and household measures are not recorded.")
	blocks = append(blocks, Block{Table: &Table{KeyValue: true, Rows: [][]string{{"Field", "0"}}, RecipeOccurrences: map[int][]RecipeOccurrence{1: {{RecipeID: owner.EntryID, SourceKey: owner.SourceKey, Number: 1}}}}})
	m.Entries[0].Blocks = blocks
	if _, err := m.DisplayOmissionDigest(owner.Module); err != nil {
		t.Fatal(err)
	}
	if err := (&budget{}).module(m); err == nil || !strings.Contains(err.Error(), "data row") {
		t.Fatalf("omission validation bypassed occurrence row ownership: %v", err)
	}
}
