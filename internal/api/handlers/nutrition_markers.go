package handlers

import (
	"net/http"

	"github.com/madamgy/recipie/internal/engine"
)

func (h *Handlers) ReferenceNutritionMarkers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, engine.NutritionMarkerKeys())
}
