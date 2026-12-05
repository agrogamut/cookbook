package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/madamgy/recipie/internal/profile"
)

func (h *Handlers) PutGrowthMetadata(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Revision string            `json:"growth_revision"`
		Visits   []json.RawMessage `json:"visits"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid growth metadata request")
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF || body.Revision == "" || body.Visits == nil {
		writeError(w, http.StatusBadRequest, "growth_revision and visits are required")
		return
	}
	visits := make([]profile.GrowthMetadata, 0, len(body.Visits))
	for _, raw := range body.Visits {
		var fields map[string]json.RawMessage
		var visit profile.GrowthMetadata
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if json.Unmarshal(raw, &fields) != nil || fields["measurement_position"] == nil || fields["edema"] == nil || decoder.Decode(&visit) != nil {
			writeError(w, http.StatusBadRequest, "each visit requires explicit measurement_position and edema, using null for unknown")
			return
		}
		visits = append(visits, visit)
	}
	if err := profile.ValidateGrowthMetadata(visits); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	revision, err := profile.SaveGrowthMetadata(r.Context(), h.pool, chi.URLParam(r, "childID"), body.Revision, visits)
	if errors.Is(err, profile.ErrGrowthConflict) {
		writeError(w, http.StatusConflict, "Growth records changed. Reload the saved child before saving metadata.")
		return
	}
	if errors.Is(err, profile.ErrNotFound) {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save growth metadata")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"growth_revision": revision})
}
