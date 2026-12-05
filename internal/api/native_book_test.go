package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/db"
	"github.com/madamgy/recipie/internal/importer"
)

type nativeReleaseTranslator struct{ aidraft.Drafter }

func (nativeReleaseTranslator) TranslateTexts(_ context.Context, req aidraft.TranslateRequest) (aidraft.TranslatedTexts, error) {
	out := append([]string(nil), req.Texts...)
	for i := range out {
		if len(req.Texts) == 8 && req.Texts[0] == "Supplied prescription annex. Footer page numbers restart within this annex." {
			out[i] = "Localized " + req.TargetLanguage + " annex"
		}
	}
	return aidraft.TranslatedTexts{Texts: out}, nil
}

func nativeReleasePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := nativeReleaseProviderPool(t)
	ctx := context.Background()
	b, err := os.ReadFile("../../data/case-source/3ae4477c943f672c4912ae532c1096dfc7da351d9aea9414bf03e523799797e2.zip")
	if err != nil {
		t.Fatal(err)
	}
	r, err := casesource.Import(ctx, pool, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := casesource.Activate(ctx, pool, r.ArchiveSHA256); err != nil {
		t.Fatal(err)
	}
	return pool
}

func nativeReleaseProviderPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("CASE_SOURCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CASE_SOURCE_TEST_DATABASE_URL requires disposable local PostgreSQL")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		t.Fatal("native release tests require loopback database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("native_release_%d_%d", os.Getpid(), time.Now().UnixNano())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u.Path = "/" + name
	pool, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := importer.Run(ctx, pool, "../../data/provider"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestNativeReleaseJourney(t *testing.T) {
	nativeReleaseJourney(t, nativeReleaseProviderPool(t), 36, false)
}

func TestNativeReleaseRejectsUnresolvedSourceTitle(t *testing.T) {
	nativeReleaseJourney(t, nativeReleasePool(t), 8, true)
}

func nativeReleaseJourney(t *testing.T, pool *pgxpool.Pool, ageMonths int, rejectCodedTitle bool) {
	t.Helper()
	defer book.ShutdownBrowser()
	ctx := context.Background()
	router := NewRouter(pool, nativeReleaseTranslator{aidraft.Disabled})
	adminID := "10000000-0000-4000-8000-000000000001"
	guardianID := "10000000-0000-4000-8000-000000000002"
	otherID := "10000000-0000-4000-8000-000000000003"
	adminToken, familyToken, otherToken := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	hash := func(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO app_private.staff_account(id,name,email,role) VALUES($1,'Synthetic admin','native-admin@example.invalid','admin')`, []any{adminID}},
		{`INSERT INTO app_private.staff_session(token_hash,staff_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, []any{hash(adminToken), adminID}},
		{`INSERT INTO app_private.guardian_account(id,name,email) VALUES($1,'Synthetic family','native-family@example.invalid'),($2,'Other family','native-other@example.invalid')`, []any{guardianID, otherID}},
		{`INSERT INTO app_private.guardian_session(token_hash,guardian_id,expires_at) VALUES($1,$2,now()+interval '1 hour'),($3,$4,now()+interval '1 hour')`, []any{hash(familyToken), guardianID, hash(otherToken), otherID}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	request := func(t *testing.T, method, path string, body any, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Madamgy-Request", "1")
		if token == adminToken {
			r.Header.Set("Authorization", "Bearer "+token)
		} else if token != "" {
			r.AddCookie(&http.Cookie{Name: "madamgy_guardian", Value: token})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %.500s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	dob := time.Now().UTC().AddDate(0, -ageMonths, 0).Format("2006-01-02")
	w := request(t, "POST", "/api/family/registrations", map[string]string{"child_name": "Synthetic native child", "date_of_birth": dob, "phone": "+919000000013"}, familyToken, 201)
	var registration map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &registration); err != nil {
		t.Fatal(err)
	}
	reg := registration["id"]
	if rejectCodedTitle {
		body := map[string]string{"child_id": reg, "display_name": "Synthetic native child", "date_of_birth": dob, "language_id": "en"}
		w := request(t, "POST", "/api/registrations/"+reg+"/book-releases", body, adminToken, 500)
		if !strings.Contains(w.Body.String(), "MG-R-00186/title") || !strings.Contains(w.Body.String(), `unresolved code \"#186\"`) {
			t.Fatalf("expected exact unresolved source title rejection: %s", w.Body.String())
		}
		var response map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"book1_print", "book2_print", "generation_audit"} {
			if _, present := response[key]; present {
				t.Fatalf("blocked source returned %s", key)
			}
		}
		w = request(t, "GET", "/api/book-releases?registration_id="+reg, nil, adminToken, 200)
		var releases []json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &releases); err != nil || len(releases) != 0 {
			t.Fatalf("blocked source saved releases: %s (%v)", w.Body.String(), err)
		}
		return
	}
	for _, fixture := range []struct {
		name, language string
		uploads        bool
		rejectPair     bool
	}{
		{"en/uploads=false", "en", false, false},
		{"en/uploads=true", "en", true, false},
		{"en/rejected-pair", "en", false, true},
		{"bn/uploads=true", "bn", true, false},
		{"hi/uploads=true", "hi", true, false},
	} {
		lang := fixture.language
		t.Run(fixture.name, func(t *testing.T) {
			body := map[string]string{"child_id": reg, "display_name": "Synthetic native child", "date_of_birth": dob, "language_id": lang}
			if fixture.uploads {
				body["photo_data_uri"] = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAFklEQVR4nGOUC+hhYGBgYmBgYGBgAAALdAD+3y8XygAAAABJRU5ErkJggg=="
				body["parents_photo_data_uri"] = body["photo_data_uri"]
				body["prescription_photo_data_uri"] = body["photo_data_uri"]
				body["prescription_photo_caption"] = "Synthetic prescription upload"
			}
			if lang != "en" {
				before := request(t, "GET", "/api/book-releases?registration_id="+reg, nil, adminToken, http.StatusOK).Body.Bytes()
				var generationsBefore int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_private.book_generation WHERE registration_id=$1`, reg).Scan(&generationsBefore); err != nil {
					t.Fatal(err)
				}
				out := request(t, "POST", "/api/registrations/"+reg+"/book-releases", body, adminToken, http.StatusInternalServerError)
				var response map[string]json.RawMessage
				if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				var message string
				if err := json.Unmarshal(response["error"], &message); err != nil {
					t.Fatal(err)
				}
				want := fmt.Sprintf("Book 1 oral care forms source is unavailable in %q: no verified translation is available", lang)
				if message != want {
					t.Fatalf("source refusal = %q, want %q", message, want)
				}
				for _, key := range []string{"book1_print", "book2_print", "book1_html", "book2_html", "generation_audit"} {
					if _, present := response[key]; present {
						t.Fatalf("unavailable source returned %s", key)
					}
				}
				if len(response) != 1 {
					t.Fatal("source refusal returned fields other than its error")
				}
				after := request(t, "GET", "/api/book-releases?registration_id="+reg, nil, adminToken, http.StatusOK).Body.Bytes()
				if !bytes.Equal(before, after) {
					t.Fatal("unavailable source changed stored releases")
				}
				var generationsAfter int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_private.book_generation WHERE registration_id=$1`, reg).Scan(&generationsAfter); err != nil {
					t.Fatal(err)
				}
				if generationsAfter != generationsBefore {
					t.Fatal("unavailable source created a book generation")
				}
				t.Logf("UNAVAILABLE_SOURCE_REJECTED language=%s documents=0 releases_unchanged=true", lang)
				return
			}
			w := request(t, "POST", "/api/registrations/"+reg+"/book-releases", body, adminToken, 201)
			var generated struct {
				Book1LayoutVersion string `json:"book1_layout_version"`
				Book2LayoutVersion string `json:"book2_layout_version"`
				Audit              struct {
					AgeMonths       int `json:"age_months"`
					SelectedRecipes []struct {
						RecipeID string `json:"recipe_id"`
						Source   string `json:"source"`
					} `json:"selected_recipes"`
				} `json:"generation_audit"`
				Book1 struct {
					PDF []byte `json:"pdf"`
				} `json:"book1_print"`
				Book2 struct {
					PDF []byte `json:"pdf"`
				} `json:"book2_print"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &generated); err != nil {
				t.Fatal(err)
			}
			if generated.Book1LayoutVersion != book.ReaderLayoutVersion || generated.Book2LayoutVersion != book.ReaderLayoutVersion {
				t.Fatal("release response lost reader layout provenance")
			}
			if generated.Audit.AgeMonths != ageMonths || len(generated.Audit.SelectedRecipes) == 0 {
				t.Fatal("positive release fixture lost its age or selected recipes")
			}
			for _, recipe := range generated.Audit.SelectedRecipes {
				if recipe.Source != "provider" || recipe.RecipeID == "" {
					t.Fatal("positive release fixture used a different source corpus")
				}
			}
			if root := os.Getenv("BOOK_NATIVE_RELEASE_EVIDENCE"); root != "" {
				dir := filepath.Join(root, strings.ReplaceAll(t.Name(), "/", "-"))
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				for name, pdf := range map[string][]byte{"book1": generated.Book1.PDF, "book2": generated.Book2.PDF} {
					path := filepath.Join(dir, name+".pdf")
					if err := os.WriteFile(path, pdf, 0600); err != nil {
						t.Fatal(err)
					}
					t.Logf("NATIVE_RELEASE_PDF book=%s path=%s sha256=%x", name, path, sha256.Sum256(pdf))
				}
			}
			for name, pdf := range map[string][]byte{"book1": generated.Book1.PDF, "book2": generated.Book2.PDF} {
				path := filepath.Join(t.TempDir(), name+".pdf")
				if err := os.WriteFile(path, pdf, 0600); err != nil {
					t.Fatal(err)
				}
				output, err := exec.Command("qpdf", "--check", path).CombinedOutput()
				if err != nil || strings.Contains(strings.ToLower(string(output)), "warning") {
					t.Fatalf("final %s/%s PDF structure: %v: %s", lang, name, err, output)
				}
				assertNativeSignoffPagePairs(t, path)
				if name == "book2" {
					text, err := exec.Command("pdftotext", "-raw", path, "-").Output()
					if err != nil {
						t.Fatal(err)
					}
					tails := 0
					for _, page := range strings.Split(string(text), "\f") {
						compact := strings.Join(strings.Fields(page), "")
						if strings.Contains(compact, "contentsPartSectionPurposePage") && strings.Contains(compact, "Recipeandallergenindexes;Author;Pediatrician;Dietician;Editor&co-author") {
							tails++
							if !strings.Contains(strings.Join(strings.Fields(page), " "), "contents Part Section Purpose Page") {
								t.Fatal("Book 2 contents column heading wraps within a word")
							}
							if !strings.Contains(compact, "Recipeandbeveragedetails") {
								t.Fatal("final Book 2 contents row separated from its preceding source row")
							}
						}
					}
					if tails != 1 {
						t.Fatalf("final Book 2 contents row count=%d, want 1", tails)
					}
				}
			}
			if fixture.uploads {
				path := filepath.Join(t.TempDir(), "localized-annex.pdf")
				if err := os.WriteFile(path, generated.Book1.PDF, 0600); err != nil {
					t.Fatal(err)
				}
				text, err := exec.Command("pdftotext", "-raw", path, "-").CombinedOutput()
				if err != nil {
					t.Fatalf("extract annex: %v: %s", err, text)
				}
				contentsRows := 0
				for _, page := range strings.Split(string(text), "\f") {
					compact := strings.Join(strings.Fields(page), "")
					if strings.Contains(compact, "contentsPartSectionPurposePage") && strings.Contains(compact, "Thedoctor'sownprescription,attachedasprovided.") {
						contentsRows++
						if !strings.Contains(strings.Join(strings.Fields(page), " "), "contents Part Section Purpose Page") {
							t.Fatal("Book 1 contents column heading wraps within a word")
						}
						if !strings.Contains(compact, "Recordsfollow-upandFAQ") {
							t.Fatal("prescription contents row separated from the final source contents row")
						}
					}
				}
				if contentsRows != 1 {
					t.Fatalf("prescription contents row count=%d, want 1", contentsRows)
				}
				label := "Supplied prescription annex."
				if lang != "en" {
					label = "Localized " + map[string]string{"bn": "Bengali", "hi": "Hindi"}[lang] + " annex"
				}
				if !strings.Contains(string(text), label) {
					t.Fatal("configured translator did not reach prescription annex")
				}
			}
			var releases []struct{ ID, Book, Status string }
			w = request(t, "GET", "/api/book-releases?registration_id="+reg, nil, adminToken, 200)
			if err := json.Unmarshal(w.Body.Bytes(), &releases); err != nil {
				t.Fatal(err)
			}
			if len(releases) < 2 {
				t.Fatal("release pair absent")
			}
			for i, r := range releases[:2] {
				pdf := generated.Book1.PDF
				if r.Book == "book2" {
					pdf = generated.Book2.PDF
				}
				if !bytes.HasPrefix(pdf, []byte("%PDF-")) || r.Status != "pending_admin" {
					t.Fatalf("invalid pending native PDF: %s", r.Status)
				}
				familyPath := "/api/family/book-releases/" + r.ID + "/download"
				request(t, "GET", familyPath, nil, familyToken, 404)
				request(t, "GET", familyPath, nil, "", 401)
				staffPath := "/api/book-releases/" + r.ID + "/pdf"
				if !bytes.Equal(request(t, "GET", staffPath, nil, adminToken, 200).Body.Bytes(), pdf) {
					t.Fatal("stored pending bytes differ")
				}
				action := "approve"
				if fixture.rejectPair && r.Book == "book2" {
					action = "reject"
				}
				request(t, "PATCH", "/api/admin/book-releases/"+r.ID, map[string]string{"action": action}, adminToken, 200)
				if i == 0 || action == "reject" {
					request(t, "GET", familyPath, nil, familyToken, 404)
				}
				request(t, "GET", familyPath, nil, otherToken, 404)
				if !bytes.Equal(request(t, "GET", staffPath, nil, adminToken, 200).Body.Bytes(), pdf) {
					t.Fatal("decision changed stored bytes")
				}
				t.Logf("NATIVE_RELEASE_OK language=%s book=%s bytes=%d sha256=%x decision=%s", lang, r.Book, len(pdf), sha256.Sum256(pdf), action)
			}
			for _, r := range releases[:2] {
				familyPath := "/api/family/book-releases/" + r.ID + "/download"
				if fixture.rejectPair {
					request(t, "GET", familyPath, nil, familyToken, 404)
					continue
				}
				pdf := generated.Book1.PDF
				if r.Book == "book2" {
					pdf = generated.Book2.PDF
				}
				if !bytes.Equal(request(t, "GET", familyPath, nil, familyToken, 200).Body.Bytes(), pdf) {
					t.Fatal("approved pair bytes differ")
				}
			}
		})
	}
}
