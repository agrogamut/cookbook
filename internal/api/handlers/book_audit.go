package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

type bookRequestDigestKey struct{}
type bookInputKey struct{}
type bookInputProvenance struct {
	Mode            string
	ProfileSupplied bool
	RecordedConcern bool
}

func recordInlineBookInput(r *http.Request, s profile.Stored) {
	mode := "free_inline"
	if s.ChildID != "" {
		mode = "child_linked_inline"
	}
	s.LinkedSwallowingConcern = false
	recordBookInput(r, bookInputProvenance{Mode: mode, ProfileSupplied: true, RecordedConcern: s.HasRecordedSwallowingConcern()})
}

func recordBookInput(r *http.Request, input bookInputProvenance) {
	*r = *r.WithContext(context.WithValue(r.Context(), bookInputKey{}, input))
}

type bookRequestDigest struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

func decodeBookBody(w http.ResponseWriter, r *http.Request, limit int64, out any) error {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return err
	}
	*r = *r.WithContext(context.WithValue(r.Context(), bookRequestDigestKey{}, bookRequestDigest{SHA256: bytesSHA256(b), Bytes: len(b)}))
	return nil
}

func bytesSHA256(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func snapshotSHA256(s profile.Stored) (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return bytesSHA256(b), nil
}

type bookGenerationAudit struct {
	PlannerSelection          *book.PlannerSelectionAudit      `json:"planner_selection,omitempty"`
	SleepSource               *book.SleepSourceAudit           `json:"sleep_source"`
	ObservationSource         *book.ObservationSourceAudit     `json:"observation_source"`
	SafetySource              *book.SafetySourceAudit          `json:"safety_source"`
	ToiletSelection           *book.ToiletSelectionAudit       `json:"toilet_selection"`
	FoodRefusalSelection      *book.FoodRefusalSelectionAudit  `json:"food_refusal_selection"`
	FeedingFormsSource        *book.FeedingFormsSourceAudit    `json:"feeding_forms_source"`
	PairedReferences          *book.PairedReferenceExpectation `json:"paired_reference_expectation"`
	Book1SourceContract       string                           `json:"book1_source_contract"`
	Schema                    string                           `json:"schema"`
	GenerationID              string                           `json:"generation_id"`
	Route                     string                           `json:"route"`
	InputMode                 string                           `json:"input_mode"`
	RequestBody               bookRequestDigest                `json:"request_body"`
	ProfileSerialization      string                           `json:"profile_serialization"`
	ProfileSHA256             string                           `json:"profile_sha256"`
	SavedProfileSHA256        string                           `json:"saved_profile_sha256,omitempty"`
	AuthorizedChildID         string                           `json:"authorized_child_id,omitempty"`
	RegistrationID            string                           `json:"registration_id,omitempty"`
	AsOf                      time.Time                        `json:"as_of"`
	AgeMonths                 int                              `json:"age_months"`
	RequestProfileSupplied    bool                             `json:"request_profile_supplied"`
	RequestRecordedConcern    bool                             `json:"request_recorded_concern"`
	NormalizedRecordedConcern bool                             `json:"normalized_recorded_concern"`
	SavedRecordedConcern      bool                             `json:"saved_recorded_concern"`
	ActiveConcern             bool                             `json:"active_concern"`
	RecipeHold                *models.RecipeHold               `json:"recipe_hold,omitempty"`
	PlanContract              string                           `json:"plan_contract"`
	SelectionRuns             []book.SelectionRun              `json:"selection_runs"`
	FallbackState             string                           `json:"fallback_state"`
	FallbackAttempts          []book.FallbackAttempt           `json:"fallback_attempts"`
	SelectedRecipes           []selectedRecipeAudit            `json:"selected_recipes"`
	Books                     [2]bookOutputAudit               `json:"books"`
}

func pairedReferenceAudit(expected *book.PairedReferenceExpectation, prepared [2]*bookdocx.ReaderDocument, set book.Set) (*book.PairedReferenceExpectation, error) {
	if expected == nil {
		return nil, fmt.Errorf("paired recipe reference expectation is unavailable")
	}
	held := set.Book1.RecipeHold != nil || set.Book2.RecipeHold != nil
	switch expected.State {
	case "held":
		if !held || expected.Reason == "" || len(expected.References) != 0 {
			return nil, fmt.Errorf("paired recipe reference hold is inconsistent")
		}
	case "none_selected":
		if held || expected.Reason == "" || len(expected.References) != 0 {
			return nil, fmt.Errorf("paired recipe reference outcome is inconsistent")
		}
	case "available":
		if held || len(expected.References) == 0 {
			return nil, fmt.Errorf("paired recipe reference outcome is inconsistent")
		}
	default:
		return nil, fmt.Errorf("paired recipe reference outcome is unavailable: %s", expected.Reason)
	}
	for i, document := range prepared {
		language := set.Book1.Metadata.Language
		if i == 1 {
			language = set.Book2.Metadata.Language
		}
		if document == nil {
			return nil, fmt.Errorf("book%d prepared paired reference observation is unavailable", i+1)
		}
		if language == "" || document.Book != i+1 || document.Language != language {
			return nil, fmt.Errorf("book%d prepared paired reference identity is inconsistent", i+1)
		}
		if !slices.Equal(document.RecipeReferences, expected.References) {
			return nil, fmt.Errorf("prepared paired recipe references do not match the generation snapshot")
		}
	}
	out := *expected
	out.References = append([]bookdocx.RecipeReference(nil), expected.References...)
	return &out, nil
}

type selectedRecipeAudit struct {
	MealCategoryID    string               `json:"meal_category_id"`
	RecipeID          string               `json:"recipe_id"`
	Source            string               `json:"source"`
	SourceCandidateID string               `json:"source_candidate_id,omitempty"`
	SourceRevision    *casesource.Citation `json:"source_revision,omitempty"`
}
type bookOutputAudit struct {
	Navigation         *book.NavigationAudit       `json:"navigation,omitempty"`
	PDFSHA256          string                      `json:"pdf_sha256"`
	PDFBytes           int                         `json:"pdf_bytes"`
	ExpectedBook       int                         `json:"expected_book,omitempty"`
	ExpectedLanguage   string                      `json:"expected_language,omitempty"`
	DOCXAvailability   book.ReaderDOCXAvailability `json:"docx_availability,omitempty"`
	SourceDOCXSHA256   string                      `json:"source_docx_sha256,omitempty"`
	SourceDOCXBytes    int                         `json:"source_docx_bytes,omitempty"`
	RenderedDOCXSHA256 string                      `json:"rendered_docx_sha256,omitempty"`
	RenderedDOCXBytes  int                         `json:"rendered_docx_bytes,omitempty"`
	TemplateSHA256     string                      `json:"template_sha256"`
	LayoutVersion      string                      `json:"layout_version"`
	Modules            []moduleAudit               `json:"modules"`
	BindingModules     []moduleAudit               `json:"binding_modules"`
	BindingEntries     []entryAudit                `json:"binding_entries"`
	PreparedState      string                      `json:"prepared_state"`
	RenderedEntries    []entryAudit                `json:"rendered_entries"`
	RecipeReferences   []bookdocx.RecipeReference  `json:"recipe_references"`
	Pictures           []pictureAudit              `json:"pictures"`
}
type moduleAudit struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}
type entryAudit struct {
	ModuleID  string `json:"module_id"`
	RecordID  string `json:"record_id"`
	SourceKey string `json:"source_key,omitempty"`
	Position  int    `json:"position"`
}

