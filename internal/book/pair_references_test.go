package book

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func pairReferenceFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s := storedProfileAged(36)
	s.DisplayName = "Synthetic reference child"
	s.LanguageID = "en"
	meta := Metadata{Language: "en", GenerationDate: time.Now(), BookVersion: "synthetic-test"}
	child := ChildSummary{DisplayName: s.DisplayName, DateOfBirth: s.DateOfBirth.Format("2006-01-02"), AgeMonths: 36, AgeLabel: "3 years"}
	card := RecipeCard{Source: "provider", RecipeID: "SYNTHETIC-001", RecipeVersion: "synthetic-version", Number: 1, Title: "Synthetic reference dish", MethodSteps: []string{"Synthetic method text for a test only."}}
	set := Set{ChildID: s.ChildID, AsOf: meta.GenerationDate, Book1: Book1{Metadata: meta, Child: child}, Book2: Book2{Metadata: meta, Child: child, MealSections: []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{card}}}}}
	var omissions []string
	set.RecipeReferences, omissions = buildRecipeReferences(set.Book2)
	if len(omissions) != 0 || len(set.RecipeReferences) != 1 {
		t.Fatalf("fixture references: %v", omissions)
	}
	return s, set
}

func TestPairReferencesSourceQualifiedOccurrences(t *testing.T) {
	s, set := pairReferenceFixture(t)
	second := set.Book2.MealSections[0].Recipes[0]
	second.Number = 2
	second.Title = "Synthetic second source dish"
	second.Source = casesource.CandidateSource
	second.RecipeVersion = strings.Repeat("a", 64)
	second.SourceCandidateID = casesource.CandidateID(second.RecipeVersion, second.RecipeID)
	second.SourceRevision = &casesource.Citation{ArchiveSHA256: second.RecipeVersion, MemberSHA256: strings.Repeat("b", 64), Workbook: "synthetic.xlsx", Sheet: "Recipes", Row: 5, Case: 1, RecipeID: second.RecipeID}
	set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, second)
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{
		{RecipeID: set.Book2.MealSections[0].Recipes[0].RecipeID, RecipeName: set.Book2.MealSections[0].Recipes[0].Title, Source: set.Book2.MealSections[0].Recipes[0].Source},
		{RecipeID: second.RecipeID, RecipeName: second.Title, Source: second.Source},
	}}}}
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	if len(set.RecipeReferences) != 2 || set.RecipeReferences[0].Pointer.SourceKey == set.RecipeReferences[1].Pointer.SourceKey {
		t.Fatal("same bare ID from different sources collapsed")
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("invalid selected fixture: %v", err)
	}
	n := NativeBindings(s, set)
	pair := n.PairedReferenceExpectation()
	if pair.State != "available" || len(pair.References) != 2 {
		t.Fatalf("source-qualified pair not available: %+v", pair)
	}
	for _, req := range n.Books {
		doc, err := bookdocx.ReadContent(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(req.RecipeReferences, doc.RecipeReferences) || len(doc.RecipeReferences) != 2 {
			t.Fatal("reference metadata lost during document copy")
		}
		if req.Book == 2 && readerCover(doc, ReaderOptions{Book2: &set.Book2}).(readerBook2Cover).RecipeCount != 2 {
			t.Fatal("cover collapsed distinct source identities")
		}
		options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: req.Book, ExpectedLanguage: req.Language, PairedReferences: &pair}
		if err := validatePairedReferences(req.RecipeReferences, options); err != nil {
			t.Fatalf("pair differs from generation snapshot: %v", err)
		}
		var html bytes.Buffer
		if req.Book == 1 {
			var index strings.Builder
			readerPairIndex(&index, doc.RecipeReferences)
			for _, ref := range req.RecipeReferences {
				if !strings.Contains(index.String(), fmt.Sprintf("Find in Book 2, Breakfast: %s.", ref.Title)) {
					t.Fatal("forward locator absent")
				}
			}
		} else {
			for i, entry := range req.Modules["B2-09"].Entries {
				ref := readerPairEntry(doc.RecipeReferences, "B2-09", i, entry)
				if ref == nil || ref.Number != i+1 || !strings.Contains(readerPairReturn(*ref), ref.Title) {
					t.Fatal("return locator did not resolve the same occurrence")
				}
			}
		}
		_, targetErr := PrepareParentReader(doc, options)
		if targetErr == nil || !strings.Contains(targetErr.Error(), `unresolved source identity "SYNTHETIC-001"`) {
			t.Fatalf("ambiguous bare ID did not reach the parent guard: %v", targetErr)
		}
		if err := RenderReaderHTML(&html, doc, options); err == nil || err.Error() != targetErr.Error() || html.Len() != 0 {
			t.Fatalf("ambiguous bare ID was not rejected by the parent guard before output: %v", err)
		}
	}
	t.Run("unambiguous-selected", func(t *testing.T) {
		stored, selected := pairReferenceFixture(t)
		card := selected.Book2.MealSections[0].Recipes[0]
		selected.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
		if err := validateHeldAssembly(stored, selected.Book1, selected.Book2); err != nil {
			t.Fatalf("invalid selected fixture: %v", err)
		}
		native := NativeBindings(stored, selected)
		paired := native.PairedReferenceExpectation()
		if paired.State != "available" || len(paired.References) != 1 {
			t.Fatalf("selected reference unavailable: %+v", paired)
		}
		for _, request := range native.Books {
			doc, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &selected.Book1, Book2: &selected.Book2, ExpectedBook: request.Book, ExpectedLanguage: request.Language, PairedReferences: &paired}
			if err := validatePairedReferences(request.RecipeReferences, options); err != nil {
				t.Fatalf("selected pair differs from generation snapshot: %v", err)
			}
			var out bytes.Buffer
			if err := RenderReaderHTML(&out, doc, options); err != nil {
				t.Fatalf("unambiguous book %d did not render: %v", request.Book, err)
			}
			visible := readerVisibleText(t, out.String())
			if !strings.Contains(visible, card.Title) || strings.Contains(visible, card.RecipeID) {
				t.Fatalf("book %d lost the selected title or exposed its identity", request.Book)
			}
		}
	})
}

