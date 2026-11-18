package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/madamgy/recipie/internal/book"
)

func decodeStoredBookOptions(w http.ResponseWriter, r *http.Request) ([]book.AssembleOption, bool) {
	if r.Method != http.MethodPost {
		return nil, true
	}
	var options struct {
		ClinicalMarker string `json:"clinical_marker"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(&options); err != nil {
		writeError(w, http.StatusBadRequest, "malformed generation options: "+err.Error())
		return nil, false
	}
	return []book.AssembleOption{book.WithClinicalMarker(options.ClinicalMarker)}, true
}
