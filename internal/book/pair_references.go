package book

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
)

type RecipeIdentity struct {
	Source      string                  `json:"source"`
	RecipeID    string                  `json:"recipe_id"`
	Version     string                  `json:"version,omitempty"`
	CandidateID string                  `json:"candidate_id,omitempty"`
	Revision    *casesource.Citation    `json:"revision,omitempty"`
	Snapshot    *SelectedRecipeSnapshot `json:"selected_snapshot,omitempty"`
}

type RecipePairReference struct {
	Identity RecipeIdentity           `json:"identity"`
	Pointer  bookdocx.RecipeReference `json:"pointer"`
}

type PairedReferenceExpectation struct {
	State      string                     `json:"state"`
	Reason     string                     `json:"reason,omitempty"`
	References []bookdocx.RecipeReference `json:"references,omitempty"`
}

func (n NativeSet) PairedReferenceExpectation() PairedReferenceExpectation {
	out := n.pairedReferences
	out.References = append([]bookdocx.RecipeReference(nil), out.References...)
	return out
}

func validatePairedReferences(actual []bookdocx.RecipeReference, options ReaderOptions) error {
	current, err := book1FixedSourceRequired(options)
	if err != nil || !current {
		return err
	}
	expected := options.PairedReferences
	if expected == nil {
		return fmt.Errorf("paired recipe reference outcome is unavailable")
	}
	held := options.Book1 != nil && options.Book1.RecipeHold != nil || options.Book2 != nil && options.Book2.RecipeHold != nil
	switch expected.State {
	case "held":
		if !held || expected.Reason == "" || len(expected.References) != 0 {
			return fmt.Errorf("paired recipe reference hold is inconsistent")
		}
	case "none_selected":
		if held || expected.Reason == "" || len(expected.References) != 0 {
			return fmt.Errorf("paired recipe reference outcome is inconsistent")
		}
	case "available":
		if held || len(expected.References) == 0 {
			return fmt.Errorf("paired recipe reference outcome is inconsistent")
		}
	case "unavailable":
		return fmt.Errorf("paired recipe reference outcome is unavailable: %s", expected.Reason)
	default:
		return fmt.Errorf("paired recipe reference outcome is unknown")
	}
	if !slices.Equal(actual, expected.References) {
		return fmt.Errorf("paired recipe references do not match the generation snapshot")
	}
	return nil
}

var numberedRecipeName = regexp.MustCompile(`(?:^|\s)#[0-9]+(?:\s|$)`)

