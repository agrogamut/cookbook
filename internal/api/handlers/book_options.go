package handlers

import (
	"net/http"

	"github.com/madamgy/recipie/internal/book"
)

func decodeStoredBookOptions(w http.ResponseWriter, r *http.Request) ([]book.AssembleOption, bool) {
	if r.Method != http.MethodPost {
		return nil, true
	}
	var options generationOptions
	if err := decodeBookBody(w, r, 4096, &options); err != nil {
		writeError(w, http.StatusBadRequest, "malformed generation options: "+err.Error())
		return nil, false
	}
	opts, err := options.assembleOptions()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return opts, true
}