type pictureAudit struct {
	ModuleID    string `json:"module_id"`
	Source      string `json:"source"`
	SHA256      string `json:"sha256"`
	MIMEType    string `json:"mime_type"`
	WidthTwips  int    `json:"width_twips"`
	HeightTwips int    `json:"height_twips"`
}

func generationAudit(r *http.Request, s, history profile.Stored, set book.Set, n book.NativeSet, resp bookSetResponse) (bookGenerationAudit, error) {
	var out bookGenerationAudit
	out.Schema = "book-generation-audit/v1"
	out.Book1SourceContract = "book1-fixed-source-v1"
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return out, fmt.Errorf("generation identity: %w", err)
	}
	out.GenerationID = hex.EncodeToString(id)
	out.Route = r.URL.Path
	out.RequestBody, _ = r.Context().Value(bookRequestDigestKey{}).(bookRequestDigest)
	if out.RequestBody.SHA256 == "" {
		out.RequestBody.SHA256 = bytesSHA256(nil)
	}
	input, ok := r.Context().Value(bookInputKey{}).(bookInputProvenance)
	if !ok {
		return out, fmt.Errorf("book input provenance was not recorded")
	}
	out.InputMode = input.Mode
	out.RequestProfileSupplied = input.ProfileSupplied
	out.RequestRecordedConcern = input.RecordedConcern
	out.RegistrationID = chi.URLParam(r, "registrationID")
	if s.ChildID != "" {
		out.AuthorizedChildID = history.ChildID
		if out.RegistrationID != "" {
			out.InputMode = "registration_linked"
		}
		var err error
		out.SavedProfileSHA256, err = snapshotSHA256(history)
		if err != nil {
			return out, err
		}
	}
	out.ProfileSerialization = "encoding/json(profile.Stored)/v1; struct fields in declaration order; map keys sorted; uploads and generation options excluded, covered by request_body"
	var err error
	out.ProfileSHA256, err = snapshotSHA256(s)
	if err != nil {
		return out, err
	}
	out.PairedReferences, err = pairedReferenceAudit(resp.pairedReferences, resp.prepared, set)
	if err != nil {
		return bookGenerationAudit{}, err
	}
	if resp.raw[0] == nil || len(resp.raw[0].DOCX) != 0 {
		return bookGenerationAudit{}, fmt.Errorf("fixed guidance raw observation is unavailable or contains document bytes")
	}
	readerOptions := book.ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: set.Book1.Metadata.Language, ExpectedChildID: &s.ChildID, PairedReferences: resp.pairedReferences}
	if err := book.ValidatePreparedFixedGuidanceFromRaw(*resp.raw[0], *resp.prepared[0], readerOptions); err != nil {
		return bookGenerationAudit{}, fmt.Errorf("fixed guidance audit: %w", err)
	}
	observation, err := book.PreparedObservationSourceFromRaw(*resp.raw[0], *resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, fmt.Errorf("observation source audit: %w", err)
	}
	out.ObservationSource = &observation
	out.SleepSource, err = preparedSleepAudit(resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, err
	}
	safety, err := book.PreparedSafetySource(*resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, fmt.Errorf("safety source audit: %w", err)
	}
	out.SafetySource = &safety
	toilet, err := book.PreparedToiletSelection(*resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, fmt.Errorf("toilet source audit: %w", err)
	}
	out.ToiletSelection = &toilet
	refusal, err := book.PreparedFoodRefusalSelection(*resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, fmt.Errorf("food refusal audit: %w", err)
	}
	out.FoodRefusalSelection = &refusal
	feeding, err := book.PreparedFeedingFormsSource(*resp.prepared[0], readerOptions)
	if err != nil {
		return bookGenerationAudit{}, fmt.Errorf("feeding source audit: %w", err)
	}
	out.FeedingFormsSource = &feeding
	if resp.prepared[0] != nil {
		planner, err := book.PreparedPlannerSelection(*resp.prepared[0], readerOptions)
		if err != nil {
			return out, err
		}
		out.PlannerSelection = &planner
	} else if len(set.Book1.PlannerRows) > 0 {
		return out, fmt.Errorf("selected planner rows have no observed prepared document")
	}
	out.AsOf = set.AsOf
	out.AgeMonths = set.Book1.Child.AgeMonths
	out.NormalizedRecordedConcern = s.HasRecordedSwallowingConcern()
	out.SavedRecordedConcern = history.HasRecordedSwallowingConcern()
	cp, _, err := s.ToChildProfile(set.AsOf)
	if err != nil {
		return out, err
	}
	out.ActiveConcern = models.IsSwallowingConcern(models.SwallowingConcernField, cp.ClinicalFlags[models.SwallowingConcernField])
	out.RecipeHold = set.Book2.RecipeHold
	out.PlanContract = "unsupported: no structured prescribed plan, route or prescribed texture record"
	out.SelectionRuns = append([]book.SelectionRun{}, set.Book2.SelectionRuns...)
	out.FallbackAttempts = append([]book.FallbackAttempt{}, set.Book2.FallbackAttempts...)
	out.FallbackState = "no_fallback_attempt"
	if len(out.FallbackAttempts) > 0 {
		out.FallbackState = "attempts_recorded"
	}
	if out.RecipeHold != nil {
		out.FallbackState = "not_run_due_to_hold"
	}
	out.SelectedRecipes = []selectedRecipeAudit{}
	for _, meal := range set.Book2.MealSections {
		for _, card := range meal.Recipes {
			out.SelectedRecipes = append(out.SelectedRecipes, selectedRecipeAudit{MealCategoryID: meal.MealCategoryID, RecipeID: card.RecipeID, Source: card.Source, SourceCandidateID: card.SourceCandidateID, SourceRevision: card.SourceRevision})
		}
	}
	for bi, req := range n.Books {
		if len(resp.pdfs[bi]) == 0 {
			return out, fmt.Errorf("book%d has no returned PDF bytes", bi+1)
		}
		b := bookOutputAudit{PDFSHA256: bytesSHA256(resp.pdfs[bi]), PDFBytes: len(resp.pdfs[bi]), Modules: []moduleAudit{}, BindingModules: []moduleAudit{}, BindingEntries: []entryAudit{}, PreparedState: "not_observed", RenderedEntries: []entryAudit{}, RecipeReferences: []bookdocx.RecipeReference{}, Pictures: []pictureAudit{}}
		if nav := resp.navigation[bi]; nav != nil {
			if err := book.ValidateNavigationAudit(resp.pdfs[bi], nav); err != nil {
				return out, fmt.Errorf("book%d final navigation audit: %w", bi+1, err)
			}
			b.Navigation = nav
		}
		b.ExpectedBook = bi + 1
		b.DOCXAvailability = resp.docxAvailability[bi]
		b.SourceDOCXSHA256, b.SourceDOCXBytes = resp.sourceDOCXSHA256[bi], resp.sourceDOCXBytes[bi]
		if bi == 0 {
			b.ExpectedLanguage = set.Book1.Metadata.Language
		} else {
			b.ExpectedLanguage = set.Book2.Metadata.Language
		}
		if len(resp.docx[bi]) > 0 {
			b.RenderedDOCXSHA256 = bytesSHA256(resp.docx[bi])
			b.RenderedDOCXBytes = len(resp.docx[bi])
		}
		if bi == 0 {
			b.TemplateSHA256 = resp.Book1TemplateSHA256
			b.LayoutVersion = resp.Book1LayoutVersion
		} else {
			b.TemplateSHA256 = resp.Book2TemplateSHA256
			b.LayoutVersion = resp.Book2LayoutVersion
		}
		keys := make([]string, 0, len(req.Modules))
		for key := range req.Modules {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			m := req.Modules[key]
			state := "included"
			if m.Gap != "" {
				state = "source_gap"
			}
			if m.Suppressed {
				state = "suppressed"
			}
			b.BindingModules = append(b.BindingModules, moduleAudit{ID: key, State: state, Reason: m.Gap})
			if !m.Suppressed {
				for position, entry := range m.Entries {
					b.BindingEntries = append(b.BindingEntries, entryAudit{ModuleID: key, RecordID: entry.ID, SourceKey: entry.SourceKey, Position: position})
				}
			}
		}
		if prepared := resp.prepared[bi]; prepared != nil {
			b.PreparedState = "prepared_document_observed"
			b.RecipeReferences = append(b.RecipeReferences, prepared.RecipeReferences...)
			for _, node := range prepared.Nodes {
				m := node.Module
				if m == nil {
					continue
				}
				state := "included"
				if m.Content.Gap != "" {
					state = "source_gap"
				}
				b.Modules = append(b.Modules, moduleAudit{ID: m.Code, State: state, Reason: m.Content.Gap})
				pictures := func(blocks []bookdocx.Block) {
					for _, block := range blocks {
						if image := block.Image; image != nil {
							b.Pictures = append(b.Pictures, pictureAudit{ModuleID: m.Code, Source: block.Source, SHA256: bytesSHA256(image.Data), MIMEType: image.MIMEType, WidthTwips: image.WidthTwips, HeightTwips: image.HeightTwips})
						}
					}
				}
				pictures(m.Content.Blocks)
				for position, entry := range m.Content.Entries {
					b.RenderedEntries = append(b.RenderedEntries, entryAudit{ModuleID: m.Code, RecordID: entry.ID, SourceKey: entry.SourceKey, Position: position})
					pictures(entry.Blocks)
				}
			}
		}
		out.Books[bi] = b
	}
	return out, nil
}
