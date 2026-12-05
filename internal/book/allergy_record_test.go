package book

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestAllergyRecordAbsenceDoesNotBecomeReportedNegative(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []profile.DeclaredAllergen
	}{
		{name: "unanswered"},
		{name: "empty", rows: []profile.DeclaredAllergen{}},
		{name: "resolved", rows: []profile.DeclaredAllergen{{Group: "Egg", Status: "resolved", Source: "parent_reported", Severity: "mild", EnteredBy: "Recorded staff"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asOf := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
			s := profile.Stored{DisplayName: "Synthetic allergy record", DateOfBirth: asOf.AddDate(-3, 0, 0), LanguageID: "en", Allergens: tc.rows}
			before, _ := json.Marshal(s)
			cp, notes, err := s.ToChildProfile(asOf)
			if err != nil {
				t.Fatal(err)
			}
			if len(cp.Allergens) != 0 || len(cp.SuspectedAllergens) != 0 {
				t.Fatal("inactive declarations changed eligibility input")
			}
			if tc.name == "resolved" && !strings.Contains(strings.Join(notes, " "), "resolved") {
				t.Fatal("resolved history was lost")
			}
			child := ChildSummary{DisplayName: s.DisplayName, DateOfBirth: s.DateOfBirth.Format("2006-01-02"), AgeMonths: cp.AgeMonths, AllergyStatus: allergyStatus(cp.Allergens, cp.SuspectedAllergens)}
			section := compactSourceSection(t, "B1-001")
			section.Purpose = "Create child's personalized opening profile"
			section.Covers = []string{"Child name", "DOB", "age", "sex", "location", "language", "family food pattern", "school/activity context"}
			section.TemplateID, section.Rows = "B1-PROFILE-01", profileRows(child)
			set := Set{AsOf: asOf, Book1: Book1{Metadata: Metadata{Language: "en"}, Child: child, Sections: []Section{section}}, Book2: Book2{Metadata: Metadata{Language: "en"}, Child: child, SelectionRuns: []SelectionRun{syntheticCompletedEmptyRun()}}}
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatalf("invalid fixture hold or selection state: %v", err)
			}
			native := NativeBindings(s, set)
			pair := native.PairedReferenceExpectation()
			if pair.State != "none_selected" || pair.Reason == "" || len(pair.References) != 0 {
				t.Fatalf("unexpected paired selection outcome: %+v", pair)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &pair}
			if err := validatePairedReferences(native.Books[1].RecipeReferences, options); err != nil {
				t.Fatalf("paired references differ from binding snapshot: %v", err)
			}
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			var profileNodes []bookdocx.ReaderNode
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B2-02" {
					profileNodes = append(profileNodes, node)
				}
			}
			if len(profileNodes) != 1 {
				t.Fatal("actual profile module not found")
			}
			var nativeBody, legacy1, legacy2 bytes.Buffer
			if err := RenderReaderHTML(&nativeBody, doc, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy1, Kind1, set.Book1.Metadata, set.Book1); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy2, Kind2, set.Book2.Metadata, set.Book2); err != nil {
				t.Fatal(err)
			}
			for _, output := range []string{nativeBody.String(), legacy1.String(), legacy2.String()} {
				text := compactNodeText(parseParentHTML(t, output))
				if strings.Contains(text, "No active allergy declarations recorded") || strings.Contains(text, "No known food allergy reported") {
					t.Fatal("record absence became a reported negative")
				}
			}
			if set.Book1.Child.AllergyStatus != "No active allergy declarations recorded" || set.Book2.Child.AllergyStatus != "No active allergy declarations recorded" {
				t.Fatal("raw allergy declaration state changed")
			}
			after, _ := json.Marshal(s)
			if !bytes.Equal(before, after) {
				t.Fatal("recorded history, source or severity changed")
			}
		})
	}
}
