package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/engine"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestFeedingCuePersistedSelection(t *testing.T) {
	r, h := profileRouter(t)
	ctx := context.Background()
	const id = "TEST-FEEDING-CUE-36"
	t.Cleanup(func() { _, _ = h.pool.Exec(ctx, `DELETE FROM child_profile WHERE child_id=$1`, id) })
	var field, value string
	if err := h.pool.QueryRow(ctx, `SELECT trigger_field, trigger_value FROM clinical_rule_master WHERE rule_id='CR-FEED-001'`).Scan(&field, &value); err != nil {
		t.Fatal(err)
	}
	if field != models.FeedingCueConcernField || value != "Present" {
		t.Fatal("provider trigger differs")
	}
	request := func(t *testing.T, method, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/profiles/"+id, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body.String())
		}
		return rec
	}
	for _, tc := range []struct {
		name, condition string
		selected        bool
	}{
		{"selected", `{"trigger_field":"Force_Feeding_or_Cue_Issue","flag_value":"Present","class":"chronic"}`, true},
		{"expired", `{"trigger_field":"Force_Feeding_or_Cue_Issue","flag_value":"Present","class":"acute","onset_date":"2026-11-01","expires_after_days":2}`, false},
		{"cleared", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request(t, "PUT", `{"date_of_birth":"2023-01-01","display_name":"Selection test","language_id":"en","created_by":"test","conditions":[`+tc.condition+`]}`)
			body := request(t, "GET", "").Body.Bytes()
			var inline generateRequest
			if err := json.Unmarshal(body, &inline); err != nil {
				t.Fatal(err)
			}
			s, err := inline.toStored()
			if err != nil {
				t.Fatal(err)
			}
			persisted, err := profile.Load(ctx, h.pool, id)
			if err != nil {
				t.Fatal(err)
			}
			asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
			for _, saved := range []profile.Stored{s, persisted} {
				cp, _, err := saved.ToChildProfile(asOf)
				if err != nil || cp.HasFeedingCueConcern() != tc.selected {
					t.Fatalf("saved/inline active=%v error=%v", cp.HasFeedingCueConcern(), err)
				}
				result, err := engine.Run(ctx, h.pool, cp)
				if err != nil {
					t.Fatal(err)
				}
				matched := false
				for _, step := range result.Steps {
					matched = matched || strings.Contains(step.Note, "CR-FEED-001")
				}
				if matched != tc.selected {
					t.Fatal("engine rule and guidance selection differ")
				}
				n := book.NativeBindings(saved, book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}})
				bound := false
				for _, b := range n.Books[0].Modules["B1-28"].Blocks {
					bound = bound || strings.HasPrefix(b.Source, "supplied-word/MC-014/")
				}
				if bound != tc.selected {
					t.Fatal("saved/inline book binding differs")
				}
			}
		})
	}
}
