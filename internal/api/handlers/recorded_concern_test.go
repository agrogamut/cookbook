package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/portal"
	"github.com/madamgy/recipie/internal/profile"
)

func testStaffMiddleware(t *testing.T, pool *pgxpool.Pool) func(http.Handler) http.Handler {
	_, middleware := testStaffSession(t, pool, "admin")
	return middleware
}

func testStaffSession(t *testing.T, pool *pgxpool.Pool, role string) (string, func(http.Handler) http.Handler) {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(b)
	digest := sha256.Sum256([]byte(token))
	var id string
	ctx := context.Background()
	if err := pool.QueryRow(ctx, `INSERT INTO app_private.staff_account(id,name,email,role) VALUES(gen_random_uuid(),'Synthetic hold test',$1,$2) RETURNING id`, token+"@example.invalid", role).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM app_private.staff_account WHERE id=$1`, id); err != nil {
			t.Error(err)
		}
	})
	if _, err := pool.Exec(ctx, `INSERT INTO app_private.staff_session(token_hash,staff_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, hex.EncodeToString(digest[:]), id); err != nil {
		t.Fatal(err)
	}
	security := portal.New(pool, portal.Options{})
	return id, func(next http.Handler) http.Handler {
		authenticated := security.RequireStaff(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
			authenticated.ServeHTTP(w, r)
		})
	}
}

func TestRegistrationReleaseChecksSavedConcernAndAssignedDoctor(t *testing.T) {
	pool := testPool(t)
	assignedID, assigned := testStaffSession(t, pool, "doctor")
	_, unassigned := testStaffSession(t, pool, "doctor")
	h := New(pool, aidraft.Disabled)
	ctx := context.Background()
	onset := time.Now().UTC().AddDate(0, 0, -8)
	expiry := 7
	s := profile.Stored{ChildID: "SYN-REG-HOLD", DisplayName: "Synthetic Registered Child", DateOfBirth: time.Date(2023, 11, 15, 0, 0, 0, 0, time.UTC), Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}}
	cleanupChild(t, h, s.ChildID)
	if err := profile.Save(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	var registrationID string
	if err := pool.QueryRow(ctx, `INSERT INTO app_private.consultation_registration(token_hash,guardian_name,child_name,date_of_birth,phone,child_id,assigned_doctor_id) VALUES($1,'Synthetic Guardian',$2,$3,'+919999990017',$4,$5) RETURNING id`, assignedID, s.DisplayName, s.DateOfBirth, s.ChildID, assignedID).Scan(&registrationID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM app_private.consultation_registration WHERE id=$1`, registrationID); err != nil {
			t.Error(err)
		}
	})
	renders := 0
	h.finalize = bindingFinalizer
	h.reader = func(ctx context.Context, req bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		renders++
		if options.Book1.RecipeHold == nil || options.Book2.RecipeHold == nil || len(options.Book2.MealSections) != 0 {
			t.Fatal("registration omitted saved concern")
		}
		for _, m := range req.Modules {
			if len(m.Entries) > 0 {
				t.Fatal("held registration retained entries")
			}
		}
		return bindingReader(ctx, req, options)
	}
	body := fmt.Sprintf(`{"child_id":%q,"display_name":%q,"date_of_birth":%q,"conditions":[]}`, s.ChildID, s.DisplayName, s.DateOfBirth.Format(dateLayout))
	for _, tc := range []struct {
		name   string
		auth   func(http.Handler) http.Handler
		status int
	}{{"unassigned", unassigned, 404}, {"assigned", assigned, 201}} {
		r := chi.NewRouter()
		r.Use(tc.auth)
		r.Post("/api/registrations/{registrationID}/book-releases", h.GenerateBookReleases)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/registrations/"+registrationID+"/book-releases", strings.NewReader(body)))
		if w.Code != tc.status {
			t.Fatalf("%s %d %s", tc.name, w.Code, w.Body.String())
		}
		if tc.status == 404 {
			if renders != 0 || strings.Contains(w.Body.String(), s.DisplayName) || strings.Contains(w.Body.String(), "generation_audit") {
				t.Fatal("unassigned request exposed output")
			}
			continue
		}
		var got printedSetResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Audit == nil || got.Audit.InputMode != "registration_linked" || !got.Audit.SavedRecordedConcern || got.Audit.RequestRecordedConcern || got.Audit.ActiveConcern {
			t.Fatal("saved raw history audit mismatch")
		}
		if got.Audit.AuthorizedChildID != s.ChildID || got.Audit.RegistrationID != registrationID {
			t.Fatal("wrong linked authority")
		}
		if got.Audit.Books[0].PDFSHA256 != bytesSHA256(got.Book1PDF.PDF) || got.Audit.Books[1].PDFSHA256 != bytesSHA256(got.Book2PDF.PDF) {
			t.Fatal("returned bytes not audited")
		}
	}
	var releases int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_private.book_release WHERE registration_id=$1 AND status='pending_admin'`, registrationID).Scan(&releases); err != nil || releases != 2 {
		t.Fatalf("pending releases=%d %v", releases, err)
	}
	stored, err := profile.Load(ctx, pool, s.ChildID)
	if err != nil || len(stored.Conditions) != 1 || stored.Conditions[0].FlagValue != "Yes" {
		t.Fatal("saved concern changed")
	}
}

