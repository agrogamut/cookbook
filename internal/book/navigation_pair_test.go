package book

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestNavigationPairBindsSelectedGeneration(t *testing.T) {
	_, set := pairReferenceFixture(t)
	docs, manifests := navigationTestPair()
	expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
	for i := range manifests {
		manifests[i].PairKey = ""
		manifests[i].References = expected.References
	}
	if err := freezeNavigationPair(set, docs, &manifests, expected); err != nil {
		t.Fatal(err)
	}
	key := manifests[0].PairKey
	if key == "" || key != manifests[1].PairKey {
		t.Fatal("pair identity missing")
	}
	for i := range manifests {
		manifests[i].PairKey = ""
	}
	docs[1] = append(docs[1], []byte("changed layout")...)
	if err := freezeNavigationPair(set, docs, &manifests, expected); err != nil {
		t.Fatal(err)
	}
	if manifests[0].PairKey == key {
		t.Fatal("layout change retained generation map identity")
	}
}

func TestNavigationPairRejectsChangedSelection(t *testing.T) {
	for _, change := range []string{"date", "language", "child", "birth_date", "recipe", "pointer", "state", "missing_snapshot", "empty_unproved"} {
		t.Run(change, func(t *testing.T) {
			_, set := pairReferenceFixture(t)
			docs, manifests := navigationTestPair()
			expected := PairedReferenceExpectation{State: "available", References: []bookdocx.RecipeReference{set.RecipeReferences[0].Pointer}}
			for i := range manifests {
				manifests[i].PairKey = ""
				manifests[i].References = append([]bookdocx.RecipeReference(nil), expected.References...)
			}
			switch change {
			case "date":
				set.Book2.Metadata.GenerationDate = set.AsOf.Add(time.Second)
			case "language":
				set.Book2.Metadata.Language = "bn"
			case "child":
				set.Book2.Child.DisplayName += " other"
			case "birth_date":
				set.Book2.Child.DateOfBirth = "2020-01-01"
			case "recipe":
				set.Book2.MealSections[0].Recipes[0].RecipeVersion += "changed"
			case "pointer":
				expected.References[0].Entry++
			case "state":
				expected.State = "unavailable"
			case "missing_snapshot":
				set.RecipeReferences = nil
			case "empty_unproved":
				set.Book2.MealSections, set.RecipeReferences = nil, nil
				expected = PairedReferenceExpectation{State: "none_selected", Reason: "No recipes appear in the generated book."}
				for i := range manifests {
					manifests[i].References = nil
				}
			}
			if err := freezeNavigationPair(set, docs, &manifests, expected); err == nil {
				t.Fatal("changed generation accepted")
			}
		})
	}
}

func TestNavigationAuditRejectsChangedDeliveredBytes(t *testing.T) {
	docs, manifests := navigationTestPair()
	pdfs, audit, err := printNavigationPair(context.Background(), docs, manifests,
		func(_ context.Context, _ int, body []byte) ([]byte, error) { return body, nil },
		func(_ context.Context, _ []byte, nav navigationDocument) (navigationPages, error) {
			return navigationPages{Count: 3, Targets: map[string]int{nav.Targets[0].ID: 2}}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateNavigationAudit(pdfs[0], &audit[0]); err != nil {
		t.Fatal(err)
	}
	if err := ValidateNavigationAudit(append(pdfs[0], 'x'), &audit[0]); err == nil {
		t.Fatal("changed final bytes accepted")
	}
	target := audit[0].Manifest.Targets[0].ID
	audit[0].Pages.Targets[target] = 3
	if err := ValidateNavigationAudit(pdfs[0], &audit[0]); err == nil {
		t.Fatal("changed measured page accepted")
	}
	audit[0].Pages.Targets[target] = 2
	audit[0].Manifest.Targets[0].ID += "changed"
	if err := ValidateNavigationAudit(pdfs[0], &audit[0]); err == nil {
		t.Fatal("changed manifest accepted")
	}
}

func TestNavigationStandaloneRejectsRemotePages(t *testing.T) {
	docs, manifests := navigationTestPair()
	if err := validateSingleNavigation(docs[0], manifests[0]); err == nil || !strings.Contains(err.Error(), "same generated pair") {
		t.Fatalf("remote page accepted: %v", err)
	}
	document := []byte(`<html><body><span data-navigation-book="1" data-navigation-target="target-1">?</span></body></html>`)
	calls := 0
	pdf, audit, err := printSingleNavigation(context.Background(), document, manifests[0], func(_ context.Context, _ int, body []byte) ([]byte, error) {
		calls++
		return body, nil
	}, func(_ context.Context, _ []byte, nav navigationDocument) (navigationPages, error) {
		return navigationPages{Count: 5, Targets: map[string]int{"target-1": 3}}, nil
	})
	if err != nil || calls != 2 || audit == nil || strings.Contains(string(pdf), ">?<") {
		t.Fatalf("standalone finalization: calls=%d err=%v", calls, err)
	}
}
