package handlers

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/profile"
)

// bookSetResponse is the wire shape of one generation run. Both books are returned rendered,
// because the set exists so that an operator never has to make two requests and hope they
// describe the same child.
//
// Omissions are split three ways rather than concatenated: an operator needs to know whether
// a missing thing is a fact about the child's stored profile (and so affects both books) or
// about one book's own corpus coverage. Every list is non-nil, so a client can render it
// without a null check.
type bookSetResponse struct {
	ChildID string    `json:"child_id"`
	AsOf    time.Time `json:"as_of"`
	Book1   string    `json:"book1_html"`
	Book2   string    `json:"book2_html"`

	ProfileOmissions []string `json:"profile_omissions"`
	Book1Omissions   []string `json:"book1_omissions"`
	Book2Omissions   []string `json:"book2_omissions"`
}

// renderSet assembles both books and renders both to HTML.
//
// On any failure it writes the response itself and returns ok=false, always a 500. A set is
// all-or-nothing: an assembly failure in either book fails the run rather than serving half
// a deliverable an operator might mistake for the whole thing. Nothing withholds a book for
// a clinical reason any more (SP1).
func (h *Handlers) renderSet(w http.ResponseWriter, r *http.Request, s profile.Stored) (bookSetResponse, book.Set, bool) {
	opts, ok := decodeStoredBookOptions(w, r)
	if !ok {
		return bookSetResponse{}, book.Set{}, false
	}
	return h.renderSetWithPhotos(w, r, s, nil, nil, nil, opts...)
}

// renderSetWithPhotos is renderSet with three optional images: the front cover's child
// photo, the back cover's parents' photo, and a photograph of an already-written
// prescription. All three are attached after assembly rather than carried through it --
// none changes a recipe, a filter or an omission, so threading any of them through the
// assemblers would put a decoration in the path of the clinical logic.
func (h *Handlers) renderSetWithPhotos(w http.ResponseWriter, r *http.Request, s profile.Stored, photo, parentsPhoto, prescriptionPhoto *book.ChildPhoto, opts ...book.AssembleOption) (bookSetResponse, book.Set, bool) {
	ctx := r.Context()
	asOf := time.Now().UTC()

	set, err := book.AssembleSet(ctx, h.pool, s, asOf, append(opts, book.WithDrafter(h.drafter))...)
	if err != nil {
		writeError(w, bookAssemblyStatus(err), "book set assembly failed: "+err.Error())
		return bookSetResponse{}, book.Set{}, false
	}

	// Book 1 only, all three photos -- Book 2 is a working recipe document, its cover
	// carries no photo upload of any kind.
	if photo != nil {
		set.Book1.Child.Photo = photo
	}
	if parentsPhoto != nil {
		set.Book1.Metadata.ParentsPhoto = parentsPhoto
	}
	if prescriptionPhoto != nil {
		set.Book1.Metadata.PrescriptionPhoto = prescriptionPhoto
	}

	var buf1, buf2 bytes.Buffer
	if err := book.RenderHTML(&buf1, book.Kind1, set.Book1.Metadata, set.Book1); err != nil {
		writeError(w, http.StatusInternalServerError, "book1 render failed: "+err.Error())
		return bookSetResponse{}, book.Set{}, false
	}
	if err := book.RenderHTML(&buf2, book.Kind2, set.Book2.Metadata, set.Book2); err != nil {
		writeError(w, http.StatusInternalServerError, "book2 render failed: "+err.Error())
		return bookSetResponse{}, book.Set{}, false
	}

	// Both books share one Metadata.Language (bookLanguage derives it from the same
	// s.LanguageID for both), so this either translates both or neither -- a set that showed
	// one book in Bengali and the other in English would read as broken, not bilingual.
	book1HTML, book2HTML := buf1.Bytes(), buf2.Bytes()
	if set.Book1.Metadata.Language == "bn" {
		translated, err := book.TranslateHTML(aidraft.WithUsageBook(ctx, "book1"), book1HTML, h.drafter, "bn")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "book1 translation failed: "+err.Error())
			return bookSetResponse{}, book.Set{}, false
		}
		book1HTML = translated
	}
	if set.Book2.Metadata.Language == "bn" {
		translated, err := book.TranslateHTML(aidraft.WithUsageBook(ctx, "book2"), book2HTML, h.drafter, "bn")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "book2 translation failed: "+err.Error())
			return bookSetResponse{}, book.Set{}, false
		}
		book2HTML = translated
	}

	return bookSetResponse{
		ChildID:          set.ChildID,
		AsOf:             set.AsOf,
		Book1:            string(book1HTML),
		Book2:            string(book2HTML),
		ProfileOmissions: set.ProfileOmissions,
		Book1Omissions:   set.Book1Omissions,
		Book2Omissions:   set.Book2Omissions,
	}, set, true
}