func TestPairReferencesRejectChangedOrMissingSelection(t *testing.T) {
	for _, name := range []string{"removed", "changed-revision", "changed-number", "missing-source", "missing-native-entry", "unsupported-language"} {
		t.Run(name, func(t *testing.T) {
			s, set := pairReferenceFixture(t)
			switch name {
			case "removed":
				set.Book2.MealSections = nil
			case "changed-revision":
				set.Book2.MealSections[0].Recipes[0].RecipeVersion = "different"
			case "changed-number":
				set.Book2.MealSections[0].Recipes[0].Number = 9
			case "missing-source":
				set.Book2.MealSections[0].Recipes[0].Source = ""
			case "unsupported-language":
				set.Book1.Metadata.Language = "hi"
			}
			n := NativeBindings(s, set)
			if name == "missing-native-entry" {
				n.Books[0].RecipeReferences, n.Books[1].RecipeReferences = nil, nil
				n.Books[1].Modules["B2-09"] = bookdocx.Module{Gap: "synthetic missing destination"}
				bindRecipeReferences(&n, set)
			}
			if len(n.Books[0].RecipeReferences)+len(n.Books[1].RecipeReferences) != 0 || len(n.Omissions[0]) == 0 {
				t.Fatal("unresolved selection produced a reference or no staff omission")
			}
		})
	}
}

func TestPairReferencesEmptyAndUnknownSources(t *testing.T) {
	s, set := pairReferenceFixture(t)
	set.Book2.MealSections = nil
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	n := NativeBindings(s, set)
	if len(set.RecipeReferences)+len(n.Books[0].RecipeReferences)+len(n.Books[1].RecipeReferences) != 0 {
		t.Fatal("empty selection produced references")
	}
	_, set = pairReferenceFixture(t)
	set.Book2.MealSections[0].Recipes[0].Source = "unknown"
	refs, omissions := buildRecipeReferences(set.Book2)
	if len(refs) != 0 || len(omissions) != 1 {
		t.Fatal("unknown source was silently mapped")
	}
	_, set = pairReferenceFixture(t)
	set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, set.Book2.MealSections[0].Recipes[0])
	refs, omissions = buildRecipeReferences(set.Book2)
	if len(refs) != 0 || len(omissions) != 1 {
		t.Fatal("ambiguous ordinals were mapped")
	}
}