func TestLinkedHistoryRequiresAuthorizedRecord(t *testing.T) {
	h := New(nil, aidraft.Disabled)
	for _, path := range []string{"search", "book"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"child_id":"SYN-PRIVATE","age_months":36}`))
		if path == "search" {
			h.Search(w, r)
		} else {
			h.renderSetWithPhotos(w, r, profile.Stored{ChildID: "SYN-PRIVATE"}, nil, nil, nil)
		}
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestLinkedHistorySurvivesSearchAndBookRequestOmissions(t *testing.T) {
	r, h := booksRouter(t)
	r.Post("/api/search", h.Search)
	r.Get("/api/profiles/{childID}/engine-input", h.GetProfileEngineInput)
	r.Post("/api/books/generate", h.BookGenerate)
	ctx := context.Background()
	onset := time.Now().UTC().AddDate(0, 0, -8)
	expiry := 7
	s := profile.Stored{ChildID: "SYN-HOLD-ROUTE", DisplayName: "Synthetic Hold Child", DateOfBirth: time.Now().UTC().AddDate(-3, 0, 0), CreatedBy: "synthetic-test", Conditions: []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes", Class: "acute", OnsetDate: &onset, ExpiresAfterDays: &expiry}}}
	cleanupChild(t, h, s.ChildID)
	if err := profile.Save(ctx, h.pool, s); err != nil {
		t.Fatal(err)
	}
	get := httptest.NewRecorder()
	r.ServeHTTP(get, httptest.NewRequest("GET", "/api/profiles/"+s.ChildID+"/engine-input", nil))
	if get.Code != 200 {
		t.Fatal(get.Body.String())
	}
	var loaded struct {
		Profile models.ChildProfile `json:"profile"`
		Dropped []string            `json:"dropped"`
	}
	if err := json.Unmarshal(get.Body.Bytes(), &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.Profile.ChildID != s.ChildID || loaded.Profile.ClinicalFlags[models.SwallowingConcernField] != "" {
		t.Fatal("identity lost or expired concern made active")
	}
	if len(loaded.Dropped) != 1 || !strings.Contains(loaded.Dropped[0], "recipe review hold and recorded-concern source guidance are unaffected by this expiry") || strings.Contains(loaded.Dropped[0], "or feeding notes") {
		t.Fatalf("stored engine input misreported the retained concern: %v", loaded.Dropped)
	}
	for _, linked := range []bool{true, false} {
		cp := loaded.Profile
		if !linked {
			cp.ChildID = ""
		}
		body, _ := json.Marshal(cp)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/search", strings.NewReader(string(body))))
		if w.Code != 200 {
			t.Fatalf("search %d %s", w.Code, w.Body.String())
		}
		var got models.EngineResult
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if linked && (got.RecipeHold == nil || len(got.Recipes) != 0) {
			t.Fatal("linked search released recipes")
		}
		if !linked && (got.RecipeHold != nil || len(got.Recipes) == 0) {
			t.Fatal("general positive control did not select recipes")
		}
	}
	count := 0
	h.finalize = bindingFinalizer
	h.reader = func(ctx context.Context, req bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
		count++
		if options.Book1.RecipeHold == nil || options.Book2.RecipeHold == nil || len(options.Book2.MealSections) != 0 {
			t.Fatal("linked book dropped raw history")
		}
		for _, module := range req.Modules {
			if len(module.Entries) > 0 {
				t.Fatal("held request has recipe entries")
			}
		}
		return bindingReader(ctx, req, options)
	}
	for _, request := range []struct{ method, path, body, mode string }{
		{"GET", "/api/books/" + s.ChildID + "/preview", "", "stored_profile"},
		{"POST", "/api/books/" + s.ChildID + "/preview", `{"clinical_marker":""}`, "stored_profile"},
		{"POST", "/api/books/generate", fmt.Sprintf(`{"child_id":%q,"date_of_birth":%q,"conditions":[]}`, s.ChildID, s.DateOfBirth.Format(dateLayout)), "child_linked_inline"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(request.method, request.path, strings.NewReader(request.body)))
		if w.Code != 200 {
			t.Fatalf("%s %d: %s", request.path, w.Code, w.Body.String())
		}
		var result bookSetResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		a := result.Audit
		if a == nil || a.InputMode != request.mode || a.RequestRecordedConcern || !a.NormalizedRecordedConcern || !a.SavedRecordedConcern || a.ActiveConcern || a.RecipeHold == nil {
			t.Fatalf("%s %s: incorrect concern provenance", request.method, request.path)
		}
		if a.RequestProfileSupplied != (request.mode == "child_linked_inline") || a.RequestBody.SHA256 != bytesSHA256([]byte(request.body)) {
			t.Fatal("profile input and options body conflated")
		}
	}
	if count != 6 {
		t.Fatalf("renders=%d", count)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/api/search", strings.NewReader(`{"child_id":"SYN-MISSING","age_months":36}`)))
	if w.Code != 404 {
		t.Fatalf("missing linked record fell back: %d", w.Code)
	}
	stored, err := profile.Load(ctx, h.pool, s.ChildID)
	if err != nil || len(stored.Conditions) != 1 || stored.Conditions[0].FlagValue != "Yes" {
		t.Fatal("generation changed saved history")
	}
}
