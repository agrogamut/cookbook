package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestPlannerRequestValidationAndProfileSeparation(t *testing.T) {
	h := New(nil, aidraft.Disabled)
	for _, rows := range []string{`["unknown"]`, `["wf61e882-t81-r5","wf61e882-t81-r5"]`, `["wf61e882-t81-r5","unknown"]`, `"wf61e882-t81-r5"`, `[null]`} {
		for _, path := range []string{"/api/books/generate.printed", "/api/registrations/00000000-0000-0000-0000-000000000000/book-releases", "/api/books/child/preview"} {
			r := httptest.NewRequest("POST", path, strings.NewReader(`{"date_of_birth":"2023-11-01","planner_rows":`+rows+`,"conditions":[{"trigger_field":"Dysphagia_Suspected","flag_value":"Yes"}]}`))
			w := httptest.NewRecorder()
			if strings.Contains(path, "/child/") {
				_, ok := decodeStoredBookOptions(w, r)
				if ok {
					t.Fatal("invalid stored options accepted")
				}
			} else {
				_, _, _, _, _, ok := h.decodeGenerate(w, r)
				if ok {
					t.Fatal("invalid inline options accepted")
				}
			}
			if w.Code != 400 {
				t.Fatalf("status=%d %s", w.Code, w.Body.String())
			}
		}
	}
	for _, selection := range []string{``, `,"planner_rows":[]`, `,"planner_rows":["wf61e882-t82-r2"],"toilet_training_selected":true,"food_refusal_selected":true,"bed_wetting_selected":true,"recovery_selected":true`} {
		raw := `{"date_of_birth":"2023-11-01","clinical_marker":"iron_deficiency"` + selection + `}`
		r := httptest.NewRequest("POST", "/api/books/generate.printed", strings.NewReader(raw))
		w := httptest.NewRecorder()
		s, _, _, _, opts, ok := h.decodeGenerate(w, r)
		if !ok || len(opts) != 6 {
			t.Fatalf("valid options lost: %s", w.Body.String())
		}
		b, _ := json.Marshal(s)
		if strings.Contains(string(b), "planner_rows") || strings.Contains(string(b), "_selected") || strings.Contains(string(b), "clinical_marker") {
			t.Fatal("generation choices became profile facts")
		}
		if got := r.Context().Value(bookRequestDigestKey{}).(bookRequestDigest); got.SHA256 != bytesSHA256([]byte(raw)) {
			t.Fatal("request hash changed")
		}
	}
	w := httptest.NewRecorder()
	opts, ok := decodeStoredBookOptions(w, httptest.NewRequest("GET", "/preview", strings.NewReader(`{"planner_rows":["unknown"]}`)))
	if !ok || len(opts) != 0 {
		t.Fatal("GET inherited body options")
	}
}

func TestPlannerCatalogIsClosedSourceData(t *testing.T) {
	h := New(nil, aidraft.Disabled)
	w := httptest.NewRecorder()
	h.ReferencePlannerRows(w, httptest.NewRequest("GET", "/api/reference/planner-rows", nil))
	var got []book.PlannerTableChoice
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, book.PlannerRowChoices()) {
		t.Fatal("catalog changed")
	}
	count := 0
	for _, table := range got {
		count += len(table.Rows)
	}
	if count != 60 {
		t.Fatal("source choices incomplete")
	}
}

