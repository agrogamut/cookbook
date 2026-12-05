package book

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func TestNativeNavigationRetainsSourceAndPurposeProvenance(t *testing.T) {
	for _, number := range []int{1, 2} {
		doc := navigationPreparedFixture(t, number, "en")
		before, _ := json.Marshal(doc)
		nav, err := nativeNavigation(doc)
		if err != nil {
			t.Fatal(err)
		}
		parts, err := bookdocx.MasterContents(number, "en", "v1")
		if err != nil {
			t.Fatal(err)
		}
		if len(nav.Contents) != len(parts) {
			t.Fatal("contents lost a source part")
		}
		for i, entry := range nav.Contents {
			if entry.RowSlot != parts[i].RowSlot || entry.Purpose == "" || len(entry.PurposeSlots) == 0 || entry.Target == "" {
				t.Fatalf("contents source changed: %+v", entry)
			}
		}
		after, _ := json.Marshal(doc)
		if !bytes.Equal(before, after) {
			t.Fatal("navigation mutated source document")
		}
	}
}

func TestNativeNavigationBlankPurposeUsesRetainedCoverage(t *testing.T) {
	doc := navigationPreparedFixture(t, 2, "en")
	const rowSlot = "master/book2/en/v1/t1/r9"
	for _, node := range doc.Nodes {
		if node.Table == nil {
			continue
		}
		for ri := range node.Table.Rows {
			row := &node.Table.Rows[ri]
			if len(row.Cells) == 3 && len(row.Cells[0]) == 1 && row.Cells[0][0].SourceSlot == rowSlot+"/c1/p1" {
				row.Cells[2] = nil
			}
		}
	}
	nav, err := nativeNavigation(doc)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range nav.Contents {
		if entry.RowSlot == rowSlot {
			found = true
			if entry.Purpose == "" || strings.Contains(entry.Purpose, "Keep every generated entry") || len(entry.PurposeSlots) == 0 || strings.Contains(entry.PurposeSlots[0], "t1/") {
				t.Fatalf("blank purpose restored an unsupported promise: %+v", entry)
			}
		}
	}
	if !found {
		t.Fatal("source row not exercised")
	}
}

func TestNativeNavigationRejectsMissingHeadingAndChangedMaster(t *testing.T) {
	for _, change := range []string{"heading", "master"} {
		doc := navigationPreparedFixture(t, 2, "en")
		if change == "master" {
			doc.TemplateSHA256 = strings.Repeat("0", 64)
		} else {
			for i, node := range doc.Nodes {
				if node.Paragraph != nil && node.Paragraph.SourceSlot == "master/book2/en/v1/p27" {
					doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
					break
				}
			}
		}
		if _, err := nativeNavigation(doc); err == nil {
			t.Fatalf("accepted %s drift", change)
		}
	}
}

func TestNavigationRecipeOccurrenceIdentity(t *testing.T) {
	s, set := pairReferenceFixture(t)
	set.Book2.SignoffCredits = signoffCredits()
	native := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareParentClaims(&doc); err != nil {
		t.Fatal(err)
	}
	if err := prepareParentBook2Prose(&doc); err != nil {
		t.Fatal(err)
	}
	nav, err := nativeNavigation(doc)
	if err != nil {
		t.Fatal(err)
	}
	ref := doc.RecipeReferences[0]
	if navigationRecipeID(2, ref) != set.Book2.MealSections[0].Recipes[0].NavigationTarget() {
		t.Fatal("native and legacy destinations disagree on the same occurrence")
	}
	other := ref
	other.SourceKey += "changed"
	if navigationRecipeID(2, ref) == navigationRecipeID(2, other) {
		t.Fatal("source identities collapsed")
	}
	other = ref
	other.Number++
	if navigationRecipeID(2, ref) == navigationRecipeID(2, other) {
		t.Fatal("repeated occurrences collapsed")
	}
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == ref.Module {
			node.Module.Content.Entries[ref.Entry].SourceKey = "changed"
		}
	}
	if _, err := nativeNavigation(doc); err == nil {
		t.Fatal("changed occurrence accepted")
	}
	if len(nav.References) != 1 {
		t.Fatal("selected reference lost")
	}
}

func TestNavigationLegacyProjectionKeepsRecipePointers(t *testing.T) {
	_, set := pairReferenceFixture(t)
	chapters := ChapterRecipeIndex(set.Book2.MealSections)
	plan := WeeklyMealPlanFromSections(set.Book2.MealSections)
	want := set.RecipeReferences[0].Pointer
	if len(chapters) != 1 || len(chapters[0].References) != 1 || chapters[0].References[0] != want || len(plan) != 1 || plan[0].Rows[0].Reference == nil || *plan[0].Rows[0].Reference != want {
		t.Fatal("exact recipe pointer lost in legacy projection")
	}
	set.Book2.MealSections[0].Recipes[0].Source = ""
	set.Book2.MealSections[0].Recipes[0].RecipeVersion = ""
	if rows := WeeklyMealPlanFromSections(set.Book2.MealSections); rows[0].Rows[0].Reference != nil {
		t.Fatal("unverified recipe acquired a pointer")
	}
}
