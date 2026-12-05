package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/madamgy/recipie/internal/growth"
)

func (h *Handlers) CalculateGrowth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input *growth.Input
	if err := decoder.Decode(&input); err != nil || input == nil {
		writeError(w, http.StatusBadRequest, "expected a growth calculation object with recognized fields")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "expected one growth calculation object")
		return
	}
	writeJSON(w, http.StatusOK, growth.Calculate(*input))
}

func (h *Handlers) GrowthReferenceDocumentation(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, growth.ReferenceDocumentation())
}