func TestPlannerAuditUsesPreparedRowsAndSeparateProfileDigest(t *testing.T) {
	s := profile.Stored{DateOfBirth: time.Date(2023, 11, 1, 0, 0, 0, 0, time.UTC)}
	baseDigest, _ := snapshotSHA256(s)
	set := book.Set{AsOf: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, PlannerRows: []string{"wf61e882-t81-r5", "wf61e882-t82-r2"}, RecipeHold: (&models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}}
	set.Book2.RecipeHold = set.Book1.RecipeHold
	n, raw, prepared, paired := auditSourceDocuments(t, s, set)
	resp := bookSetResponse{raw: raw, prepared: prepared, pdfs: [2][]byte{[]byte("component-one"), []byte("component-two")}, pairedReferences: paired}
	r := httptest.NewRequest("POST", "/api/books/generate.printed", nil)
	recordInlineBookInput(r, s)
	a, err := generationAudit(r, s, profile.Stored{}, set, n, resp)
	if err != nil {
		t.Fatal(err)
	}
	if a.ProfileSHA256 != baseDigest || a.Book1SourceContract != "book1-fixed-source-v1" || a.Books[0].ExpectedBook != 1 || a.Books[0].ExpectedLanguage != "en" || !reflect.DeepEqual(a.PlannerSelection.Requested, set.Book1.PlannerRows) || !reflect.DeepEqual(a.PlannerSelection.Expected, []string{"wf61e882-t82-r2"}) || !reflect.DeepEqual(a.PlannerSelection.Effective, []string{"wf61e882-t82-r2"}) || !reflect.DeepEqual(a.PlannerSelection.Suppressed, []string{"wf61e882-t81-r5"}) {
		t.Fatalf("audit=%+v", a.PlannerSelection)
	}
	for i, node := range prepared[0].Nodes {
		if node.Module != nil && node.Module.Code == "B1-49" {
			prepared[0].Nodes = append(prepared[0].Nodes[:i], prepared[0].Nodes[i+1:]...)
			break
		}
	}
	if _, err := generationAudit(r, s, profile.Stored{}, set, n, resp); err == nil {
		t.Fatal("unobserved selected rows claimed printed")
	}
}

