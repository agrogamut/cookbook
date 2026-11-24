package book

import (
	"context"
	"sync"

	"github.com/madamgy/recipie/internal/models"
)

type SelectionRun struct {
	MealCategoryID string              `json:"meal_category_id"`
	State          string              `json:"state"`
	Result         models.EngineResult `json:"result"`
}

func selectionRun(id string, result models.EngineResult) SelectionRun {
	state := "ran_with_zero_candidates"
	if len(result.Recipes) > 0 {
		state = "ran_with_selected_ids"
	}
	if result.RecipeHold != nil {
		state = "selection_not_run_due_to_hold"
	}
	return SelectionRun{MealCategoryID: id, State: state, Result: result}
}

type FallbackAttempt struct {
	MealCategoryID string `json:"meal_category_id"`
	Stage          string `json:"stage"`
	State          string `json:"state"`
	RecipeID       string `json:"recipe_id,omitempty"`
}

type fallbackTraceKey struct{}
type fallbackTrace struct {
	sync.Mutex
	attempts []FallbackAttempt
}

func traceFallback(ctx context.Context, cp models.ChildProfile, meal, stage, id string, err error) {
	trace, _ := ctx.Value(fallbackTraceKey{}).(*fallbackTrace)
	if trace == nil {
		return
	}
	state := "no_match"
	if id != "" {
		state = "returned_record"
	}
	if err != nil {
		state = "error"
	}
	if cp.RecipeHold() != nil {
		state = "not_run_due_to_hold"
	}
	trace.Lock()
	defer trace.Unlock()
	trace.attempts = append(trace.attempts, FallbackAttempt{MealCategoryID: meal, Stage: stage, State: state, RecipeID: id})
}
