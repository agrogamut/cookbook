package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func parentTechnicalSelectedFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	s, set := pairReferenceFixture(t)
	card := set.Book2.MealSections[0].Recipes[0]
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture hold state: %v", err)
	}
	return s, set
}

func TestParentTechnicalBook2IntroductionOmitsUnverifiedAssurance(t *testing.T) {
	const slot = "master/book2/en/v1/p16"
	const purpose = "Book 2 is the child-specific recipe and beverage companion."
	const assurance = "It contains only recipes that pass age, feeding-stage, allergy, clinical, culture and reviewer rules."
	const safety = "Recorded safety note: 0.30 g; suspected, not confirmed."
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := parentTechnicalSelectedFixture(t)
			set.Book2.MealSections[0].Recipes[0].Ingredients = []IngredientLine{{Name: "Amaranth grain", Quantity: "0.30 g"}}
			set.Book2.SafetySOP = []SafetyGuideline{{SOPID: "SYN-SOP", Rule: safety}}
			if held {
				s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
			}
			set = parentFixtureHeldSet(s, set)
			if (set.Book2.RecipeHold != nil) != held || (len(set.Book2.MealSections) == 0) != held {
				t.Fatal("fixture did not exercise the requested recipe hold state")
			}
			if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
				t.Fatalf("fixture hold state: %v", err)
			}
			beforeModel, _ := json.Marshal(set)
			bindings := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(claimParagraphs(doc)[slot], assurance) {
				t.Fatal("original master assurance missing from source control")
			}
			beforeDoc, _ := json.Marshal(doc)
			var native, legacy bytes.Buffer
			options := parentFixtureOptions(t, s, set, bindings, 2)
			options.Book1, options.Book2 = &set.Book1, &set.Book2
			if err := RenderReaderHTML(&native, doc, options); err != nil {
				t.Fatal(err)
			}
			if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
				t.Fatal(err)
			}
			for route, output := range map[string]string{"native": native.String(), "legacy": legacy.String()} {
				visible := compactNodeText(parseParentHTML(t, output))
				if strings.Contains(visible, assurance) || strings.Contains(visible, "Every recipe and beverage retains a stable code") {
					t.Fatalf("%s retained an unsupported assurance or technical navigation", route)
				}
				if route == "native" && !strings.Contains(visible, purpose) {
					t.Fatal("source purpose sentence lost")
				}
				if !strings.Contains(visible, safety) || !strings.Contains(visible, set.Book2.Child.DisplayName) {
					t.Fatalf("%s changed recorded identity, warning or quantity", route)
				}
				if strings.Contains(visible, models.SwallowingReviewMessage) != held || strings.Contains(visible, "Synthetic reference dish") == held {
					t.Fatalf("%s changed hold message or recipe visibility", route)
				}
				if !held && !strings.Contains(visible, "Amaranth grain") {
					t.Fatalf("%s lost selected ingredient", route)
				}
			}
			afterDoc, _ := json.Marshal(doc)
			afterModel, _ := json.Marshal(set)
			if !bytes.Equal(beforeDoc, afterDoc) || !bytes.Equal(beforeModel, afterModel) {
				t.Fatal("rendering changed source bytes, identities or recorded values")
			}
		})
	}
	for _, changed := range []string{"hash", "text"} {
		t.Run("changed-"+changed, func(t *testing.T) {
			s, set := parentTechnicalSelectedFixture(t)
			bindings := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			if changed == "hash" {
				doc.TemplateSHA256 = "changed"
			} else {
				for _, node := range doc.Nodes {
					if p := node.Paragraph; p != nil && p.SourceSlot == slot {
						p.Runs[0].Text += " changed"
					}
				}
			}
			t.Run("direct", func(t *testing.T) {
				data, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				var probe bookdocx.ReaderDocument
				if err := json.Unmarshal(data, &probe); err != nil {
					t.Fatal(err)
				}
				want := "parent technical source changed at " + slot
				if changed == "hash" {
					want = "parent technical source changed at master/book2/en/v1/p7"
				}
				if err := prepareParentTechnical(&probe); err == nil || err.Error() != want {
					t.Fatalf("direct technical guard accepted changed %s: %v", changed, err)
				}
			})
			t.Run("public", func(t *testing.T) {
				want := "parent technical source changed at " + slot
				if changed == "hash" {
					want = "parent claim source changed at master/book2/en/v1/p18"
				}
				var output bytes.Buffer
				if err := RenderReaderHTML(&output, doc, parentFixtureOptions(t, s, set, bindings, 2)); err == nil || err.Error() != want || output.Len() != 0 {
					t.Fatalf("changed %s produced parent output: %v", changed, err)
				}
			})
		})
	}
}