func TestPairReferencesDocumentRejectsStaleDestination(t *testing.T) {
	s, set := pairReferenceFixture(t)
	n := NativeBindings(s, set)
	req := n.Books[1]
	m := req.Modules["B2-09"]
	m.Entries[0].SourceKey = strings.Repeat("c", 64)
	req.Modules["B2-09"] = m
	if _, err := bookdocx.ReadContent(context.Background(), req); err == nil {
		t.Fatal("stale source pointer reached document renderer")
	}
}

func TestPairReferencesAmbiguousNamesAreBlocked(t *testing.T) {
	_, set := pairReferenceFixture(t)
	second := set.Book2.MealSections[0].Recipes[0]
	second.Number = 2
	second.RecipeID = "SYNTHETIC-002"
	second.Title = "  SYNTHETIC reference dish "
	set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, second)
	refs, omissions := buildRecipeReferences(set.Book2)
	if len(refs) != 0 || len(omissions) != 2 {
		t.Fatal("ambiguous parent names produced a numbered substitute")
	}
}

func TestPairReferencesParentNamesHaveNoIdentifiers(t *testing.T) {
	_, set := pairReferenceFixture(t)
	refs := []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}
	var output strings.Builder
	readerPairIndex(&output, refs)
	output.WriteString(readerPairReturn(refs[0]))
	text := readerVisibleText(t, output.String())
	for _, internal := range []string{refs[0].SourceKey, refs[0].RecipeID, refs[0].Module, "recipe 1", "entry 1", "1."} {
		if strings.Contains(text, internal) {
			t.Fatalf("reference prints internal identifier %q", internal)
		}
	}
	if !strings.Contains(text, "Breakfast: Synthetic reference dish") || !strings.Contains(text, "Return to Book 1, Recipe links") {
		t.Fatal("readable named destinations missing")
	}
}

func TestPairReferencesCodedSourceNamesNeedVerifiedAlias(t *testing.T) {
	for _, title := range []string{"Synthetic dish #186", "Synthetic dish SYNTHETIC-001"} {
		_, set := pairReferenceFixture(t)
		set.Book2.MealSections[0].Recipes[0].Title = title
		refs, omitted := buildRecipeReferences(set.Book2)
		if len(refs) != 0 || len(omitted) != 1 || !strings.Contains(omitted[0], "verified readable alias") {
			t.Fatal("coded source title became a parent identifier or was silently renamed")
		}
	}
}

func TestPairReferencesActualPDF(t *testing.T) {
	if os.Getenv("PAIR_REFERENCE_PDF") != "1" {
		t.Skip("set PAIR_REFERENCE_PDF=1 for actual PDF reference verification")
	}
	defer ShutdownBrowser()
	s, set := pairReferenceFixture(t)
	n := NativeBindings(s, set)
	dir := t.TempDir()
	if evidence := os.Getenv("PAIR_REFERENCE_EVIDENCE"); evidence != "" {
		dir = evidence
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, req := range n.Books {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		result, err := RenderReader(ctx, req, ReaderOptions{Book1: &set.Book1, Book2: &set.Book2})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("synthetic-book%d.pdf", req.Book))
		if err := os.WriteFile(path, result.PDF, 0600); err != nil {
			t.Fatal(err)
		}
		output, err := exec.Command("pdftotext", "-layout", path, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(output)), " ")
		want := "Find in Book 2, Breakfast: Synthetic reference dish."
		if req.Book == 2 {
			want = "Return to Book 1, Recipe links: Breakfast, Synthetic reference dish."
		}
		if !strings.Contains(text, want) || !strings.Contains(text, "Synthetic reference dish") || !strings.Contains(text, s.DisplayName) {
			t.Fatalf("book %d actual PDF lost resolved pointer, heading or child", req.Book)
		}
		t.Logf("PAIR_PDF_OK book=%d path=%s", req.Book, path)
	}
}
