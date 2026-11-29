package handlers

import (
	"net/http"

	"github.com/madamgy/recipie/internal/book"
)

type generationOptions struct {
	ClinicalMarker         string   `json:"clinical_marker,omitempty"`
	PlannerRows            []string `json:"planner_rows,omitempty"`
	ToiletTrainingSelected bool     `json:"toilet_training_selected,omitempty"`
	FoodRefusalSelected    bool     `json:"food_refusal_selected,omitempty"`
	BedWettingSelected     bool     `json:"bed_wetting_selected,omitempty"`
	RecoverySelected       bool     `json:"recovery_selected,omitempty"`
}

func (o generationOptions) assembleOptions() ([]book.AssembleOption, error) {
	if err := book.ValidatePlannerRows(o.PlannerRows); err != nil {
		return nil, err
	}
	return []book.AssembleOption{book.WithClinicalMarker(o.ClinicalMarker), book.WithPlannerRows(o.PlannerRows), book.WithToiletTrainingSelected(o.ToiletTrainingSelected), book.WithFoodRefusalSelected(o.FoodRefusalSelected), book.WithBedWettingSelected(o.BedWettingSelected), book.WithRecoverySelected(o.RecoverySelected)}, nil
}

func (h *Handlers) ReferencePlannerRows(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, book.PlannerRowChoices())
}