func TestParentTechnicalMasterSlotsKeepParentInstructions(t *testing.T) {
	var sources []parentTechnicalSource
	if err := json.Unmarshal(parentTechnicalJSON, &sources); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, source := range sources {
		t.Run(fmt.Sprintf("%d/%s", source.Book, source.Language), func(t *testing.T) {
			doc := readerFixture(t, source.Book, source.Language)
			before, _ := json.Marshal(doc)
			original := claimParagraphs(doc)
			if doc.TemplateSHA256 != source.SHA256 {
				t.Fatal("master hash changed")
			}
			for slot, rule := range source.Slots {
				if original[slot] != rule.Text {
					t.Fatalf("source differs at %s", slot)
				}
				count++
			}
			var isolated bookdocx.ReaderDocument
			if err := json.Unmarshal(before, &isolated); err != nil {
				t.Fatal(err)
			}
			if err := prepareParentTechnical(&isolated); err != nil {
				t.Fatal(err)
			}
			after := claimParagraphs(isolated)
			for slot, text := range original {
				rule, ok := source.Slots[slot]
				if !ok {
					if after[slot] != text {
						t.Fatalf("unrelated source instruction changed at %s", slot)
					}
					continue
				}
				want := strings.Replace(text, rule.Omit, "", 1)
				if after[slot] != want {
					t.Fatalf("unexpected omission at %s: %q", slot, after[slot])
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &Book1{}, Book2: &Book2{}, Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
				t.Fatal(err)
			}
			visible := compactNodeText(parseParentHTML(t, output.String()))
			for _, rule := range source.Slots {
				if rule.Text == rule.Omit && strings.Contains(visible, rule.Omit) {
					t.Fatalf("technical wrapper still printed: %s", rule.Omit)
				}
				if rule.Text != rule.Omit && !strings.Contains(visible, strings.Replace(rule.Text, rule.Omit, "", 1)) {
					t.Fatal("retained parent purpose or contents title missing")
				}
			}
			unchanged, _ := json.Marshal(doc)
			if !bytes.Equal(before, unchanged) || !bytes.Equal(doc.DOCX, isolated.DOCX) {
				t.Fatal("raw document or master bytes changed")
			}
		})
	}
	if count != 40 {
		t.Fatalf("checked %d technical source slots", count)
	}
}

func TestParentTechnicalOmissionsGuardExactSourceAndRuns(t *testing.T) {
	const slot = "master/book1/en/v1/p16"
	const retained = "Book 1 is the child-specific assessment, target, guidance and monitoring companion. It explains what the child needs, what the family should monitor and when professional review is required."
	for _, changed := range []string{"hash", "text"} {
		doc := readerFixture(t, 1, "en")
		if changed == "hash" {
			doc.TemplateSHA256 = "changed"
		} else {
			for _, node := range doc.Nodes {
				if node.Paragraph != nil && node.Paragraph.SourceSlot == slot {
					node.Paragraph.Runs[0].Text += " changed"
				}
			}
		}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var probe bookdocx.ReaderDocument
		if err := json.Unmarshal(data, &probe); err != nil {
			t.Fatal(err)
		}
		if err := prepareParentTechnical(&probe); err == nil || !strings.Contains(err.Error(), "parent technical source changed") {
			t.Fatalf("technical source guard accepted changed %s: %v", changed, err)
		}
		var output bytes.Buffer
		want := "parent technical source changed"
		if changed == "hash" {
			want = "parent Book 1 prose source identity changed"
		}
		if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, Book1SourceContract: Book1SourceLegacyUnbound}); err == nil || !strings.Contains(err.Error(), want) || output.Len() != 0 {
			t.Fatalf("changed %s accepted: %v", changed, err)
		}
	}
	doc := readerFixture(t, 1, "en")
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil && p.SourceSlot == slot {
			text := claimParagraphs(doc)[slot]
			cut := len(retained) + 15
			p.Runs = []bookdocx.Run{{Text: text[:cut], Bold: true}, {Text: text[cut:], Italic: true}}
		}
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Paragraph: &bookdocx.ReaderParagraph{SourceSlot: "unrelated/source", Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Generation principles"}}}}})
	if err := prepareParentTechnical(&doc); err != nil {
		t.Fatal(err)
	}
	if claimParagraphs(doc)[slot] != retained || claimParagraphs(doc)["unrelated/source"] != "Generation principles" {
		t.Fatal("partial omission changed retained or unrelated words")
	}
	for _, node := range doc.Nodes {
		if p := node.Paragraph; p != nil && p.SourceSlot == slot && (!p.Runs[0].Bold || !p.Runs[1].Italic) {
			t.Fatal("retained run formatting changed")
		}
	}
}