func TestPlannerGenerationRoutes(t *testing.T) {
	pool := testPool(t)
	actor, auth := testStaffSession(t, pool, "doctor")
	h := New(pool, aidraft.Disabled)
	r := chi.NewRouter()
	r.Use(auth)
	r.Post("/api/books/generate.printed", h.BookGeneratePrinted)
	r.Post("/api/registrations/{registrationID}/book-releases", h.GenerateBookReleases)
	r.Post("/api/books/{childID}/preview", h.BookSetPreview)
	r.Get("/api/books/{childID}/preview", h.BookSetPreview)
	ctx := context.Background()
	var targetName string
	if err := pool.QueryRow(ctx, `SELECT target_name FROM nutrition_target_master WHERE target_code='NT06'`).Scan(&targetName); err != nil || targetName == "" {
		t.Fatalf("marker target source: name=%q error=%v", targetName, err)
	}
	const markerReason = `operator-selected marker "iron_deficiency", in target age band`
	wantPurpose := fmt.Sprintf("Ranked against the %s target (%s) -- the same rubric this child's Book 2 recipes are scored against, so the two books agree on what \"a good recipe for this child\" means.", targetName, markerReason)
	wantFit := fmt.Sprintf("Recipes are ranked against the %s target (%s), the same target the Active Nutrition Target page names.", targetName, markerReason)
	wantOmission := "Per-generation nutrition target: " + markerReason + ". This selection is not saved to the child profile."
	s := profile.Stored{ChildID: "TEST-PLANNER-OPTIONS", DisplayName: "Planner Fixture", DateOfBirth: time.Now().UTC().AddDate(-3, 0, 0), CreatedBy: actor}
	if err := profile.Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	cleanupChild(t, h, s.ChildID)
	var registration string
	if err := pool.QueryRow(ctx, `INSERT INTO app_private.consultation_registration(token_hash,guardian_name,child_name,date_of_birth,phone,child_id,assigned_doctor_id) VALUES($1,'Planner Guardian',$2,$3,'+919999990032',$4,$5) RETURNING id`, actor, s.DisplayName, s.DateOfBirth, s.ChildID, actor).Scan(&registration); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM app_private.consultation_registration WHERE id=$1`, registration); err != nil {
			t.Error(err)
		}
	})
	var seen book.Book1
	var seenBook2 book.Book2
	h.finalize = bindingFinalizer
	h.reader = func(ctx context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		if request.Book == 1 {
			seen = *options.Book1
			seenBook2 = *options.Book2
		}
		return bindingReader(ctx, request, options)
	}
	for _, held := range []bool{false, true} {
		stored := s
		if held {
			onset := time.Now().UTC().AddDate(0, 0, -8)
			expiry := 7
			stored.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}
		}
		if err := profile.Save(ctx, pool, stored); err != nil {
			t.Fatal(err)
		}
		before, err := profile.Load(ctx, pool, s.ChildID)
		if err != nil {
			t.Fatal(err)
		}
		digest, _ := snapshotSHA256(before)
		for _, route := range []string{"free", "registration", "stored"} {
			for _, selected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/held=%t/selected=%t", route, held, selected), func(t *testing.T) {
					body := map[string]any{"clinical_marker": "iron_deficiency"}
					path := "/api/books/" + s.ChildID + "/preview"
					status := 200
					if selected {
						body["planner_rows"] = []string{"wf61e882-t81-r5", "wf61e882-t82-r2"}
						body["toilet_training_selected"] = true
						body["food_refusal_selected"] = true
						body["bed_wetting_selected"] = true
						body["recovery_selected"] = true
					}
					if route != "stored" {
						body["display_name"] = s.DisplayName
						body["date_of_birth"] = s.DateOfBirth.Format(dateLayout)
						body["conditions"] = []any{}
						path = "/api/books/generate.printed"
					}
					if route == "registration" {
						path = "/api/registrations/" + registration + "/book-releases"
						body["child_id"] = s.ChildID
						status = 201
					}
					if route == "free" && held {
						body["conditions"] = []map[string]any{{"trigger_field": models.SwallowingConcernField, "flag_value": "Yes", "class": "acute", "onset_date": time.Now().UTC().AddDate(0, 0, -8).Format(dateLayout), "expires_after_days": 7}}
					}
					raw, _ := json.Marshal(body)
					w := httptest.NewRecorder()
					r.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(raw)))
					if w.Code != status {
						t.Fatalf("status=%d %s", w.Code, w.Body.String())
					}
					var result bookSetResponse
					if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
					a := result.Audit
					if a == nil || a.PlannerSelection == nil {
						t.Fatal("planner audit missing")
					}
					if seen.ToiletTrainingSelected != selected || seen.FoodRefusalSelected != selected || seen.BedWettingSelected != selected || seen.RecoverySelected != selected {
						t.Fatal("explicit contexts not forwarded")
					}
					var targetSections, fitSections int
					for _, section := range seen.Sections {
						switch section.BlockID {
						case "B1-NUTRITION-01":
							targetSections++
							if section.TemplateID != section.BlockID || section.Purpose != wantPurpose {
								t.Fatalf("marker target source changed: %+v", section)
							}
						case "B1-WHYFIT-01":
							fitSections++
							if section.TemplateID != section.BlockID || !slices.Contains(section.Prose, wantFit) {
								t.Fatalf("marker fit source changed: %+v", section)
							}
						}
					}
					wantFitSections := 1
					omissions := result.ProfileOmissions
					if held {
						wantFitSections = 0
						omissions = result.Book1Omissions
						if seenBook2.Child.NutritionTargetReason != "" || seenBook2.RecipeHold == nil {
							t.Fatal("held book acquired a recipe target")
						}
					} else if seenBook2.Child.NutritionTargetReason != markerReason {
						t.Fatalf("Book2 marker forwarding changed: %q", seenBook2.Child.NutritionTargetReason)
					}
					if targetSections != 1 || fitSections != wantFitSections || !slices.Contains(omissions, wantOmission) {
						t.Fatalf("marker source/omission changed: target=%d fit=%d omissions=%q", targetSections, fitSections, omissions)
					}
					want := 0
					if selected {
						want = 2
						if held {
							want = 1
						}
					}
					if len(a.PlannerSelection.Effective) != want || ((a.RecipeHold != nil) != held) {
						t.Fatalf("selection=%+v hold=%+v", a.PlannerSelection, a.RecipeHold)
					}
					if a.RequestBody.SHA256 != bytesSHA256(raw) {
						t.Fatal("request digest changed")
					}
					if held && a.ActiveConcern {
						t.Fatal("expired raw concern became active")
					}
				})
			}
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/api/books/"+s.ChildID+"/preview", nil))
		if w.Code != http.StatusOK {
			t.Fatal(w.Body.String())
		}
		if len(seen.PlannerRows) != 0 || seen.ToiletTrainingSelected || seen.FoodRefusalSelected || seen.BedWettingSelected || seen.RecoverySelected {
			t.Fatal("GET inherited previous options")
		}
		for _, section := range seen.Sections {
			if section.BlockID == "B1-NUTRITION-01" && strings.Contains(section.Purpose, markerReason) {
				t.Fatal("GET inherited previous marker")
			}
		}
		after, err := profile.Load(ctx, pool, s.ChildID)
		if err != nil {
			t.Fatal(err)
		}
		afterDigest, _ := snapshotSHA256(after)
		if digest != afterDigest {
			t.Fatal("generation persisted options or changed history")
		}
	}
}
