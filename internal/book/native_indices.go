package book

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

type nativeIndexQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func NativeIndices(ctx context.Context, pool nativeIndexQuerier, set Set, n *NativeSet) error {
	if n.recipeHold != nil || set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil {
		return applyNativeIndicesHold(set, n)
	}
	byID := map[string][]RecipeCard{}
	var providerIDs []string
	for _, meal := range set.Book2.MealSections {
		for _, r := range meal.Recipes {
			if r.Source == "provider" && r.SourceRevision == nil {
				byID[r.RecipeID] = append(byID[r.RecipeID], r)
				providerIDs = append(providerIDs, r.RecipeID)
			}
		}
	}
	groups := map[int][][]string{}
	cards := map[int][]RecipeCard{}
	add := func(module int, card RecipeCard, field, value string) {
		groups[module] = append(groups[module], []string{card.RecipeID, card.Title, field, value})
		cards[module] = append(cards[module], card)
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT r.recipe_id,i.ingredient_id,i.english_name,i.food_group
		FROM recipe_master r CROSS JOIN LATERAL unnest(string_to_array(r.ingredient_ids,';')) occurrence(id)
		JOIN ingredient_master i ON i.ingredient_id=btrim(occurrence.id)
		WHERE r.recipe_id=ANY($1) ORDER BY r.recipe_id,i.ingredient_id`, providerIDs)
	if err != nil {
		return fmt.Errorf("native ingredient indices: %w", err)
	}
	for rows.Next() {
		var id, ingredient, name, group string
		if err := rows.Scan(&id, &ingredient, &name, &group); err != nil {
			rows.Close()
			return err
		}
		module := 0
		switch group {
		case "Cereal", "Cereal product", "Millet", "Millet product", "Pseudocereal", "Cereal-like grain", "Cereal-like seed", "Flour", "Fermented cereal mix":
			module = 16
		case "Pulse", "Pulse product", "Legume", "Soy product":
			module = 17
		case "Vegetable", "Leafy vegetable", "Root vegetable", "Fruit", "Dried fruit", "Tuber":
			module = 18
		case "Dairy":
			module = 19
		case "Fish", "Dried fish", "Fish product":
			module = 21
		}
		if group == "Animal protein" {
			switch name {
			case "Egg", "Duck egg", "Quail egg":
				module = 20
			case "Chicken", "Mutton/Goat meat":
				module = 22
			}
		}
		if module != 0 {
			for _, card := range byID[id] {
				add(module, card, "ingredient_master "+ingredient, name+"; food_group="+group)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, meal := range set.Book2.MealSections {
		for _, r := range meal.Recipes {
			growth, clinical := r.SourceFields["Growth_Target"], r.SourceFields["Clinical_Tag"]
			for _, tag := range r.NutritionTags {
				if strings.HasPrefix(tag, "Growth target: ") {
					growth = strings.TrimPrefix(tag, "Growth target: ")
				}
				if strings.HasPrefix(tag, "Clinical tag: ") {
					clinical = strings.TrimPrefix(tag, "Clinical tag: ")
				}
			}
			switch growth {
			case "Balanced growth support", "Catch-up nutrition support", "Energy adequacy", "Healthy weight maintenance":
				add(23, r, "Growth_Target", growth)
			case "Protein adequacy":
				add(24, r, "Growth_Target", growth)
			case "Iron adequacy":
				add(25, r, "Growth_Target", growth)
			case "Calcium adequacy":
				add(26, r, "Growth_Target", growth)
			case "Fibre adequacy":
				add(27, r, "Growth_Target", growth)
			}
			switch clinical {
			case "Iron-deficiency-support option":
				add(25, r, "Clinical_Tag", clinical)
			case "Constipation-support option":
				add(31, r, "Clinical_Tag", clinical)
			case "Fever/recovery option", "Fever/recovery/low appetite":
				add(29, r, "Clinical_Tag", clinical)
			case "Diarrhoea recovery option", "Vomiting recovery option":
				add(30, r, "Clinical_Tag", clinical)
			}
			if r.SourceRevision != nil {
				switch strings.TrimSpace(strings.Split(clinical, " | ")[0]) {
				case "Growth", "Growth/Diet Pattern":
					add(23, r, "Clinical_Tag", clinical)
				case "Iron/Anemia":
					add(25, r, "Clinical_Tag", clinical)
				case "Bone Health":
					add(26, r, "Clinical_Tag", clinical)
				case "Constipation":
					add(27, r, "Clinical_Tag", clinical)
					add(31, r, "Clinical_Tag", clinical)
				case "Acute Diarrhoea", "Vomiting/Poor Intake":
					add(30, r, "Clinical_Tag", clinical)
				}
			}
		}
	}
	for module, values := range groups {
		key := fmt.Sprintf("B2-%02d", module)
		table, err := nativeOccurrenceIndexTable(values, cards[module])
		if err != nil {
			return fmt.Errorf("native category %s: %w", key, err)
		}
		blocks := []bookdocx.Block{nativeText("Index of recipes already selected for this child; categories retain the named source field and are not nutrient measurements or treatment prescriptions."), table}
		if module >= 16 && module <= 22 {
			blocks = append(blocks, nativeText("Source case ingredients have no verified food-group crosswalk and are not assigned to these groups by numeric ingredient suffix."))
		}
		n.Books[1].Modules[key] = bookdocx.Module{Blocks: blocks}
		n.nativeOwnIndex(key, blocks, values, cards[module])
	}
	return nil
}

func applyNativeIndicesHold(set Set, n *NativeSet) error {
	for i, request := range n.Books {
		for code, module := range request.Modules {
			for _, block := range module.Blocks {
				if strings.Contains(block.Source, "fixed-guidance/") && (i != 0 || (code != "B1-02" && code != "B1-03" && code != "B1-11") || !strings.HasPrefix(block.Source, fixedGuidancePrefix)) {
					return fmt.Errorf("fixed guidance source is misplaced at %s", code)
				}
			}
			for _, entry := range module.Entries {
				if strings.Contains(entry.ID, "fixed-guidance/") || strings.Contains(entry.SourceKey, "fixed-guidance/") {
					return fmt.Errorf("fixed guidance source is misplaced inside %s", code)
				}
				for _, block := range entry.Blocks {
					if strings.Contains(block.Source, "fixed-guidance/") {
						return fmt.Errorf("fixed guidance source is misplaced inside %s", code)
					}
				}
			}
		}
	}
	module, ok := n.Books[0].Modules["B1-03"]
	if !ok {
		return fmt.Errorf("fixed guidance source coverage changed at B1-03")
	}
	var expected []bookdocx.Block
	if n.Books[0].Language == "en" {
		var err error
		expected, err = fixedGuidanceModuleExpected("B1-03", &set.Book1, &set.Book2, true)
		if err != nil {
			return err
		}
	} else {
		expected = []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}
	}
	if !reflect.DeepEqual(module, bookdocx.Module{Blocks: expected}) {
		return fmt.Errorf("fixed guidance source coverage changed at B1-03")
	}
	if n.fallback == nil {
		return fmt.Errorf("fixed guidance ownership missing at B1-03")
	}
	base := nativeModulePath(1, "B1-03")
	owners := NativeSet{fallback: &nativeFallbackContext{Bindings: map[string]nativeFallbackBinding{}}}
	for _, cell := range nativeBlockCells(expected[:1], base) {
		owners.fallback.Bindings[cell.Path] = nativeFallbackBinding{Owner: nativeFallbackOwner{Source: "builder", Revision: nativeFallbackBuilder, Field: strings.TrimPrefix(cell.Path, "/Books/0/Modules/")}}
	}
	for i, block := range expected {
		if strings.HasPrefix(block.Source, fixedGuidancePrefix) {
			owners.nativeOwnBlocks(base, []bookdocx.Block{block}, i, fixedGuidanceOwner("B1-03", block), true)
		}
	}
	actual := map[string]nativeFallbackBinding{}
	for path, binding := range n.fallback.Bindings {
		if path == base || strings.HasPrefix(path, base+"/") {
			actual[path] = binding
		}
	}
	if !reflect.DeepEqual(actual, owners.fallback.Bindings) {
		return fmt.Errorf("fixed guidance ownership changed at B1-03")
	}
	applyNativeRecipeHold(set, n)
	n.Books[0].Modules["B1-03"] = module
	return nil
}

func nativeIndexTable(values [][]string) bookdocx.Block {
	block := nativeTable(append([][]string{{"Original recipe ID", "Recipe", "Source field", "Source value"}}, values...)...)
	block.Table.Header = true
	return block
}

func nativeOccurrenceIndexTable(values [][]string, cards []RecipeCard) (bookdocx.Block, error) {
	if len(values) != len(cards) {
		return bookdocx.Block{}, fmt.Errorf("category rows lost their selected source identities")
	}
	block := nativeIndexTable(values)
	block.Table.RecipeOccurrences = map[int][]bookdocx.RecipeOccurrence{}
	for i, card := range cards {
		ref := recipeOccurrence(card)
		if len(values[i]) != 4 || values[i][0] != card.RecipeID || values[i][1] != card.Title || ref.SourceKey == "" || ref.Number < 1 {
			return bookdocx.Block{}, fmt.Errorf("category row has no exact selected occurrence: %s", card.RecipeID)
		}
		block.Table.RecipeOccurrences[i+1] = []bookdocx.RecipeOccurrence{ref}
	}
	return block, nil
}
