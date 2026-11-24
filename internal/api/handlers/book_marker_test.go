package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func TestBookMarkerIsExplicitPerGeneration(t *testing.T) {
	r := generateRouter(t)
	for _, tc := range []struct {
		marker, parentWant, staffWant string
		status                        int
	}{
		{"iron_deficiency", `operator-selected marker "iron deficiency", in target age band`, `operator-selected marker "iron_deficiency", in target age band`, 200},
		{"overweight_5to19", `operator-selected marker "overweight 5to19" was NOT applied`, `operator-selected marker "overweight_5to19" was NOT applied`, 200},
		{"unknown-marker", "unknown clinical marker", "", 400},
		{"", "no applicable clinical marker", "", 200},
	} {
		body, _ := json.Marshal(map[string]any{"date_of_birth": time.Now().UTC().AddDate(-3, 0, 0).Format(dateLayout), "clinical_marker": tc.marker})
		rec := postGenerate(t, r, "/api/books/generate", string(body))
		if rec.Code != tc.status {
			t.Fatalf("%s status %d: %s", tc.marker, rec.Code, rec.Body.String())
		}
		if tc.status != 200 {
			if !strings.Contains(rec.Body.String(), tc.parentWant) {
				t.Fatal(rec.Body.String())
			}
			continue
		}
		var got bookSetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for name, doc := range map[string]string{"Book1": got.Book1, "Book2": got.Book2} {
			text := strings.Join(strings.Fields(pdfText(t, previewPDF(t, doc))), " ")
			if !strings.Contains(text, tc.parentWant) {
				t.Fatalf("%s lost parent target reason %s", name, tc.parentWant)
			}
			if strings.Contains(tc.marker, "_") && strings.Contains(text, tc.marker) {
				t.Fatalf("%s prints internal marker %s", name, tc.marker)
			}
		}
		if tc.staffWant != "" && !strings.Contains(strings.Join(got.ProfileOmissions, "\n"), tc.staffWant) {
			t.Fatalf("staff omissions lost selected marker: %v", got.ProfileOmissions)
		}
	}
}

func TestStoredBookMarkerUsesPostBodyAndDoesNotPersist(t *testing.T) {
	r, h := booksRouter(t)
	ctx := context.Background()
	s := profile.Stored{ChildID: "TEST-MARKER-GENERATION", DateOfBirth: time.Now().UTC().AddDate(-3, 0, 0), CreatedBy: "test"}
	if err := profile.Save(ctx, h.pool, s); err != nil {
		t.Fatal(err)
	}
	cleanupChild(t, h, s.ChildID)
	for _, path := range []string{"/preview", "/book1/preview", "/book2/preview"} {
		for _, tc := range []struct {
			method, body, want string
			status             int
		}{
			{"POST", `{"clinical_marker":"iron_deficiency"}`, "iron deficiency", 200},
			{"POST", `{"clinical_marker":"unknown-marker"}`, "unknown clinical marker", 400},
			{"GET", "", "no applicable clinical marker", 200},
		} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(tc.method, "/api/books/"+s.ChildID+path, strings.NewReader(tc.body)))
			if rec.Code != tc.status {
				t.Fatalf("%s %s: %d %s", tc.method, path, rec.Code, rec.Body.String())
			}
			if tc.status != 200 {
				if !strings.Contains(rec.Body.String(), tc.want) {
					t.Fatal(rec.Body.String())
				}
				continue
			}
			docs := []string{rec.Body.String()}
			staff := rec.Header().Get(bookOmissionHeader)
			if path == "/preview" {
				var got bookSetResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				docs = []string{got.Book1, got.Book2}
				staff = strings.Join(got.ProfileOmissions, "\n")
			}
			for _, doc := range docs {
				text := strings.Join(strings.Fields(pdfText(t, previewPDF(t, doc))), " ")
				if !strings.Contains(text, tc.want) || strings.Contains(text, "iron_deficiency") {
					t.Fatalf("%s %s lost readable target reason %q", tc.method, path, tc.want)
				}
			}
			if tc.method == "POST" && !strings.Contains(staff, `operator-selected marker "iron_deficiency"`) {
				t.Fatalf("%s staff metadata lost raw marker: %s", path, staff)
			}
		}
	}
	got, err := profile.Load(ctx, h.pool, s.ChildID)
	if err != nil {
		t.Fatal(err)
	}
	cp, _, err := got.ToChildProfile(time.Now().UTC())
	if err != nil || cp.ClinicalMarker != "" {
		t.Fatalf("generation changed stored marker: %+v %v", cp, err)
	}
}