func TestParentTechnicalMealSummaryAndLegacyPreserveRecordedContent(t *testing.T) {
	s, set := pairReferenceFixture(t)
	b1, b2 := recordedParentBooks()
	b1.Sections[0].Purpose = "Create child's personalized opening profile"
	b1.Sections[0].Covers = []string{"Child name", "DOB", "age", "sex", "location", "language", "family food pattern", "school/activity context"}
	s.DisplayName = b1.Child.DisplayName
	s.Sex = b1.Child.Sex
	var err error
	s.DateOfBirth, err = time.Parse("2006-01-02", b1.Child.DateOfBirth)
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := s.ToChildProfile(set.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	b1.Child.AgeMonths, b2.Child.AgeMonths = child.AgeMonths, child.AgeMonths
	b1.Child.AgeLabel, b2.Child.AgeLabel = ageLabel(child.AgeMonths), ageLabel(child.AgeMonths)
	b1.Child.Language, b2.Child.Language = "English", "English"
	b1.Metadata.GenerationDate, b2.Metadata.GenerationDate = set.AsOf, set.AsOf
	b1.Letter.Body = []string{"Recorded amount: 12.50 g. Suspected concerns do not establish a diagnosis."}
	card := set.Book2.MealSections[0].Recipes[0]
	card.Title = "Source recipe"
	card.Ingredients = []IngredientLine{{Name: "Amaranth grain", Quantity: "0.30 g"}}
	b2.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{card}}}
	b2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: card.RecipeID, RecipeName: card.Title, Source: card.Source}}}}}
	set.Book1, set.Book2 = b1, b2
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	if len(set.RecipeReferences) != 1 {
		t.Fatal("selected recipe reference is unavailable")
	}
	if err := validateHeldAssembly(s, set.Book1, set.Book2); err != nil {
		t.Fatalf("fixture hold state: %v", err)
	}
	before, _ := json.Marshal([]any{b1, b2})
	bindings := NativeBindings(s, set)
	options := parentFixtureOptions(t, s, set, bindings, 1)
	options.Book1, options.Book2 = &b1, &b2
	doc, err := bookdocx.ReadContent(context.Background(), bindings.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	var native, legacy1, legacy2 bytes.Buffer
	if err := RenderReaderHTML(&native, doc, options); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy1, Kind1, b1.Metadata, b1); err != nil {
		t.Fatal(err)
	}
	if err := RenderHTML(&legacy2, Kind2, b2.Metadata, b2); err != nil {
		t.Fatal(err)
	}
	text := compactNodeText(parseParentHTML(t, native.String()))
	for _, want := range []string{"Breakfast: 1 selected recipes.", "These are selected meal categories, not a timed daily feeding schedule."} {
		if !strings.Contains(text, want) {
			t.Fatalf("lost meal fact or schedule limitation: %s", want)
		}
	}
	for _, output := range []string{native.String(), legacy1.String(), legacy2.String()} {
		if strings.Contains(output, "original IDs") || strings.Contains(output, "stable recipe and beverage codes") || strings.Contains(output, "Editable content and layout framework") {
			t.Fatal("technical navigation printed")
		}
	}
	if !strings.Contains(compactNodeText(parseParentHTML(t, legacy1.String())), b1.Letter.Body[0]) || !strings.Contains(compactNodeText(parseParentHTML(t, legacy2.String())), "0.30 g") {
		t.Fatal("legacy recorded instructions or amounts changed")
	}
	after, _ := json.Marshal([]any{b1, b2})
	if !bytes.Equal(before, after) {
		t.Fatal("source model or recipe IDs changed")
	}
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == "B1-19" {
			node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("See B2-99."))
		}
	}
	native.Reset()
	if err := RenderReaderHTML(&native, doc, options); err == nil || !strings.Contains(err.Error(), `unresolved code "B2-99"`) || native.Len() != 0 {
		t.Fatalf("unknown navigation escaped: %v", err)
	}
}
