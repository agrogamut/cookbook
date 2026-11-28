package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

func TestParentBook1AllergySourceStatus(t *testing.T) {
	data, err := os.ReadFile("../../data/provider/MadamGY_Allergy_Safety_Master_V1.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "16901dffb1e054e466678ac6f33e764cce8e2f671ca33a8ab9128d87b42a26d3" {
		t.Fatal("allergy source workbook changed")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheet := f.GetSheetList()[0]
	for cell, want := range map[string]string{
		"A6": "AS-002", "C6": "Suspected allergy not yet confirmed", "L6": "N",
		"M6": "Do not expand exclusion beyond clinician-entered suspect food",
		"N6": "Do not create broad elimination diet", "R6": "Mark assessment pending",
		"S6": "Recipes remain within clinician-defined temporary restriction only",
	} {
		got, err := f.GetCellValue(sheet, cell)
		if err != nil || got != want {
			t.Fatalf("source %s!%s: %q, %v", sheet, cell, got, err)
		}
	}
	t.Logf("source sheet %s, row 6, exact workbook and status cells verified", sheet)
}

func TestParentBook1AllergyRecordedStates(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, tc := range []struct {
			name                 string
			confirmed, suspected bool
		}{{"absent", false, false}, {"confirmed", true, false}, {"suspected", false, true}, {"both", true, true}} {
			t.Run(fmt.Sprintf("%s/held=%t", tc.name, held), func(t *testing.T) {
				s, set := pairReferenceFixture(t)
				if tc.confirmed {
					s.Allergens = append(s.Allergens, profile.DeclaredAllergen{Group: "Recorded confirmed food", Status: "confirmed", Source: "parent_reported"})
				}
				if tc.suspected {
					s.Allergens = append(s.Allergens, profile.DeclaredAllergen{Group: "Recorded suspected food", Status: "suspected", Source: "parent_reported"})
				}
				cp, _, err := s.ToChildProfile(set.AsOf)
				if err != nil {
					t.Fatal(err)
				}
				if (len(cp.Allergens) > 0) != tc.confirmed || (len(cp.SuspectedAllergens) > 0) != tc.suspected {
					t.Fatal("recorded statuses changed before rendering")
				}
				set.Book1.Sections = []Section{{BlockID: "B1-018", Title: "Allergy & Safety", Subtitle: "Personal safety page", Purpose: "Make exclusions obvious", Covers: splitDeclared(safetyAuthoringTopics), TemplateID: "B1-SAFETY-01", Safety: &SafetyCard{
					Confirmed: cp.Allergens, Suspected: cp.SuspectedAllergens,
					Rules:   []Row{{Label: "Recorded hazard", Reference: "Recorded reference", Note: "Recorded source warning"}},
					Choking: []ChokingRule{{Food: "Recorded texture", Risk: "Recorded risk", Rule: "Recorded source rule", AgeFor: "Recorded age scope"}},
				}}}
				if held {
					s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
					set = heldSet(s, set)
				}
				before, _ := json.Marshal(set)
				native := NativeBindings(s, set)
				doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(doc)
				var reader, legacy bytes.Buffer
				if err := RenderReaderHTML(&reader, doc, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2}); err != nil {
					t.Fatal(err)
				}
				if err := RenderHTML(&legacy, Kind1, set.Book1.Metadata, set.Book1); err != nil {
					t.Fatal(err)
				}
				modules := compactHTMLNodes(t, reader.String(), func(n *html.Node) bool { return compactAttr(n, "data-module") == "B1-07" })
				if len(modules) != 1 {
					t.Fatal("Book 1 safety module missing")
				}
				legacyText := strings.Join(strings.Fields(compactNodeText(parseParentHTML(t, legacy.String()))), " ")
				for route, text := range map[string]string{"native": compactNodeText(modules[0]), "legacy": legacyText} {
					for _, forbidden := range []string{"foods to avoid for this child", "excluded from recipe selection", "none recorded on this child's profile"} {
						if strings.Contains(text, forbidden) {
							t.Fatalf("%s: unsupported assurance %q", route, forbidden)
						}
					}
					if strings.Contains(text, "Confirmed:") != tc.confirmed || strings.Contains(text, "Suspected") != tc.suspected || strings.Contains(text, "Recorded confirmed food") != tc.confirmed || strings.Contains(text, "Recorded suspected food") != tc.suspected {
						t.Fatalf("%s: recorded groups or status changed", route)
					}
					for _, want := range []string{"Recorded hazard", "Recorded reference", "Recorded source warning", "Recorded texture", "Recorded risk", "Recorded source rule", "Recorded age scope"} {
						if !strings.Contains(text, want) {
							t.Fatalf("%s: safety value lost: %s", route, want)
						}
					}
				}
				if strings.Contains(legacyText, "Recorded allergy information") != (tc.confirmed || tc.suspected) || strings.Contains(legacyText, "These need a clinician's assessment to confirm or clear.") != tc.suspected {
					t.Fatal("legacy recorded-context heading or assessment wording changed")
				}
				if held && (!strings.Contains(reader.String(), models.SwallowingReviewMessage) || !strings.Contains(legacyText, models.SwallowingReviewMessage)) {
					t.Fatal("hold missing from Book 1 output")
				}
				after, _ := json.Marshal(set)
				afterDoc, _ := json.Marshal(doc)
				if !bytes.Equal(before, after) || !bytes.Equal(raw, afterDoc) {
					t.Fatal("recorded data or source document mutated")
				}
			})
		}
	}
}