func recipeIdentity(r RecipeCard) (RecipeIdentity, string) {
	id := RecipeIdentity{Source: r.Source, RecipeID: r.RecipeID, Version: r.RecipeVersion, CandidateID: r.SourceCandidateID}
	if strings.TrimSpace(id.RecipeID) == "" || strings.TrimSpace(id.Version) == "" {
		return RecipeIdentity{}, ""
	}
	switch r.Source {
	case "provider":
		if r.SourceRevision != nil || r.SourceCandidateID != "" || r.selectedSnapshot != nil {
			return RecipeIdentity{}, ""
		}
	case casesource.CandidateSource:
		c := r.SourceRevision
		if r.selectedSnapshot != nil || c == nil || c.RecipeID != r.RecipeID || c.ArchiveSHA256 != r.RecipeVersion ||
			len(c.ArchiveSHA256) != 64 || len(c.MemberSHA256) != 64 || c.Workbook == "" || c.Sheet == "" || c.Row < 1 || c.Case < 1 ||
			r.SourceCandidateID != casesource.CandidateID(c.ArchiveSHA256, c.RecipeID) {
			return RecipeIdentity{}, ""
		}
		copy := *c
		id.Revision = &copy
	default:
		snapshot, valid := fallbackSnapshotIdentity(r)
		if !valid {
			return RecipeIdentity{}, ""
		}
		id.Version, id.Snapshot = "", snapshot
	}
	encoded, _ := json.Marshal(id)
	return id, fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func recipeMealModule(title string) string {
	switch strings.ToLower(title) {
	case "breakfast":
		return "B2-09"
	case "mid-morning":
		return "B2-10"
	case "lunch":
		return "B2-11"
	case "school tiffin":
		return "B2-12"
	case "evening snack", "snack":
		return "B2-13"
	case "dinner":
		return "B2-14"
	}
	return ""
}

func buildRecipeReferences(b Book2) ([]RecipePairReference, []string) {
	if b.RecipeHold != nil {
		return nil, nil
	}
	if !b.Metadata.GenerationDate.IsZero() {
		if err := validateFallbackBook(b, nil, b.selectedDisplay); err != nil {
			return nil, []string{err.Error()}
		}
	}
	var refs []RecipePairReference
	var omitted []string
	numbers := map[int]bool{}
	entries := map[string]int{}
	labels := map[string]int{}
	for _, meal := range b.MealSections {
		for _, card := range meal.Recipes {
			labels[recipeReferenceLabel(meal.Title, card.Title)]++
		}
	}
	for _, meal := range b.MealSections {
		module := recipeMealModule(meal.Title)
		for _, card := range meal.Recipes {
			if card.Number < 1 || numbers[card.Number] {
				return nil, []string{"Recipe pair references withheld: selected recipe ordinals are missing or ambiguous."}
			}
			numbers[card.Number] = true
			entry := entries[module]
			entries[module]++
			id, key := recipeIdentity(card)
			if module == "" || key == "" || strings.TrimSpace(card.Title) == "" {
				omitted = append(omitted, fmt.Sprintf("Recipe pair reference unavailable for %s: exact source identity, title or meal destination missing.", card.RecipeID))
				continue
			}
			if labels[recipeReferenceLabel(meal.Title, card.Title)] != 1 {
				omitted = append(omitted, fmt.Sprintf("Recipe pair reference unavailable for %s: dish and meal names do not uniquely identify the selected occurrence.", card.RecipeID))
				continue
			}
			if numberedRecipeName.MatchString(card.Title) || strings.Contains(card.Title, card.RecipeID) {
				omitted = append(omitted, fmt.Sprintf("Recipe pair reference unavailable for %s: source title contains a coded label and no verified readable alias is recorded.", card.RecipeID))
				continue
			}
			refs = append(refs, RecipePairReference{Identity: id, Pointer: bookdocx.RecipeReference{
				SourceKey: key, RecipeID: card.RecipeID, Number: card.Number, Title: card.Title,
				Meal: meal.Title, Module: module, Entry: entry,
			}})
		}
	}
	return refs, omitted
}

func recipeReferenceLabel(meal, title string) string {
	return strings.ToLower(strings.Join(strings.Fields(meal), " ") + "\x00" + strings.Join(strings.Fields(title), " "))
}

func bindRecipeReferences(n *NativeSet, set Set) {
	n.pairedReferences = PairedReferenceExpectation{State: "unavailable", Reason: "The paired reference outcome is unavailable."}
	for i := range n.Books {
		n.Books[i].RecipeReferences = nil
	}
	hold := set.Book1.RecipeHold
	if hold == nil {
		hold = set.Book2.RecipeHold
	}
	if hold == nil {
		hold = n.recipeHold
	}
	if hold != nil {
		n.pairedReferences = PairedReferenceExpectation{State: "held", Reason: hold.Message}
		return
	}
	if hasHeldSelectionTrace(set.Book2) {
		n.pairedReferences.Reason = "Selection hold telemetry conflicts with the assembled hold state."
		return
	}
	if len(set.RecipeReferences) == 0 {
		expected, omissions := buildRecipeReferences(set.Book2)
		empty, reason := completedEmptyRecipeSelection(set.Book2)
		switch {
		case len(expected) != 0:
			n.pairedReferences.Reason = "The selected recipe reference snapshot is unavailable."
		case len(omissions) != 0:
			n.pairedReferences.Reason = strings.Join(omissions, " ")
		case empty:
			n.pairedReferences = PairedReferenceExpectation{State: "none_selected", Reason: "No recipes appear in the generated book."}
		default:
			n.pairedReferences.Reason = reason
		}
		return
	}
	reject := func(reason string) {
		n.pairedReferences = PairedReferenceExpectation{State: "unavailable", Reason: "Recipe pair references withheld: " + reason}
		for i := range n.Omissions {
			n.Omissions[i] = append(n.Omissions[i], "Recipe pair references withheld: "+reason)
		}
	}
	expected, omissions := buildRecipeReferences(set.Book2)
	if !reflect.DeepEqual(set.RecipeReferences, expected) {
		reject("selected recipe snapshot changed.")
		return
	}
	if n.Books[0].Language != "en" || n.Books[1].Language != "en" {
		reject("named reference wording is available only in English.")
		return
	}
	if index, ok := n.Books[0].Modules["B1-03"]; !ok || index.Gap != "" || len(index.Blocks) == 0 {
		reject("Book 1 recipe index is absent.")
		return
	}
	var pointers []bookdocx.RecipeReference
	for _, ref := range expected {
		p := ref.Pointer
		module := n.Books[1].Modules[p.Module]
		if p.Entry >= len(module.Entries) || module.Entries[p.Entry].ID != p.RecipeID || module.Entries[p.Entry].SourceKey != p.SourceKey {
			reject("Book 2 selected occurrence is absent or changed.")
			return
		}
		pointers = append(pointers, p)
	}
	for i := range n.Books {
		n.Books[i].RecipeReferences = append([]bookdocx.RecipeReference(nil), pointers...)
	}
	n.pairedReferences = PairedReferenceExpectation{State: "available", Reason: strings.Join(omissions, " "), References: append([]bookdocx.RecipeReference(nil), pointers...)}
}

func completedEmptyRecipeSelection(b Book2) (bool, string) {
	if len(b.SelectionRuns) == 0 {
		return false, "The recipe selection outcome is unavailable."
	}
	for _, run := range b.SelectionRuns {
		if run.Result.RecipeHold != nil || run.State == "selection_not_run_due_to_hold" {
			return false, "A recipe selection was skipped because of a hold."
		}
		if run.State == "ran_with_selected_ids" || len(run.Result.Recipes) != 0 {
			return false, "Recipe selection returned candidates but no recipe cards are available."
		}
		if run.State != "ran_with_zero_candidates" || len(run.Result.Steps) == 0 {
			return false, "The recipe selection outcome is incomplete."
		}
		last := run.Result.Steps[len(run.Result.Steps)-1]
		if last.Step != 13 || last.Name != "Recipe count target" || last.Kind != "target" || last.Execution != "" || last.CandidatesIn < 0 || last.CandidatesOut != 0 {
			return false, "The recipe selection outcome is incomplete or inconsistent."
		}
	}
	for _, attempt := range b.FallbackAttempts {
		switch {
		case attempt.State == "error":
			return false, "A recipe fallback reported an error."
		case attempt.State == "returned_record":
			return false, "A fallback returned a record but no recipe cards are available."
		case attempt.RecipeID != "":
			return false, "A recipe fallback recorded an identifier without a completed result."
		case attempt.State != "no_match":
			return false, "The recipe fallback outcome is unavailable."
		}
	}
	for _, section := range b.MealSections {
		if len(section.Recipes) != 0 {
			return false, "Recipe cards are present but their references are unavailable."
		}
	}
	return true, ""
}
