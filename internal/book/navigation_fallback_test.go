package book

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func navigationFallbackOrigin(t *testing.T, stored profile.Stored, asOf time.Time, method ...string) RecipeCard {
	t.Helper()
	return navigationFallbackOriginWithTarget(t, stored, asOf, models.EngineResult{ActiveTarget: "NT00", TargetReason: "Recorded target"}, method...)
}

func navigationFallbackOriginWithTarget(t *testing.T, stored profile.Stored, asOf time.Time, target models.EngineResult, method ...string) RecipeCard {
	t.Helper()
	cp, _, err := stored.ToChildProfile(asOf)
	if err != nil {
		t.Fatal(err)
	}
	formats := MarkIDs()
	if len(formats) == 0 {
		t.Fatal("embedded format catalogue is empty")
	}
	raw := aidraft.InventedRecipe{
		Name: "Synthetic snapshot dish", MethodSteps: []string{"Synthetic selected method."}, DishFormatID: formats[0],
		Ingredients: []aidraft.InventedIngredientLine{{IngredientID: "synthetic-ingredient", QuantityG: 10}},
	}
	if len(method) != 0 {
		raw.MethodSteps = method
	}
	if err := validateInventedRecipe(raw, map[string]bool{"synthetic-ingredient": true}, formats); err != nil {
		t.Fatal(err)
	}
	card, err := buildInventedCard(context.Background(), nil, "synthetic-stored-row", "synthetic-import-context", mealCategory{ID: "MC-01", Name: "Breakfast"}, raw,
		[]IngredientLine{{Name: "Synthetic ingredient", Quantity: "10 g"}}, target, cp, formats)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func navigationFallbackFixture(t *testing.T) (profile.Stored, Set) {
	t.Helper()
	stored, set := navigationPreparationFixture(t, "available")
	card := navigationFallbackOrigin(t, stored, set.AsOf)
	card.Number = 1
	set.Book2.MealSections[0].MealCategoryID = card.MealCategoryID
	set.Book2.MealSections[0].Recipes = []RecipeCard{card}
	if err := bindFallbackSelections(&set.Book2, set.ChildID); err != nil {
		t.Fatal(err)
	}
	var err error
	set.RecipeReferences, err = completeNavigationReferences(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_zero_candidates", Result: models.EngineResult{}}}
	set.Book2.FallbackAttempts = []FallbackAttempt{{State: "returned_record", RecipeID: card.RecipeID}}
	set.Book1.Sections = []Section{recipeLinkIndexSection(ChapterRecipeIndex(set.Book2.MealSections))}
	return stored, set
}

func TestNavigationFallbackSnapshotPublicPreparation(t *testing.T) {
	stored, set := navigationFallbackFixture(t)
	card := set.Book2.MealSections[0].Recipes[0]
	identity, key := recipeIdentity(card)
	if key == "" || identity.Source != card.Source || identity.Version != "" || identity.Revision != nil || identity.Snapshot == nil || identity.Snapshot.ImportContext != card.RecipeVersion || identity.Snapshot.Formula != "selected-card-sha256-v1" {
		t.Fatal("selected snapshot was missing or presented as a corpus revision")
	}
	owner := nativeCardOwner(card, "method", 0, card.MethodSteps[0])
	if owner.Source != "selected-recipe-snapshot" || owner.RecipeSource != card.Source || owner.Revision != key {
		t.Fatal("native ownership lost the truthful snapshot origin")
	}
	before, _ := json.Marshal(set)
	prepared, expected := navigationPrepareCurrentPair(t, stored, set)
	if expected.State != "available" || len(expected.References) != 1 {
		t.Fatal("actual selected fallback lost its pair reference")
	}
	for _, result := range prepared {
		if err := validateReaderPreparation(result, set, expected); err != nil {
			t.Fatal(err)
		}
	}
	native := NativeBindings(stored, set)
	if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
		t.Fatal(err)
	}
	signoff, err := native.Book2SignoffExpectation(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	standalone, err := PrepareReader(context.Background(), native.Books[1], ReaderOptions{Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: "en", PairedReferences: &expected, Book2Signoff: signoff})
	if err != nil || len(standalone.HTML) == 0 || len(standalone.PDF) != 0 {
		t.Fatalf("one-book preparation without an expected child ID failed: %v", err)
	}
	var legacy bytes.Buffer
	if err := RenderHTML(&legacy, Kind2, set.Book2.Metadata, set.Book2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(legacy.String(), card.NavigationTarget()) || !strings.Contains(legacy.String(), card.MethodSteps[0]) {
		t.Fatal("public legacy preparation lost selected content or its exact target")
	}
	after, _ := json.Marshal(set)
	if !bytes.Equal(before, after) || set.Book2.selectedDisplay || card.selectedDisplay {
		t.Fatal("display preparation modified the selected source")
	}
	changed := set
	changed.ChildID += "other"
	if err := validateFallbackBook(changed.Book2, &changed.ChildID, false); err == nil {
		t.Fatal("selected content was reassigned to another child")
	}
	changed = set
	changed.Book2.Metadata.GenerationDate = changed.AsOf.Add(time.Hour)
	if err := validateFallbackBook(changed.Book2, nil, false); err == nil {
		t.Fatal("selected content was reassigned to another generation")
	}
	set.Book2.MealSections[0].Recipes[0].selectedSnapshot = nil
	if err := validateReaderPreparation(prepared[0], set, expected); err == nil {
		t.Fatal("preparation seal did not bind private source ownership")
	}
}

func TestNavigationFallbackSnapshotRejectsMutation(t *testing.T) {
	mutations := map[string]func(*RecipeCard){
		"title":          func(c *RecipeCard) { c.Title += " changed" },
		"method":         func(c *RecipeCard) { c.MethodSteps = []string{"Changed method"} },
		"ingredient":     func(c *RecipeCard) { c.Ingredients = []IngredientLine{{Name: "Changed ingredient", Quantity: "20 g"}} },
		"source":         func(c *RecipeCard) { c.Source = "unrecognized-origin" },
		"provider_alias": func(c *RecipeCard) { c.Source = "provider" },
		"import_context": func(c *RecipeCard) { c.RecipeVersion += "changed" },
		"ordinal":        func(c *RecipeCard) { c.Number++ },
		"origin_missing": func(c *RecipeCard) { c.selectedSnapshot = nil },
		"origin_changed": func(c *RecipeCard) {
			copy := *c.selectedSnapshot
			copy.OriginSHA256 = strings.Repeat("0", 64)
			c.selectedSnapshot = &copy
		},
		"mark":         func(c *RecipeCard) { c.Mark = &DishMark{ID: "changed"} },
		"display_flag": func(c *RecipeCard) { c.selectedDisplay = true },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			_, set := navigationFallbackFixture(t)
			mutate(&set.Book2.MealSections[0].Recipes[0])
			if _, err := completeNavigationReferences(set.Book2); err == nil {
				t.Fatal("changed fallback produced a page reference")
			}
			var out bytes.Buffer
			if err := RenderHTML(&out, Kind2, set.Book2.Metadata, set.Book2); err == nil || out.Len() != 0 {
				t.Fatalf("changed source reached public legacy output: %v", err)
			}
			if err := bindFallbackSelections(&set.Book2, set.ChildID); err == nil {
				t.Fatal("mutation or finalized ownership was silently resealed")
			}
		})
	}
}

func TestNavigationFallbackSnapshotOccurrencesAndNewSelection(t *testing.T) {
	stored, set := navigationPreparationFixture(t, "available")
	card := navigationFallbackOrigin(t, stored, set.AsOf)
	first, second := card, card
	first.Number, second.Number = 1, 2
	set.Book2.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{first}}, {Title: "Dinner", Recipes: []RecipeCard{second}}}
	if err := bindFallbackSelections(&set.Book2, set.ChildID); err != nil {
		t.Fatal(err)
	}
	refs, err := completeNavigationReferences(set.Book2)
	if err != nil || len(refs) != 2 || refs[0].Pointer.SourceKey != refs[1].Pointer.SourceKey || refs[0].Pointer.Number == refs[1].Pointer.Number {
		t.Fatalf("repeated selected source lost its distinct occurrences: %v", err)
	}
	set.Book2.RotationPlan = &RotationPlan{Days: []RotationDay{{Meals: map[string]string{"Recorded meal": card.RecipeID}}}}
	rotation, err := set.Book2.NavigationRotation()
	if err != nil || len(rotation.Days[0].References["Recorded meal"]) != 2 {
		t.Fatalf("exact repeated source could not resolve recorded rotation: %v", err)
	}
	set.Book2.MealSections[1].Recipes[0] = set.Book2.MealSections[0].Recipes[0]
	if _, err := completeNavigationReferences(set.Book2); err == nil {
		t.Fatal("duplicate occurrence accepted")
	}
	_, oldSet := navigationPreparationFixture(t, "available")
	oldSet.Book2.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{first}}}
	freshSet := oldSet
	freshSet.AsOf = freshSet.AsOf.Add(time.Hour)
	freshSet.Book1.Metadata.GenerationDate = freshSet.AsOf
	freshSet.Book2.Metadata.GenerationDate = freshSet.AsOf
	if err := bindFallbackSelections(&oldSet.Book2, oldSet.ChildID); err != nil {
		t.Fatal(err)
	}
	if err := bindFallbackSelections(&freshSet.Book2, freshSet.ChildID); err != nil {
		t.Fatal(err)
	}
	oldIdentity, oldKey := recipeIdentity(oldSet.Book2.MealSections[0].Recipes[0])
	newIdentity, newKey := recipeIdentity(freshSet.Book2.MealSections[0].Recipes[0])
	if oldKey == "" || newKey == "" || oldIdentity.Snapshot == nil || newIdentity.Snapshot == nil {
		t.Fatal("selected generation identity is unavailable")
	}
	if oldIdentity.Snapshot.ContentSHA256 != newIdentity.Snapshot.ContentSHA256 || oldIdentity.Snapshot.OriginSHA256 != newIdentity.Snapshot.OriginSHA256 {
		t.Fatal("rebinding the same origin changed its content or provenance")
	}
	if oldKey == newKey || oldIdentity.Snapshot.GenerationSHA256 == newIdentity.Snapshot.GenerationSHA256 {
		t.Fatal("same content in a new generation reused its prior binding")
	}
	if !card.selectedSnapshot.Generation.IsZero() || card.selectedSnapshot.Number != 0 {
		t.Fatal("generation binding mutated the reusable origin")
	}
}

