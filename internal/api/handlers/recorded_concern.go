package handlers

import (
	"net/http"

	"github.com/madamgy/recipie/internal/portal"
	"github.com/madamgy/recipie/internal/profile"
)

func (h *Handlers) linkedBookHistory(w http.ResponseWriter, r *http.Request, childID string) (profile.Stored, bool) {
	if childID == "" {
		return profile.Stored{}, true
	}
	allowed, err := portal.CanAccessProfile(r.Context(), h.pool, childID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "record access check failed: "+err.Error())
		return profile.Stored{}, false
	}
	if !allowed {
		writeError(w, http.StatusNotFound, "Child record not found.")
		return profile.Stored{}, false
	}
	return h.loadBookProfile(w, r, childID)
}
