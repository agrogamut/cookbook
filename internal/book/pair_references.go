package book

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
)

type RecipeIdentity struct {
	Source      string               `json:"source"`
	RecipeID    string               `json:"recipe_id"`
	Version     string               `json:"version"`
	CandidateID string               `json:"candidate_id,omitempty"`
	Revision    *casesource.Citation `json:"revision,omitempty"`
}

type RecipePairReference struct {
	Identity RecipeIdentity           `json:"identity"`
	Pointer  bookdocx.RecipeReference `json:"pointer"`
}

var numberedRecipeName = regexp.MustCompile(`(?:^|\s)#[0-9]+(?:\s|$)`)

func recipeIdentity(r RecipeCard) (RecipeIdentity, string) {
	id := RecipeIdentity{Source: r.Source, RecipeID: r.RecipeID, Version: r.RecipeVersion, CandidateID: r.SourceCandidateID}
	if strings.TrimSpace(id.RecipeID) == "" || strings.TrimSpace(id.Version) == "" {
		return RecipeIdentity{}, ""
	}
	switch r.Source {
	case "provider":
		if r.SourceRevision != nil || r.SourceCandidateID != "" {
			return RecipeIdentity{}, ""
		}
	case casesource.CandidateSource:
		c := r.SourceRevision
		if c == nil || c.RecipeID != r.RecipeID || c.ArchiveSHA256 != r.RecipeVersion ||
			len(c.ArchiveSHA256) != 64 || len(c.MemberSHA256) != 64 || c.Workbook == "" || c.Sheet == "" || c.Row < 1 || c.Case < 1 ||
			r.SourceCandidateID != casesource.CandidateID(c.ArchiveSHA256, c.RecipeID) {
			return RecipeIdentity{}, ""
		}
		copy := *c
		id.Revision = &copy
	default:
		return RecipeIdentity{}, ""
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
	for i := range n.Books {
		n.Books[i].RecipeReferences = nil
	}
	if set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil || n.recipeHold != nil {
		return
	}
	if len(set.RecipeReferences) == 0 {
		return
	}
	reject := func(reason string) {
		for i := range n.Omissions {
			n.Omissions[i] = append(n.Omissions[i], "Recipe pair references withheld: "+reason)
		}
	}
	expected, _ := buildRecipeReferences(set.Book2)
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
}