func bookAssemblyStatus(err error) int {
	if errors.Is(err, engine.ErrInvalidProfile) || errors.Is(err, profile.ErrInvalidProfile) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// BookSetPreview runs one generation and returns both of the child's books.
//
// This is the endpoint the console uses. The per-book endpoints remain for fetching one book
// directly, but a run is a set: both books come from a single stored profile read at a single
// instant, so the two can never disagree about the child they describe.
func (h *Handlers) BookSetPreview(w http.ResponseWriter, r *http.Request) {
	s, ok := h.loadBookProfile(w, r, chi.URLParam(r, "childID"))
	if !ok {
		return
	}
	resp, _, ok := h.renderSet(w, r, s)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// BookSetDownload prints both books and serves them as one zip.
//
// A zip of two PDFs rather than one merged PDF: they are two books, with their own covers and
// their own page numbering, and merging them would renumber Book 2's pages behind Book 1's so
// that a page reference printed inside either book stops matching the page it is on.
//
// The omissions header carries every omission from the run, marked by which book reported it,
// because a zip has nowhere else to put them.
func (h *Handlers) BookSetDownload(w http.ResponseWriter, r *http.Request) {
	childID := chi.URLParam(r, "childID")
	s, ok := h.loadBookProfile(w, r, childID)
	if !ok {
		return
	}
	resp, set, ok := h.renderSet(w, r, s)
	if !ok {
		return
	}
	h.writeBookZip(w, r, childID, resp, set)
}

// writeBookZip prints both books and serves them as one archive named for the child.
//
// Shared by the stored-profile route and the inline-generate route: the two differ only in
// where the profile came from, and a second copy of the printing and archiving would be a
// second place for the error mapping to drift.
func (h *Handlers) writeBookZip(w http.ResponseWriter, r *http.Request, name string, resp bookSetResponse, set book.Set) {

	// One browser for both books. Launching Chromium is most of the cost of a print, and
	// paying it twice overran the request budget on a small instance while passing every
	// local test, where startup is a fraction of a second.
	pdfs, err := book.PrintPDFAll(r.Context(), []book.PrintJob{
		{Name: "book1", HTML: []byte(resp.Book1), Metadata: set.Book1.Metadata},
		{Name: "book2", HTML: []byte(resp.Book2), Metadata: set.Book2.Metadata},
	})
	if err != nil {
		// The same split the single-book download makes: a missing browser is an install
		// problem an operator cannot fix by retrying, a failed print may be about this
		// document. PrintPDFAll names the book that failed, since only one of the two may
		// be at fault.
		if errors.Is(err, book.ErrChromiumUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "pdf renderer unavailable: "+err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "pdf render failed for "+err.Error())
		return
	}

	// Built in memory and written whole, so a print failure on the second book cannot leave
	// a half-written archive already streamed to the operator with a 200 on it.
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for i, which := range []string{"book1", "book2"} {
		f, err := zw.Create(fmt.Sprintf("%s-%s.pdf", name, which))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "zip create failed: "+err.Error())
			return
		}
		if _, err := f.Write(pdfs[i]); err != nil {
			writeError(w, http.StatusInternalServerError, "zip write failed: "+err.Error())
			return
		}
	}
	if err := zw.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "zip close failed: "+err.Error())
		return
	}

	all := make([]string, 0,
		len(resp.ProfileOmissions)+len(resp.Book1Omissions)+len(resp.Book2Omissions))
	all = append(all, resp.ProfileOmissions...)
	for _, o := range resp.Book1Omissions {
		all = append(all, "book1: "+o)
	}
	for _, o := range resp.Book2Omissions {
		all = append(all, "book2: "+o)
	}

	w.Header().Set(bookOmissionHeader, joinOmissions(all))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=%q", name+"-books.zip"))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(archive.Bytes())
}
