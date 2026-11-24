package models

import "strings"

const SwallowingConcernField = "Dysphagia_Suspected"

const SwallowingReviewMessage = "Recipes are on hold. A specialist needs to review the recipes before they are released."

type RecipeHold struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func IsSwallowingConcern(field, value string) bool {
	return field == SwallowingConcernField && strings.EqualFold(value, "Yes")
}

func (p ChildProfile) RecipeHold() *RecipeHold {
	if !p.RecordedSwallowingConcern && !IsSwallowingConcern(SwallowingConcernField, p.ClinicalFlags[SwallowingConcernField]) {
		return nil
	}
	return &RecipeHold{Code: "swallowing-specialist-review", Message: SwallowingReviewMessage}
}
