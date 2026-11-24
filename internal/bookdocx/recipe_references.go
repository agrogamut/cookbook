package bookdocx

import (
	"encoding/hex"
	"fmt"
	"strings"
)

func validateRecipeReferences(req Request) error {
	if len(req.RecipeReferences) == 0 {
		return nil
	}
	if req.Language != "en" || len(req.RecipeReferences) > MaxEntries {
		return fmt.Errorf("unsupported recipe pair reference request")
	}
	seen := map[int]bool{}
	positions := map[string]bool{}
	labels := map[string]bool{}
	var budget budget
	for _, ref := range req.RecipeReferences {
		key, err := hex.DecodeString(ref.SourceKey)
		if err != nil || len(key) != 32 || ref.Number < 1 || seen[ref.Number] || ref.Entry < 0 ||
			strings.TrimSpace(ref.Title) == "" || strings.TrimSpace(ref.Meal) == "" || ref.RecipeID == "" {
			return fmt.Errorf("invalid or ambiguous recipe pair reference")
		}
		seen[ref.Number] = true
		label := strings.ToLower(strings.Join(strings.Fields(ref.Meal), " ") + "\x00" + strings.Join(strings.Fields(ref.Title), " "))
		if labels[label] {
			return fmt.Errorf("recipe pair names are ambiguous")
		}
		labels[label] = true
		for _, text := range []string{ref.Title, ref.Meal, ref.RecipeID, ref.Module} {
			if err := budget.string(text); err != nil {
				return fmt.Errorf("recipe pair reference: %w", err)
			}
		}
		switch ref.Module {
		case "B2-09", "B2-10", "B2-11", "B2-12", "B2-13", "B2-14":
		default:
			return fmt.Errorf("recipe pair reference has no meal destination")
		}
		position := fmt.Sprintf("%s/%d", ref.Module, ref.Entry)
		if positions[position] {
			return fmt.Errorf("recipe pair destination is ambiguous")
		}
		positions[position] = true
		if req.Book == 1 {
			m := req.Modules["B1-03"]
			if m.Gap != "" || len(m.Blocks) == 0 {
				return fmt.Errorf("recipe pair index is absent")
			}
		} else if req.Book == 2 {
			m := req.Modules[ref.Module]
			if m.Gap != "" || ref.Entry >= len(m.Entries) {
				return fmt.Errorf("recipe pair destination is absent")
			}
			e := m.Entries[ref.Entry]
			if e.ID != ref.RecipeID || e.SourceKey != ref.SourceKey {
				return fmt.Errorf("recipe pair destination changed source identity")
			}
		}
	}
	return nil
}
