package portal

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFamilyReleaseSelection(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	id, secret := f.register(t, "Library Child")
	sibling, _ := f.register(t, "Library Sibling")
	_, otherSecret := f.register(t, "Other Family Child")
	access := func(name, credential string) *http.Cookie {
		t.Helper()
		w := portalRequest(f.router, "POST", "/api/family/auth/access", map[string]string{
			"guardian_name": "Test Guardian", "child_name": name,
			"date_of_birth": "2022-05-01", "token": credential,
		}, nil, "")
		expectCode(t, w, 200)
		return w.Result().Cookies()[0]
	}
	cookie := access("Library Child", secret)
	otherCookie := access("Other Family Child", otherSecret)
	var guardianID string
	if err := f.pool.QueryRow(ctx, `SELECT guardian_id FROM app_private.consultation_registration WHERE id=$1`, id).Scan(&guardianID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE app_private.consultation_registration SET guardian_id=$1 WHERE id=$2`, guardianID, sibling); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	type pair struct{ generation, book1, book2 string }
	createPair := func(registrationID string, at time.Time) pair {
		t.Helper()
		if err := f.server.SaveBookReleases(ctx, registrationID, registrationID, f.admin.ID, []byte("%PDF-book1"), []byte("%PDF-book2")); err != nil {
			t.Fatal(err)
		}
		var p pair
		if err := f.pool.QueryRow(ctx, `SELECT g.id,b1.id,b2.id FROM app_private.book_generation g
			JOIN app_private.book_release b1 ON b1.generation_id=g.id AND b1.book='book1'
			JOIN app_private.book_release b2 ON b2.generation_id=g.id AND b2.book='book2'
			WHERE g.registration_id=$1 ORDER BY g.created_at DESC,g.id DESC LIMIT 1`, registrationID).Scan(&p.generation, &p.book1, &p.book2); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE app_private.book_generation SET created_at=$2 WHERE id=$1`, p.generation, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	decide := func(releaseID, action string) {
		t.Helper()
		expectCode(t, portalRequest(f.router, "PATCH", "/api/admin/book-releases/"+releaseID, map[string]string{"action": action}, f.adminCookie, ""), 200)
	}
	download := func(releaseID string, c *http.Cookie, code int) {
		t.Helper()
		expectCode(t, portalRequest(f.router, "GET", "/api/family/book-releases/"+releaseID+"/download", nil, c, ""), code)
	}
	check := func(want pair) {
		t.Helper()
		for _, path := range []string{"/api/family/registrations", "/api/family/registrations/" + id} {
			w := portalRequest(f.router, "GET", path, nil, cookie, "")
			expectCode(t, w, 200)
			if strings.Contains(w.Body.String(), "pending_admin") || strings.Contains(w.Body.String(), "rejected") {
				t.Fatalf("%s exposed an unapproved release: %s", path, w.Body.String())
			}
			var item FamilyRegistration
			if strings.HasSuffix(path, "/registrations") {
				items := decodeResponse[[]FamilyRegistration](t, w)
				if len(items) != 1 || items[0].ID != id {
					t.Fatalf("scoped list returned %+v", items)
				}
				item = items[0]
			} else {
				item = decodeResponse[FamilyRegistration](t, w)
			}
			value := func(p *string) string {
				if p == nil {
					return ""
				}
				return *p
			}
			wantStatus := ""
			if want.book1 != "" {
				wantStatus = "approved"
			}
			if got := [4]string{value(item.Book1ReleaseID), value(item.Book1Status), value(item.Book2ReleaseID), value(item.Book2Status)}; got != [4]string{want.book1, wantStatus, want.book2, wantStatus} || item.BookPairVerified != (want.book1 != "") {
				t.Fatalf("%s: got %v verified=%v; want pair %+v", path, got, item.BookPairVerified, want)
			}
		}
	}
	check(pair{})
	if err := f.server.SaveBookReleases(ctx, id, id, f.admin.ID, []byte("%PDF-book1"), nil); err == nil {
		t.Fatal("empty second PDF should reject the entire generation")
	}
	var generationCount, releaseCount int
	if err := f.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM app_private.book_generation WHERE registration_id=$1),
		(SELECT count(*) FROM app_private.book_release WHERE registration_id=$1)`, id).Scan(&generationCount, &releaseCount); err != nil {
		t.Fatal(err)
	}
	if generationCount != 0 || releaseCount != 0 {
		t.Fatalf("failed generation persisted %d generations and %d releases", generationCount, releaseCount)
	}
	var legacy []string
	for _, book := range []string{"book1", "book2"} {
		var releaseID string
		if err := f.pool.QueryRow(ctx, `INSERT INTO app_private.book_release
			(registration_id,child_id,book,pdf,status,generated_by,approved_by,decided_at)
			VALUES ($1,$1,$2,$3,'approved',$4,$4,now()) RETURNING id`, id, book, []byte("%PDF-legacy"), f.admin.ID).Scan(&releaseID); err != nil {
			t.Fatal(err)
		}
		legacy = append(legacy, releaseID)
	}
	check(pair{})
	for _, releaseID := range legacy {
		download(releaseID, cookie, 404)
	}

	a := createPair(id, base)
	check(pair{})
	decide(a.book1, "approve")
	check(pair{})
	download(a.book1, cookie, 404)
	decide(a.book2, "approve")
	check(a)
	download(a.book1, cookie, 200)
	download(a.book2, cookie, 200)

	b := createPair(id, base.Add(time.Hour))
	decide(b.book2, "approve")
	check(a)
	download(b.book2, cookie, 404)
	decide(b.book1, "reject")
	check(a)
	download(b.book1, cookie, 404)

	c := createPair(id, base.Add(2*time.Hour))
	decide(c.book1, "approve")
	check(a)
	download(c.book1, cookie, 404)
	decide(c.book2, "approve")
	check(c)
	download(c.book1, cookie, 200)
	download(a.book1, cookie, 200)

	d := createPair(id, base.Add(3*time.Hour))
	e := createPair(id, base.Add(3*time.Hour))
	for _, p := range []pair{d, e} {
		decide(p.book1, "approve")
		decide(p.book2, "approve")
	}
	newest, previous := d, e
	if e.generation > d.generation {
		newest, previous = e, d
	}
	check(newest)
	if _, err := f.pool.Exec(ctx, `UPDATE app_private.book_release SET status='rejected',approved_by=NULL,decided_at=now() WHERE id=$1`, newest.book2); err != nil {
		t.Fatal(err)
	}
	check(previous)
	download(newest.book1, cookie, 404)
	download(newest.book2, cookie, 404)

	other := createPair(sibling, base.Add(10*time.Hour))
	decide(other.book1, "approve")
	decide(other.book2, "approve")
	check(previous)
	expectCode(t, portalRequest(f.router, "GET", "/api/family/registrations/"+sibling, nil, cookie, ""), 404)
	download(other.book1, cookie, 404)
	expectCode(t, portalRequest(f.router, "GET", "/api/family/registrations", nil, otherCookie, ""), 200)
	download(a.book1, otherCookie, 404)
	if _, err := f.pool.Exec(ctx, `UPDATE app_private.book_release SET generation_id=$2 WHERE id=$1`, a.book1, other.generation); err == nil {
		t.Fatal("release generation identity was mutable")
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.book_release(registration_id,child_id,book,pdf,generated_by,generation_id)
		VALUES ($1,$1,'book1',$2,$3,$4)`, sibling, []byte("%PDF-cross-child"), f.admin.ID, a.generation); err == nil {
		t.Fatal("generation accepted a release from another registration")
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.book_release(registration_id,child_id,book,pdf,generated_by,generation_id)
		VALUES ($1,$1,'book1',$2,$3,$4)`, id, []byte("%PDF-duplicate"), f.admin.ID, a.generation); err == nil {
		t.Fatal("generation accepted a duplicate book")
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM app_private.book_release WHERE id=$1`, previous.book2); err != nil {
		t.Fatal(err)
	}
	check(c)
	download(previous.book1, cookie, 404)
	mismatchedChild := "mismatch-" + token()[:12]
	if _, err := f.pool.Exec(ctx, `INSERT INTO public.child_profile(child_id,date_of_birth,created_by) VALUES ($1,'2022-05-01','test')`, mismatchedChild); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		result, err := f.pool.Exec(ctx, `UPDATE app_private.consultation_registration SET child_id=$1::text WHERE id=$2::uuid`, id, id)
		if err != nil {
			t.Errorf("restore registration child: %v", err)
		} else if result.RowsAffected() != 1 {
			t.Errorf("restore registration child: updated %d rows", result.RowsAffected())
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM public.child_profile WHERE child_id=$1`, mismatchedChild); err != nil {
			t.Errorf("delete mismatch child: %v", err)
		}
	})
	if _, err := f.pool.Exec(ctx, `UPDATE app_private.consultation_registration SET child_id=$2 WHERE id=$1`, id, mismatchedChild); err != nil {
		t.Fatal(err)
	}
	check(pair{})
	download(c.book1, cookie, 404)
}
