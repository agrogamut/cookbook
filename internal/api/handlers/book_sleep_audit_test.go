package handlers

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func TestPreparedSleepAudit(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "held"}[held], func(t *testing.T) {
			asOf := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
			s := profile.Stored{DisplayName: "Synthetic sleep form", DateOfBirth: asOf.AddDate(0, -36, 0), LanguageID: "en", LinkedSwallowingConcern: held}
			set := book.Set{AsOf: asOf, Book1: book.Book1{Metadata: book.Metadata{Language: "en"}, Child: book.ChildSummary{AgeMonths: 36}, Sections: []book.Section{{BlockID: "B1-025", TemplateID: "B1-DAILY-01", Title: "Sleep & Routine", Subtitle: "Sleep habits and sleep-quality monitoring", Purpose: "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding", Covers: []string{"Bedtime/wake routine", "naps when age-relevant", "sleep environment", "screen-before-bed habit", "night waking", "snoring/mouth breathing and daytime sleepiness"}, Part: "K", Domains: []book.DailyDomain{{Domain: "Sleep routine", Reference: "Existing provider sleep reference.", RedFlag: "Existing provider sleep warning.", AgeContext: "Provider age context retained."}}}}}, Book2: book.Book2{Metadata: book.Metadata{Language: "en"}}}
			if held {
				hold := (models.ChildProfile{RecordedSwallowingConcern: true}).RecipeHold()
				set.Book1.RecipeHold, set.Book2.RecipeHold = hold, hold
			}
			native := book.NativeBindings(s, set)
			raw, err := bookdocx.ReadContent(context.Background(), native.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := book.ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 1, ExpectedLanguage: "en"}
			prepared, err := book.PrepareParentReader(raw, options)
			if err != nil {
				t.Fatal(err)
			}
			audit, err := preparedSleepAudit(&prepared, options)
			modules := []string{"B1-47", "B1-48"}
			if err != nil || audit.Continuity != "required_by_contract" || !slices.Equal(audit.ExpectedModules, modules) || !slices.Equal(audit.BoundModules, modules) {
				t.Fatalf("sleep audit lost prepared source: %+v, %v", audit, err)
			}
			if audit.ArchiveSHA256 != "f2e2ce235ba67d6825ee97b69f4fcd8d78810bc80a65c95be7577b6ebae67487" || audit.MemberSHA256 != "61e882d2c9c4bd157a46209e1dae6894ee553e41e063434ff179f507be57f467" || audit.AssetSHA256 != "da5c346da06b97c988db433e9bfd94c5c4ca3d01535e128f413925b1bbdf6217" {
				t.Fatalf("sleep source identity changed: %+v", audit)
			}
			direct, err := book.PreparedSleepSource(prepared, options)
			if err != nil || !reflect.DeepEqual(*audit, direct) {
				t.Fatalf("forwarded audit differs from prepared source: %+v, %+v, %v", audit, direct, err)
			}
			heldOmission := false
			for _, gap := range audit.Gaps {
				if strings.Contains(gap, "T79/D1208/R2 dinner-time field omitted under the recorded recipe hold") {
					heldOmission = true
				}
			}
			if heldOmission != held {
				t.Fatalf("held omission differs from the trusted context: %+v", audit.Gaps)
			}
			encoded, err := json.Marshal(audit)
			if err != nil || !strings.Contains(string(encoded), `"continuity":"required_by_contract"`) {
				t.Fatalf("continuity was not serialized: %s, %v", encoded, err)
			}
			for i, node := range prepared.Nodes {
				if node.Module != nil && node.Module.Code == "B1-48" {
					prepared.Nodes = append(prepared.Nodes[:i], prepared.Nodes[i+1:]...)
					break
				}
			}
			if audit, err := preparedSleepAudit(&prepared, options); err == nil || audit != nil {
				t.Fatal("missing source produced an audit")
			}
		})
	}
	if audit, err := preparedSleepAudit(nil, book.ReaderOptions{}); err == nil || audit != nil {
		t.Fatal("missing prepared document produced an audit")
	}
	legacy := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 1, Language: "en"}}
	audit, err := preparedSleepAudit(&legacy, book.ReaderOptions{Book1SourceContract: book.Book1SourceLegacyUnbound})
	if err != nil || audit.Continuity != "not_checked" || len(audit.ExpectedModules) != 0 {
		t.Fatalf("legacy continuity was misreported: %+v, %v", audit, err)
	}
	if audit, err := preparedSleepAudit(&legacy, book.ReaderOptions{ExpectedBook: 2, ExpectedLanguage: "en"}); err == nil || audit != nil {
		t.Fatal("wrong trusted book identity produced an audit")
	}
}