func TestNavigationFallbackDisplayProjectionIsScoped(t *testing.T) {
	stored, set := navigationPreparationFixture(t, "available")
	const reason = `operator-selected marker "iron_deficiency", in target age band`
	card := navigationFallbackOriginWithTarget(t, stored, set.AsOf, models.EngineResult{ActiveTarget: "NT06", TargetReason: reason})
	card.Number = 1
	set.Book2.MealSections[0].Recipes = []RecipeCard{card}
	set.Book2.Child.NutritionTargetReason = reason
	if err := bindFallbackSelections(&set.Book2, set.ChildID); err != nil {
		t.Fatal(err)
	}
	raw := set.Book2
	rawBefore, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	projected := parentLegacyIngredients(parentLegacyTargets(raw), raw.Metadata.Language)
	display, err := bindFallbackLegacyDisplay(raw, projected)
	if err != nil {
		t.Fatal(err)
	}
	b := display.(Book2)
	rawCard, displayCard := raw.MealSections[0].Recipes[0], b.MealSections[0].Recipes[0]
	rawHash, err := selectedCardHash(rawCard)
	if err != nil {
		t.Fatal(err)
	}
	displayHash, err := selectedCardHash(displayCard)
	if err != nil || rawHash == displayHash || rawHash != rawCard.selectedSnapshot.CardSHA256 || displayHash != rawCard.selectedSnapshot.DisplaySHA256 {
		t.Fatalf("approved rewrite did not produce its distinct sealed display digest: %v", err)
	}
	if b.Child.NutritionTargetReason != parentTargetMarkerText(reason) || b.Child.NutritionTargetReason == raw.Child.NutritionTargetReason || displayCard.SelectionReasons[0] != parentTargetMarkerText(rawCard.SelectionReasons[0]) || displayCard.SelectionReasons[0] == rawCard.SelectionReasons[0] {
		t.Fatal("operator-selected marker was not rewritten in both approved fields")
	}
	if _, err := completeNavigationReferences(b); err != nil {
		t.Fatal(err)
	}
	if b.MealSections[0].Recipes[0].NavigationTarget() != raw.MealSections[0].Recipes[0].NavigationTarget() {
		t.Fatal("approved display changed the selected destination")
	}
	if err := validateFallbackBook(b, nil, false); err == nil {
		t.Fatal("display was accepted as original source")
	}
	changed := projected.(Book2)
	changed.MealSections[0].Recipes[0].MethodSteps = []string{"Unrelated display change"}
	if _, err := bindFallbackLegacyDisplay(raw, changed); err == nil {
		t.Fatal("unapproved display mutation was resealed")
	}
	before, err := readerPreparationContext(nil, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	copy := raw
	copy.selectedDisplay = true
	after, err := readerPreparationContext(nil, &copy, nil)
	if err != nil || reflect.DeepEqual(before, after) {
		t.Fatal("preparation context omitted the display boundary")
	}
	rawAfter, err := json.Marshal(raw)
	if err != nil || !bytes.Equal(rawBefore, rawAfter) {
		t.Fatalf("display rewrite or rejected edit changed selected source: %v", err)
	}
}

func TestNavigationFallbackOriginCannotBeReconstructedFromPublicModel(t *testing.T) {
	stored, set := navigationFallbackFixture(t)
	origin := navigationFallbackOrigin(t, stored, set.AsOf)
	origin.Number = 1
	if _, key := recipeIdentity(origin); key != "" {
		t.Fatal("builder origin without a generation became a pair identity")
	}
	origin.MethodSteps = []string{"Changed before final numbering"}
	changed := set.Book2
	changed.MealSections = []MealSection{{Title: "Breakfast", Recipes: []RecipeCard{origin}}}
	if err := bindFallbackSelections(&changed, set.ChildID); err == nil {
		t.Fatal("changed validated origin was bound to a generation")
	}
	encoded, err := json.Marshal(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	var unbound Book2
	if err := json.Unmarshal(encoded, &unbound); err != nil {
		t.Fatal(err)
	}
	if _, err := completeNavigationReferences(unbound); err == nil {
		t.Fatal("public model fields manufactured ownership")
	}
	var out bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&out, Kind2, unbound.Metadata, unbound, Book1SourceLegacyUnbound); err != nil || !strings.Contains(out.String(), unbound.MealSections[0].Recipes[0].MethodSteps[0]) {
		t.Fatalf("explicit legacy-unbound preparation changed its original text behavior: %v", err)
	}
}

func TestNavigationFallbackNativeUnboundPublicModel(t *testing.T) {
	stored, set := navigationFallbackFixture(t)
	set.Book2.SignoffCredits = []CreditRow{{Role: "Director", Name: "Synthetic signatory"}}
	encoded, err := json.Marshal(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	var unbound Book2
	if err := json.Unmarshal(encoded, &unbound); err != nil {
		t.Fatal(err)
	}
	card := unbound.MealSections[0].Recipes[0]
	bindings, err := bookdocx.Bindings(2, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	request := bookdocx.Request{Book: 2, Language: "en", Version: "v1", Modules: map[string]bookdocx.Module{}}
	for _, binding := range bindings.Bindings {
		request.Modules[binding.Code] = bookdocx.Module{Gap: "source gap " + binding.Code}
	}
	request.Modules["B2-09"] = bookdocx.Module{Entries: []bookdocx.Entry{{ID: card.RecipeID, Blocks: []bookdocx.Block{nativeText(card.Title), nativeText(card.MethodSteps[0])}}}}
	request.Modules["B2-56"] = bookdocx.Module{Blocks: nativeSignoff(unbound.Child, unbound.Metadata, unbound.SignoffCredits)}
	content, err := bookdocx.ReadContent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	options := ReaderOptions{Book2: &unbound, Book1SourceContract: Book1SourceLegacyUnbound}
	prepared, err := PrepareReader(context.Background(), request, options)
	if err != nil {
		t.Fatalf("native public-model preparation: %v", err)
	}
	if prepared.preparation != nil || prepared.Navigation != nil || len(prepared.PDF) != 0 {
		t.Fatal("unbound preparation acquired a pair or measured page claim")
	}
	var out bytes.Buffer
	if err := RenderReaderHTML(&out, content, options); err != nil {
		t.Fatalf("native public-model HTML: %v", err)
	}
	for _, html := range []string{string(prepared.HTML), out.String()} {
		if !strings.Contains(html, card.Title) || !strings.Contains(html, card.MethodSteps[0]) {
			t.Fatal("native unbound rendering dropped real recipe text")
		}
	}
	current, expected := navigationPrepareCurrentPair(t, stored, set)
	current[1] = prepared
	if result, _, err := FinalizeReaderPair(context.Background(), set, current, expected, aidraft.Disabled); err == nil || !strings.Contains(err.Error(), "current-source preparation") || !reflect.DeepEqual(result, [2]ReaderResult{}) {
		t.Fatalf("unbound preparation was accepted into a measured pair: %v", err)
	}
	options.Book1SourceContract, options.ExpectedBook, options.ExpectedLanguage = Book1SourceCurrent, 2, "en"
	if _, err := PrepareReader(context.Background(), request, options); err == nil || !strings.Contains(err.Error(), "fallback selected ownership") {
		t.Fatalf("current native public model acquired ownership: %v", err)
	}
	out.Reset()
	if err := RenderReaderHTML(&out, content, options); err == nil || !strings.Contains(err.Error(), "fallback selected ownership") || out.Len() != 0 {
		t.Fatalf("current native public model printed without ownership: %v", err)
	}
	if _, err := RenderReader(context.Background(), request, options); err == nil || !strings.Contains(err.Error(), "fallback selected ownership") {
		t.Fatalf("current public-model print passed its ownership boundary: %v", err)
	}
	options.Book1SourceContract, options.Book2 = Book1SourceLegacyUnbound, &set.Book2
	set.Book2.MealSections[0].Recipes[0].MethodSteps = []string{"Changed after binding"}
	if _, err := PrepareReader(context.Background(), request, options); err == nil || !strings.Contains(err.Error(), "fallback selected content") {
		t.Fatalf("unbound contract ignored existing invalid proof: %v", err)
	}
	out.Reset()
	if err := RenderReaderHTML(&out, content, options); err == nil || !strings.Contains(err.Error(), "fallback selected content") || out.Len() != 0 {
		t.Fatalf("unbound HTML ignored existing invalid proof: %v", err)
	}
	if _, err := RenderReader(context.Background(), request, options); err == nil || !strings.Contains(err.Error(), "fallback selected content") {
		t.Fatalf("unbound print ignored existing invalid proof: %v", err)
	}
	after, err := json.Marshal(unbound)
	if err != nil || !bytes.Equal(encoded, after) {
		t.Fatalf("native unbound rendering changed the public model: %v", err)
	}
}

func TestNavigationFallbackNewContentCannotReuseOldReference(t *testing.T) {
	stored, set := navigationFallbackFixture(t)
	old := set.RecipeReferences[0]
	card := navigationFallbackOrigin(t, stored, set.AsOf, "Synthetic changed stored content.")
	card.Number = 1
	set.Book2.MealSections[0].Recipes = []RecipeCard{card}
	if err := bindFallbackSelections(&set.Book2, set.ChildID); err != nil {
		t.Fatal(err)
	}
	refs, err := completeNavigationReferences(set.Book2)
	if err != nil || len(refs) != 1 || refs[0].Pointer.SourceKey == old.Pointer.SourceKey || refs[0].Identity.Snapshot.ContentSHA256 == old.Identity.Snapshot.ContentSHA256 || refs[0].Identity.Snapshot.GenerationSHA256 != old.Identity.Snapshot.GenerationSHA256 {
		t.Fatalf("new stored content did not receive a distinct selected identity: %v", err)
	}
	documents, manifests := navigationTestPair()
	for i := range manifests {
		manifests[i].PairKey = ""
	}
	if err := freezeNavigationPair(set, documents, &manifests, PairedReferenceExpectation{State: "available"}); err == nil || !strings.Contains(err.Error(), "selected recipe snapshot changed") {
		t.Fatalf("old same-generation reference survived changed selected content: %v", err)
	}
}
