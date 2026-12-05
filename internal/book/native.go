package book

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

type NativeSet struct {
	recipeHold                *models.RecipeHold
	pairedReferences          PairedReferenceExpectation
	Books                     [2]bookdocx.Request
	Omissions                 [2][]string
	SourceLocales             map[string]*casesource.Locale
	fallback                  *nativeFallbackContext
	book2SignoffCount         int
	book2SignoffOriginalHash  string
	book2SignoffLocalizedHash string
	internalReferences        map[string]nativeInternalReference
}

func nativeText(text string) bookdocx.Block {
	return bookdocx.Block{Paragraph: &bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: text}}}}
}

func nativeTable(rows ...[]string) bookdocx.Block {
	return bookdocx.Block{Table: &bookdocx.Table{Rows: rows}}
}

func nativeClinicalTable(rows ...[]string) bookdocx.Block {
	block := nativeTable(rows...)
	block.Table.Header = true
	return block
}

func nativeFields(rows ...[]string) bookdocx.Block {
	return bookdocx.Block{Table: &bookdocx.Table{Rows: rows, KeyValue: true}}
}

func nativeSourceLanguage(b Book2) (Book2, map[string]*casesource.Locale) {
	locales := map[string]*casesource.Locale{}
	if b.Metadata.Language != "bn" {
		return b, locales
	}
	b.MealSections = append([]MealSection(nil), b.MealSections...)
	for mi := range b.MealSections {
		meal := &b.MealSections[mi]
		meal.Recipes = append([]RecipeCard(nil), meal.Recipes...)
		for ri := range meal.Recipes {
			r := &meal.Recipes[ri]
			l := r.SourceLocale
			if l == nil || r.SourceRevision == nil || l.Source != *r.SourceRevision || l.Language != "bn" {
				continue
			}
			if err := l.Validate(casesource.Recipe{CandidateID: r.SourceCandidateID, Citation: *r.SourceRevision, Fields: r.SourceFields}); err != nil {
				continue
			}
			r.Ingredients = append([]IngredientLine(nil), r.Ingredients...)
			for _, text := range l.Texts {
				switch text.Field {
				case "title":
					r.Title = text.Text
				case "method":
					r.MethodSteps = []string{text.Presented()}
				case "safety":
					r.Safety = text.Text
				case "ingredient":
					for i := range r.Ingredients {
						if r.Ingredients[i].SourceOrdinal == text.Ordinal {
							r.Ingredients[i].Name = text.Text
						}
					}
				}
			}
			locales[r.RecipeID] = l
		}
	}
	return b, locales
}

// NativeBindings reads one assembled set; no module performs recipe selection.
func NativeBindings(s profile.Stored, set Set) NativeSet {
	set = heldSet(s, set)
	n := NativeSet{recipeHold: set.Book1.RecipeHold, Books: [2]bookdocx.Request{
		{Book: 1, Language: set.Book1.Metadata.Language, Version: "v1", Modules: map[string]bookdocx.Module{}},
		{Book: 2, Language: set.Book2.Metadata.Language, Version: "v1", Modules: map[string]bookdocx.Module{}},
	}}
	n.fallback = nativeNewContext(s, set)
	set.Book2, n.SourceLocales = nativeSourceLanguage(set.Book2)
	put := func(book, module int, blocks ...bookdocx.Block) {
		n.Books[book-1].Modules[fmt.Sprintf("B%d-%02d", book, module)] = bookdocx.Module{Blocks: blocks}
	}
	gap := func(book, module int, reason string) {
		key := fmt.Sprintf("B%d-%02d", book, module)
		n.Books[book-1].Modules[key] = bookdocx.Module{Gap: reason}
	}
	partial := func(book, module int, reason string, scope ...string) {
		key := fmt.Sprintf("B%d-%02d", book, module)
		m := n.Books[book-1].Modules[key]
		if m.Gap != "" {
			n.Omissions[book-1] = append(n.Omissions[book-1], key+": "+m.Gap)
			m.Blocks = append(m.Blocks, nativeGapBlock(key, m.Gap))
			m.Gap = ""
		}
		if len(scope) > 0 {
			m.Blocks = append(m.Blocks, nativeAbsentScope(key, reason, scope[0])...)
		} else {
			m.Blocks = append(m.Blocks, nativeGapBlocks(key, reason)...)
		}
		n.Books[book-1].Modules[key] = m
		n.Omissions[book-1] = append(n.Omissions[book-1], key+": "+reason)
	}
	sections := map[string]Section{}
	boundSections := map[string]bool{}
	for _, sec := range set.Book1.Sections {
		sections[sec.BlockID] = sec
	}
	provider := func(module int, ids ...string) {
		var blocks []bookdocx.Block
		for _, id := range ids {
			if module == 40 && (id == "B1-017" && !toiletMedicalConstipationProviderEligible(set.Book1) || id == "B1-024" && !set.Book1.BedWettingSelected) {
				boundSections[id] = true
				continue
			}
			if sec, ok := sections[id]; ok {
				boundSections[id] = true
				if module == 37 || module == 38 || module == 41 || module == 40 && id == "B1-024" {
					sec = toiletMedicalProviderSection(sec)
				}
				part := nativeSection(sec)
				n.nativeOwnSection(module, sec, part, len(blocks))
				blocks = append(blocks, part...)
			}
		}
		if len(blocks) == 0 {
			gap(1, module, "No applicable provider content was assembled from "+strings.Join(ids, ", ")+" for this child's recorded age and profile.")
		} else {
			put(1, module, blocks...)
		}
	}
	identity := nativeFields([]string{"Name", s.DisplayName}, []string{"Date of birth", set.Book1.Child.DateOfBirth}, []string{"Age in completed months", strconv.Itoa(set.Book1.Child.AgeMonths)}, []string{"Recorded language", s.LanguageID}, []string{"Region", s.RegionCulture}, []string{"Generated", set.AsOf.UTC().Format("2006-01-02")})
	put(1, 1, identity)
	put(2, 1, identity)
	put(1, 2, nativeText(s.DisplayName), nativeText(strings.Join(set.Book1.Letter.Body, "\n\n")))
	index := nativeRecipeIndex(set.Book2.MealSections, nil)
	put(1, 3, index...)
	put(1, 4, nativeText("Book1 uses modules B1-01 through B1-63. Book2 uses modules B2-01 through B2-56. Its selected-recipe index is in B2-03; the same recipe IDs are listed in B1-03."))
	partial(1, 4, "Final module page numbers are not recorded; use the fixed module codes and recipe IDs for cross-references.")
	clinical := [][]string{{"Recorded field", "Recorded value", "Class"}}
	for _, c := range s.Conditions {
		clinical = append(clinical, []string{c.TriggerField, c.FlagValue, c.Class})
	}
	if len(clinical) > 1 {
		history := nativeClinicalTable(clinical...)
		put(1, 5, history)
		put(1, 52, history)
		put(1, 60, history)
	} else {
		gap(1, 5, "No birth or medical history was recorded in this profile.")
		gap(1, 52, "No chronic-condition or specialist treatment plan was recorded.")
		gap(1, 60, "No structured clinical-history, medicine, laboratory-result or visit-record fields were supplied.")
	}
	if len(clinical) > 1 {
		partial(1, 5, "Birth details, medical reports and medicine records are not collected by this profile.")
		partial(1, 52, "Recorded flags are not a specialist plan. No structured clinician-authored diet, fluid or treatment plan was recorded.")
		partial(1, 60, "Structured medicine doses, laboratory results and appointment dates are not recorded.")
	}
	foodRows := [][]string{{"Diet", s.DietType}}
	if s.Vegan {
		foodRows = append(foodRows, []string{"Vegan declaration", "Yes"})
	}
	foodRows = append(foodRows, []string{"Region", s.RegionCulture}, []string{"Cuisine", s.CuisineCode}, []string{"Religious restriction", s.ReligiousRestriction}, []string{"Budget band", s.BudgetBand})
	food := nativeFields(foodRows...)
	put(1, 6, food)
	put(2, 2, food)
	profileModule := n.Books[1].Modules["B2-02"]
	profileModule.Blocks = append(profileModule.Blocks, nativeFields([]string{"Age at generation", set.Book2.Child.AgeLabel}, []string{"Food practice", set.Book2.Child.FoodPractice}, []string{"Allergy status", displayAllergyStatus(set.Book2.Child.AllergyStatus)}))
	for _, warning := range []string{set.Book2.Child.AllergenScreeningWarning, set.Book2.Child.SuspectedAllergenWarning} {
		if warning != "" {
			profileModule.Blocks = append(profileModule.Blocks, nativeScreeningWarning(warning)...)
		}
	}
	if reason := set.Book2.Child.NutritionTargetReason; reason != "" {
		profileModule.Blocks = append(profileModule.Blocks, nativeText(reason))
	}
	n.Books[1].Modules["B2-02"] = profileModule
	provider(7, "B1-018")
	allergyModule := n.Books[0].Modules["B1-07"]
	for _, warning := range []string{set.Book1.Child.AllergenScreeningWarning, set.Book1.Child.SuspectedAllergenWarning} {
		if warning != "" {
			allergyModule.Blocks = append(allergyModule.Blocks, nativeScreeningWarning(warning)...)
		}
	}
	n.Books[0].Modules["B1-07"] = allergyModule
	provider(8, "B1-008")
	partial(1, 8, "No swallowing assessment, aspiration clearance or prescribed IDDSI level is recorded.")
	provider(9, "B1-003")
	n.nativeCalculatedGrowth(set.Book1)
	boundSections[calculatedGrowthID] = true
	n.nativeWHOCharts(s)
	provider(11, "B1-003")
	partial(1, 11, "Entered scores and interpretations remain recorded values. Derived WHO results appear separately in the growth assessment. No growth-trend interpretation is calculated.")
	n.nativeRecordedGrowthPlan(s.GrowthPlan)
	boundSections[recordedGrowthPlanID] = true
	provider(13, "B1-003")
	provider(14, "B1-NUTRITION-01")
	partial(1, 14, "Provider target actions are guidance. No individual calorie or macronutrient prescription is recorded.")
	provider(15, "B1-NUTRITION-01")
	partial(1, 15, "No child-specific micronutrient dose or calculated deficiency is recorded.")
	provider(16, "B1-005")
	partial(1, 16, "No individualized daily fluid volume or fibre target is recorded.")
	put(1, 17, nativeGapBlocks("B1-17", "Selected recipes retain their source serving grams in Book 2's recipe cards. Household-measure conversions, cooked yields and child-specific portion prescriptions are unavailable.")...)
	gap(1, 18, "No measured food-intake record and approved numerical nutrient targets are available for an intake-gap calculation.")
	var meals []bookdocx.Block
	for _, section := range set.Book2.MealSections {
		if len(section.Recipes) == 0 {
			continue
		}
		meals = append(meals, nativeText(section.Title+": "+strconv.Itoa(len(section.Recipes))+" selected recipes."))
	}
	put(1, 19, meals...)
	partial(1, 19, "These are selected meal categories, not a timed daily feeding schedule. No clock times were recorded.")
	gap(1, 20, "No approved seven-day assignment of these selected recipes to dates or meals was supplied.")
	gap(1, 21, "No four-week rotation, repetition limits or dated meal assignments were supplied.")
	put(1, 22, nativeRecipeIndexAt(set.Book2.MealSections, []string{"School Tiffin"}, "B1-22")...)
	partial(1, 22, "Travel and festival plans are not recorded; school-tiffin entries appear only when selected from their source meal category.")
	gap(1, 23, "No child-specific water volume or drinking schedule was recorded.")
	gap(1, 24, "No approved beverage schedule or beverage-master collection was supplied.")
	provider(25, "B1-005")
	partial(1, 25, "No individual milk-volume prescription or validated milk-substitution mapping was supplied.")
	provider(26, "B1-008")
	provider(27, "B1-008", "B1-027")
	provider(28, "B1-007")
	provider(29, "B1-007", "B1-019")
	provider(30, "B1-007")
	provider(31, "B1-014")
	provider(32, "B1-011")
	provider(33, "B1-012")
	provider(34, "B1-029")
	provider(35, "B1-029")
	provider(36, "B1-028")
	provider(37, "B1-023")
	provider(38, "B1-023")
	gap(1, 39, "No dated stool, urine or toilet observations were recorded. Observation cells remain blank.")
	provider(40, "B1-017", "B1-024")
	provider(41, "B1-023")
	gap(1, 42, "No tooth-eruption observations or dental chart were recorded.")
	provider(43, "B1-026")
	provider(44, "B1-026")
	gap(1, 45, "No dental visit date, examination result or next appointment was supplied.")
	provider(46, "B1-026")
	provider(47, "B1-025")
	provider(48, "B1-025")
	gap(1, 49, plannerScheduleGap)
	provider(50, "B1-015", "B1-016")
	provider(51, "B1-NUTRITION-01")
	provider(53, "B1-016")
	provider(54, "B1-012", "B1-018")
	provider(55, "B1-009")
	partial(1, 55, "This is the provider's reference schedule. No administered vaccination dates, doses or clinician catch-up plan were recorded.")
	provider(56, "B1-010")
	safety := nativeSafety(set.Book2)
	put(1, 57, safety...)
	provider(58, "B1-018")
	if set.Book1.FoodRefusalSelected {
		provider(59, "B1-019", "B1-020", "B1-021", "B1-031")
	} else {
		provider(59, "B1-020", "B1-021", "B1-031")
	}
	gap(1, 61, "The supplied fixed FAQ questions have no approved answer master. Answer cells remain blank.")
	gap(1, 62, "No parent questions or consultation notes were recorded. Writing areas remain blank.")
	provider(63, "B1-022")
	partial(1, 63, "Template version v1; generation date "+set.AsOf.UTC().Format("2006-01-02")+". Printed names are not signatures. Human approval fields remain blank.", "Template version v1; generation date "+set.AsOf.UTC().Format("2006-01-02")+". Printed names are not signatures.")
	put(2, 3, nativeRecipeIndexAt(set.Book2.MealSections, nil, "B2-03")...)
	put(2, 4, nativeAbsentScope("B2-04", "Source quantities are in grams. No validated household-measure conversion, cooked-yield or serving-count table was supplied.", "Source quantities are in grams.")...)
	n.Omissions[1] = append(n.Omissions[1], "B2-04: Source quantities are in grams. No validated household-measure conversion, cooked-yield or serving-count table was supplied.")
	put(2, 5, nativeServing(set.Book2)...)
	providerSafety := nativeSection(sections["B1-018"])
	if len(providerSafety) > 0 {
		put(2, 6, providerSafety...)
		n.nativeOwnBlocks(nativeModulePath(2, "B2-06"), providerSafety, 0, nativeFallbackOwner{Source: "provider-section/B1-018", Revision: nativeContentHash(providerSafety), Field: "B1-018"}, true)
	} else {
		gap(2, 6, "No applicable provider allergen guide was assembled.")
	}
	partial(2, 6, "Source allergen tags are retained per recipe. No validated ingredient-substitution crosswalk was supplied.")
	put(2, 7, nativeSafetyAt(set.Book2, "B2-07")...)
	put(2, 8, nativeFeedingSafety(set.Book2)...)
	for _, pair := range []struct {
		module int
		meals  []string
	}{{9, []string{"Breakfast"}}, {10, []string{"Mid-morning"}}, {11, []string{"Lunch"}}, {12, []string{"School Tiffin"}}, {13, []string{"Evening snack", "Snack"}}, {14, []string{"Dinner"}}} {
		var entries []bookdocx.Entry
		for _, meal := range set.Book2.MealSections {
			match := false
			for _, title := range pair.meals {
				if strings.EqualFold(title, meal.Title) {
					match = true
				}
			}
			if !match {
				continue
			}
			for _, card := range meal.Recipes {
				owner := fmt.Sprintf("B2-%02d", pair.module)
				blocks := nativeRecipeAt(card, meal.Title, 43, owner)
				for module := 44; module <= 48; module++ {
					section := nativeRecipeAt(card, meal.Title, module, owner)[1:]
					if len(section) > 0 {
						role := fmt.Sprintf("recipe-section-%d", module)
						if section[0].ProtectedNotice() {
							var err error
							section[0], err = bookdocx.WithGeneratedNoticeRole(section[0], role)
							if err != nil {
								panic(err)
							}
						} else {
							section[0].Role = role
						}
					}
					blocks = append(blocks, section...)
				}
				n.nativeOwnRecipe(fmt.Sprintf("B2-%02d", pair.module), len(entries), card, meal.Title)
				_, sourceKey := recipeIdentity(card)
				entries = append(entries, bookdocx.Entry{ID: card.RecipeID, SourceKey: sourceKey, Blocks: blocks})
			}
		}
		if len(entries) == 0 {
			gap(2, pair.module, "No eligible recipe was selected from the source meal categories "+strings.Join(pair.meals, ", ")+" for this child.")
		} else {
			n.Books[1].Modules[fmt.Sprintf("B2-%02d", pair.module)] = bookdocx.Module{Entries: entries}
		}
	}
	gap(2, 15, "No selected recipe has a mapped dessert, festival or travel-use category. Meal names alone do not establish those uses.")
	for module, category := range map[int]string{16: "rice, cereal or millet", 17: "dal, pulse or soy", 18: "vegetable or fruit", 19: "milk or milk alternative", 20: "egg", 21: "fish", 22: "chicken or mutton"} {
		gap(2, module, "Selected source ingredients have no verified "+category+" group crosswalk. Their original names and occurrence IDs remain in modules B2-44 and B2-54.")
	}
	for module, target := range map[int]string{23: "growth or energy", 24: "protein", 25: "iron", 26: "calcium or bone", 27: "fibre or bowel", 29: "fever or poor intake", 30: "diarrhoea or vomiting", 31: "constipation"} {
		gap(2, module, "No explicit selected-recipe category mapping for "+target+" has been recorded. Ingredient names and unverified nutrient estimates are not used to infer that category.")
	}
	put(2, 28, nativeServingAt(set.Book2, "B2-28")...)
	partial(2, 28, "A source texture is not confirmation of this child's self-feeding or swallowing readiness.")
	gap(2, 32, "Post-vaccination source cases require previously tolerated foods and a recorded feeding assessment; these prerequisites are not present in the current profile.")
	var modifications []bookdocx.Block
	for _, meal := range set.Book2.MealSections {
		for _, card := range meal.Recipes {
			if card.ModificationNote != nil {
				modifications = append(modifications, recipeOccurrenceBlock(nativeText(card.RecipeID), card), nativeText(card.ModificationNote.Text))
			}
		}
	}
	if len(modifications) > 0 {
		put(2, 33, modifications...)
	} else {
		put(2, 33, nativeAbsentScope("B2-33", "No applicable provider-backed recipe modification was assembled. No specialist plan is inferred from source case numbers.", "No specialist plan is inferred from source case numbers.")...)
		n.Omissions[1] = append(n.Omissions[1], "B2-33: No applicable provider-backed recipe modification was assembled. No specialist plan is inferred from source case numbers.")
	}
	gap(2, 34, "No validated allergy-specific ingredient substitutions or replacement quantities were supplied.")
	for module, subject := range nativeBeverageSubjects() {
		gap(2, module, fmt.Sprintf("No eligible selected beverage records or dedicated source master support %q.", subject))
	}
	put(2, 43, nativeText("Each complete recipe entry in B2-09 through B2-14 carries its original ID, source, meal category, region and source review status. Immutable revision locators are in B2-56; B2-03 indexes exactly the same selected IDs."))
	put(2, 44, nativeText("Ingredient occurrence ordinals, raw source IDs, names and decimal gram quantities are printed once in each complete meal entry. B2-54 indexes those ingredients by the same recipe IDs. No household measures or cooked yields are inferred."))
	put(2, 45, nativeText("The complete source preparation method and recorded preparation/cooking minutes appear in each meal entry. Steps are not shortened or replaced. Recipe IDs and meal locations are indexed in B2-03."))
	put(2, 46, nativeText("Each meal entry includes recorded derived nutrition where available, with its formula, ingredient-mass basis and verified coverage. Source case estimates have no verified ingredient crosswalk and retain an explicit nutrition gap. No nutrient values are inferred from ingredient names."))
	put(2, 47, nativeText("Source safety, age, diet, allergen, clinical and review fields are retained with each complete meal entry. Selection does not turn a source review flag into approval. Unsupported conditional prerequisites exclude affected source recipes before ranking; their precise gaps are reported with this generation."))
	put(2, 48, nativeAbsentScope("B2-48", "Each complete meal entry carries its source serving and recipe-specific storage rule when recorded. An absent per-recipe storage rule is identified there; general provider handling guidance is in B2-07.", "Each complete meal entry carries its source serving and recipe-specific storage rule when recorded. General provider handling guidance is in B2-07.")...)
	gap(2, 49, "No validated substitution table or equivalent quantities were supplied for the selected recipes.")
	gap(2, 50, "No approved seven-day recipe schedule was recorded. The selected-recipe index does not assign days.")
	gap(2, 51, "No approved four-week recipe rotation or repetition policy was supplied.")
	gap(2, 52, "No approved beverage rotation or dated beverage schedule was supplied.")
	gap(2, 53, "No dated acceptance, exposure or reaction observations were supplied. Tracking cells remain blank.")
	put(2, 54, nativeIngredientIndex(set.Book2)...)
	n.nativeOwnIngredientIndex(set.Book2)
	gap(2, 55, "The supplied fixed FAQ questions have no approved answer master. Answer cells remain blank.")
	put(2, 56, nativeSources(set.Book2, &n)...)
	if set.Book1.Metadata.PrescriptionPhoto != nil {
		partial(1, 60, "The supplied prescription scan follows the template pages as a separately numbered annex in this Book1. Its clinical content is retained as uploaded; the template's prescription and signature blanks remain blank.", "The supplied prescription scan follows the template pages as a separately numbered annex in this Book1. Its clinical content is retained as uploaded.")
	}
	additionalSlots := map[string]int{
		"B1-001": 1, "B1-002": 62, "B1-006": 19, "B1-013": 13,
		"B1-030": 35, "B1-032": 49, "B1-CONNECT-01": 35,
		"B1-FOODGROUPS-01": 14, "B1-DATAQUALITY-01": 60,
		"B1-WHYFIT-01": 6, "B1-RECIPEINDEX-01": 3,
	}
	for _, sec := range set.Book1.Sections {
		if boundSections[sec.BlockID] {
			continue
		}
		slot, ok := additionalSlots[sec.BlockID]
		if !ok {
			// Retain an unfamiliar assembled section for review instead of dropping it.
			slot = 63
			n.Omissions[0] = append(n.Omissions[0], sec.BlockID+": no dedicated module; retained in B1-63 for review.")
		}
		key := fmt.Sprintf("B1-%02d", slot)
		module := n.Books[0].Modules[key]
		if module.Gap != "" {
			module.Blocks = append(module.Blocks, nativeGapBlock(key, module.Gap))
			module.Gap = ""
		}
		blocks := nativeSection(sec)
		n.nativeOwnSection(slot, sec, blocks, len(module.Blocks))
		module.Blocks = append(module.Blocks, blocks...)
		n.Books[0].Modules[key] = module
	}
	for _, form := range []struct {
		book, slot int
		blocks     []bookdocx.Block
	}{
		{1, 60, nativePrescription(set.Book1)},
		{1, 63, nativeSignoff(set.Book1.Child, set.Book1.Metadata, set.Book1.SignoffCredits)},
		{2, 56, nativeSignoff(set.Book2.Child, set.Book2.Metadata, set.Book2.SignoffCredits)},
	} {
		if len(form.blocks) == 0 {
			continue
		}
		key := fmt.Sprintf("B%d-%02d", form.book, form.slot)
		module := n.Books[form.book-1].Modules[key]
		if module.Gap != "" {
			module.Blocks = append(module.Blocks, nativeGapBlock(key, module.Gap))
			module.Gap = ""
		}
		n.nativeOwnBlocks(nativeModulePath(form.book, key), form.blocks, len(module.Blocks), nativeFallbackOwner{Source: "assembled-form", Revision: nativeContentHash(form.blocks), Field: key}, true)
		for i, block := range form.blocks {
			if block.Role != "signoff-table" || block.Table == nil || len(block.Table.Rows) < 2 || len(block.Table.Rows[1]) == 0 {
				continue
			}
			name := block.Table.Rows[1][0]
			if name == "" {
				continue
			}
			path := fmt.Sprintf("%s/Blocks/%d/Table/Rows/1/0", nativeModulePath(form.book, key), len(module.Blocks)+i)
			binding := n.fallback.Bindings[path]
			binding.Identity = &nativeIdentitySpan{0, len(name), name, true}
			n.fallback.Bindings[path] = binding
		}
		module.Blocks = append(module.Blocks, form.blocks...)
		n.Books[form.book-1].Modules[key] = module
	}
	n.nativeResponsiveSource(set)
	n.nativeGrowthLog()
	n.nativeDentalSource(set)
	n.nativeOralCareForms(set)
	n.nativeSwallowingGuidance(s.HasRecordedSwallowingConcern())
	n.nativeFeedingCueGuidance(s, set)
	n.nativeFixedMealtimeSource(set.Book1.FoodRefusalSelected)
	n.nativeSleepForms()
	n.nativeFixedDailyGuidance()
	n.nativeToiletMedicalForms(set.Book1)
	n.nativePlanner(set.Book1)
	n.nativeBook1SafetySource()
	n.nativeObservationSource()
	applyNativeRecipeHold(set, &n)
	n.nativeFixedGuidance(set)
	n.suppressAbsentModules()
	n.nativeCaptureBindings(s, set)
	n.captureInternalReferences()
	n.nativeBook1SafetyOwnership()
	bindRecipeReferences(&n, set)
	n.book2SignoffCount = len(nativeSignoff(set.Book2.Child, set.Book2.Metadata, set.Book2.SignoffCredits))
	blocks := n.Books[1].Modules["B2-56"].Blocks
	if len(blocks) >= n.book2SignoffCount {
		n.book2SignoffOriginalHash = nativeObjectHash(blocks[len(blocks)-n.book2SignoffCount:])
	}
	return n
}

func nativeRecipeIndex(meals []MealSection, titles []string) []bookdocx.Block {
	return nativeRecipeIndexAt(meals, titles, "B1-03")
}

func nativeRecipeIndexAt(meals []MealSection, titles []string, code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	for _, meal := range meals {
		include := titles == nil
		for _, title := range titles {
			if strings.EqualFold(meal.Title, title) {
				include = true
			}
		}
		if !include {
			continue
		}
		for _, r := range meal.Recipes {
			blocks = append(blocks, recipeOccurrenceBlock(nativeText(strings.Join(displayTexts([]string{r.RecipeID, fmt.Sprintf("%d. %s", r.Number, r.Title), meal.Title, r.Serving}), " | ")), r))
		}
	}
	if len(blocks) == 0 {
		return []bookdocx.Block{nativeAbsentText(code, "No eligible recipe was selected in this meal category for this child.")}
	}
	return blocks
}

func nativeSection(s Section) []bookdocx.Block {
	s = parentSectionContext(s)
	var visible bool
	s, visible = compactSection(s)
	var b []bookdocx.Block
	if s.BlockID == "" || !visible {
		return b
	}
	b = append(b, nativeText(s.BlockID+": "+s.Title))
	for _, text := range []string{s.Subtitle, s.Purpose} {
		if text != "" {
			body := nativeText(text)
			body.Role = "intro-body"
			b = append(b, body)
		}
	}
	if len(b) > 1 {
		b[0].Role = "intro-heading"
	}
	for _, text := range s.Covers {
		if text != "" {
			b = append(b, nativeText(text))
		}
	}
	for _, text := range s.Prose {
		b = append(b, nativeText(text))
	}
	rows := nativeSectionRows(s)
	if s.BlockID == "B1-003" && len(b) == 1 && len(rows) == 1 && rows[0].Table != nil && rows[0].Table.Writable && len(rows[0].Table.Rows) > 0 && len(rows[0].Table.Rows[0]) == 7 {
		b[0].Role, rows[0].Role = "writing-heading", "writing-table"
	}
	b = append(b, rows...)
	for _, r := range s.Domains {
		b = append(b, nativeText(r.ID+": "+r.Domain), nativeTable([]string{r.Reference, r.Goal, r.RedFlag, r.Referral, r.AILimit}))
		b[len(b)-2].Role = "domain-heading"
		b[len(b)-1].Role = "domain"
		if r.AgeContext != "" {
			b = append(b, nativeText(r.AgeContext))
		}
		b = append(b, nativeWritingTable([]string{"Where this child is now"}, nil, 1))
		if r.Tracker != nil {
			b = append(b, nativeTracker(*r.Tracker)...)
		}
	}
	for _, r := range s.Illness {
		b = append(b, nativeText(r.ID+": "+r.Situation), nativeTable([]string{r.SupportiveMessage, r.WhatToMonitor, r.RedFlags, r.EngineLimit}))
	}
	if s.Stage != nil && s.Stage.Current != nil {
		r := s.Stage.Current
		heading := nativeText(r.StageCode + ": " + r.StageName)
		table := nativeFields([]string{"Milk", r.MilkContext}, []string{"Food", r.ComplementaryFood}, []string{"Texture", r.TextureMinimum}, []string{"Progression", r.TextureProgression}, []string{"Self-feeding", r.SelfFeeding}, []string{"Responsive feeding", r.ResponsiveFeeding}, []string{"Quantity rule", r.QuantityRule}, []string{"Safety", r.HardExclusion}, []string{"Source status", r.ReviewStatus})
		heading.Role, table.Role = "stage-heading", "stage-table"
		stageBlocks := append([]bookdocx.Block{heading, table}, nativeStageDetails(s)...)
		b = append(b, nativeHeldStage(s, stageBlocks)...)
	}
	if s.Safety != nil {
		if confirmed := displayTexts(s.Safety.Confirmed); len(confirmed) > 0 {
			b = append(b, nativeText("Confirmed: "+strings.Join(confirmed, ", ")))
		}
		if suspected := displayTexts(s.Safety.Suspected); len(suspected) > 0 {
			b = append(b, nativeText("Suspected: "+strings.Join(suspected, ", ")))
		}
		for _, r := range s.Safety.Rules {
			b = append(b, nativeTable([]string{r.Label, r.Reference, r.Note}))
		}
		for _, r := range s.Safety.Choking {
			b = append(b, nativeTable([]string{r.Food, r.Risk, r.Rule, r.AgeFor}))
		}
		if s.Safety.ReactionLog != nil {
			b = append(b, nativeTracker(*s.Safety.ReactionLog)...)
		}
	}
	for _, r := range s.Refs {
		b = append(b, nativeTable([]string{r.SourceID, r.Authority, r.Reference, r.URL, r.Limitation, r.Status}))
		if displayText(r.Topic) != "" || displayText(r.HowUsed) != "" {
			b = append(b, nativeText(r.SourceID), nativeFields([]string{"Topic", r.Topic}, []string{"How it is used", r.HowUsed}))
		}
	}
	for _, t := range s.Trackers {
		b = append(b, nativeTracker(t)...)
	}
	for _, chapter := range s.RecipeLinkIndex {
		table := nativeTable([]string{fmt.Sprintf("%02d %s", chapter.ChapterNumber, chapter.Title), fmt.Sprintf("Recipes %d-%d (%d)", chapter.FirstRecipeNumber, chapter.LastRecipeNumber, chapter.RecipeCount), strings.Join(chapter.RecipeIDs, ", ")})
		var occurrences []bookdocx.RecipeOccurrence
		for _, ref := range chapter.References {
			occurrences = append(occurrences, referenceOccurrence(ref))
		}
		if len(occurrences) != len(chapter.RecipeIDs) {
			for _, id := range chapter.RecipeIDs {
				occurrences = append(occurrences, missingRecipeOccurrence(id))
			}
		}
		if len(occurrences) > 0 {
			table.Table.RecipeOccurrences = map[int][]bookdocx.RecipeOccurrence{0: occurrences}
		}
		b = append(b, table)
	}
	if s.Callout != nil {
		b = append(b, nativeText(s.Callout.Heading), nativeText(s.Callout.Body))
		role := "note"
		if s.Callout.Severity == "warning" {
			role = "warning"
		}
		b[len(b)-2].Role, b[len(b)-1].Role = role+"-heading", role+"-body"
	}
	if s.DoctorApproachNote != nil {
		b = append(b, nativeText("Note: what to discuss with your doctor"), nativeText(s.DoctorApproachNote.Text))
	}
	return nativeHeldSection(s, b)
}

func nativeSafety(b Book2) []bookdocx.Block {
	return nativeSafetyAt(b, "B1-57")
}

func nativeSafetyAt(b Book2, code string) []bookdocx.Block {
	out := []bookdocx.Block{
		nativeText("Food-safety practice behind every recipe in this book, drawn from the provider's own safety standard operating procedures. Most of the rules below trace to two named public-health frameworks: the World Health Organization's \"Five Keys to Food Safety\" (keep clean, separate raw and cooked, cook thoroughly, keep food at safe temperatures, use safe water and raw materials), and CDC food-safety guidance for preparing food for young children."),
		nativeText("The general practice behind these rules"),
		nativeText("Whatever you are cooking, the same handful of habits do most of the work: wash your hands and surfaces before you start; keep raw meat, fish and eggs away from food that is ready to eat; cook food through rather than leaving any part underdone; do not leave prepared food sitting at room temperature for long; and use water you would drink yourself. The specific rules below are how those habits apply to this book's recipes."),
	}
	if b.RecipeHold != nil {
		for i := range out {
			parentBook2Replace(&out[i].Paragraph.Runs, heldSafetyText(parentBook2Runs(out[i].Paragraph.Runs)))
		}
	}
	for _, s := range b.SafetySOP {
		out = append(out, nativeTable([]string{s.SOPID, s.Area, s.Rule, s.Status}, []string{s.EvidenceTitle, s.EvidenceAuthority, s.EvidenceYear, s.SourceURL}))
		out[len(out)-1].Role = "safety-record"
	}
	if len(b.SafetySOP) == 0 {
		out = append(out, nativeAbsentText(code, "No applicable food-safety SOP was assembled from the provider corpus."))
	}
	return out
}

func nativeServing(b Book2) []bookdocx.Block {
	return nativeServingAt(b, "B2-05")
}

func nativeServingAt(b Book2, code string) []bookdocx.Block {
	var blocks []bookdocx.Block
	hasValues := false
	for _, m := range b.MealSections {
		for _, r := range m.Recipes {
			texture := ""
			if r.TextureServing != nil {
				texture = *r.TextureServing
			}
			values := displayTexts([]string{r.Serving, displayLabel("source texture: ", texture)})
			text := r.RecipeID
			if len(values) > 0 {
				hasValues = true
				text += ": " + strings.Join(values, "; ")
			}
			blocks = append(blocks, recipeOccurrenceBlock(nativeText(text), r))
		}
	}
	if !hasValues {
		blocks = append(blocks, nativeAbsentText(code, "No eligible recipe serving or texture was selected for this child."))
	}
	return blocks
}

func nativeRecipe(r RecipeCard, meal string, module int) []bookdocx.Block {
	return nativeRecipeAt(r, meal, module, fmt.Sprintf("B2-%02d", module))
}

func nativeRecipeAt(r RecipeCard, meal string, module int, code string) []bookdocx.Block {
	_, sourceKey := recipeIdentity(r)
	owner := bookdocx.NoticeOwner{Module: code, EntryID: r.RecipeID, SourceKey: sourceKey}
	notice := func(text string) []bookdocx.Block {
		if sourceKey == "" {
			return []bookdocx.Block{nativeText(text)}
		}
		return nativeNoticeBlocks(owner, "", text)
	}
	b := []bookdocx.Block{nativeText(fmt.Sprintf("%d. %s [%s]", r.Number, r.Title, r.RecipeID))}
	switch module {
	case 43:
		b = append(b, nativeText(strings.Join(displayTexts([]string{displayLabel("Meal: ", meal), displayLabel("region: ", r.RegionCulture)}), "; ")), nativeLabeledText("Source: ", r.Source), nativeLabeledText("Source review status: ", r.ReviewStatus), nativeText("Immutable revision and source locator: B2-56, "+r.RecipeID))
		for _, meta := range r.Meta {
			b = append(b, nativeFields([]string{meta.Label, meta.Value}))
		}
	case 44:
		for i, v := range r.Ingredients {
			ordinal := v.SourceOrdinal
			if ordinal == 0 {
				ordinal = i + 1
			}
			id := ""
			if v.SourceID != "" {
				id = " [" + v.SourceID + "]"
			}
			block := nativeText(fmt.Sprintf("%d. %s%s: %s", ordinal, v.Name, id, v.Quantity))
			if v.Bengali != "" {
				block.Paragraph.Runs = append(block.Paragraph.Runs, bookdocx.Run{Text: "\n" + v.Bengali})
			}
			b = append(b, block)
		}
		if strings.TrimSpace(r.Serving) != "" {
			b = append(b, nativeText("Source serving: "+r.Serving))
		}
		b = append(b, notice("Cooked yield and household measures are not recorded.")...)
	case 45:
		for _, step := range r.MethodSteps {
			b = append(b, nativeText(step))
		}
		if r.PrepTimeMinutes != nil {
			b = append(b, nativeText("Preparation minutes: "+strconv.Itoa(*r.PrepTimeMinutes)))
		}
		if r.CookTimeMinutes != nil {
			b = append(b, nativeText("Cooking minutes: "+strconv.Itoa(*r.CookTimeMinutes)))
		}
	case 46:
		if gap := r.SourceFields["Nutrient_Gap"]; displayText(gap) != "" {
			b = append(b, nativeText("Nutrient_Gap: "+gap))
		}
		if r.Nutrition == nil {
			b = append(b, notice("Verified recipe nutrition is unavailable. Source estimates have no validated ingredient equivalence and are not presented as verified nutrition.")...)
		} else {
			n := r.Nutrition
			b = append(b, nativeFields([]string{"Energy kcal", n.EnergyKcal}, []string{"Protein g", n.ProteinG}, []string{"Iron mg", n.IronMg}, []string{"Calcium mg", n.CalciumMg}, []string{"Ingredient mass basis", n.BasisG}, []string{"Verified ingredient mass coverage", strconv.FormatFloat(n.Coverage, 'f', -1, 64)}, []string{"Derived formula", n.Formula}))
			coverage := n.CoveragePct
			if n.FullyVerified {
				coverage = 100
			}
			b = append(b, nativeFields([]string{"IFCT-verified by mass", strconv.Itoa(coverage) + "%"}))
		}
	case 47:
		b = append(b, nativeText(r.Safety), nativeLabeledText("Source review status: ", r.ReviewStatus))
		if r.ModificationNote != nil && displayText(r.ModificationNote.Text) != "" {
			b = append(b, nativeText("Feeding note"), nativeText(r.ModificationNote.Text))
		}
		if reasons := displayTexts(r.SelectionReasons); len(reasons) > 0 {
			heading := nativeText("Chosen because")
			heading.Role = "recipe-reason-heading"
			b = append(b, heading)
			for _, reason := range reasons {
				b = append(b, nativeText(reason))
			}
		}
		if tags := displayTexts(r.NutritionTags); len(tags) > 0 {
			heading := nativeText("Source recipe information")
			heading.Role = "recipe-reason-heading"
			b = append(b, heading)
			for _, tag := range tags {
				b = append(b, nativeText(tag))
			}
		}
		if r.SourcePolicy != nil {
			b = append(b, nativeLabeledText("Ingredient-backed allergen codes: ", strings.Join(displayTexts(r.SourcePolicy.AllergenCodes), "; ")), nativeText("Derived source contract: "+r.SourcePolicy.Version+"; provenance in B2-56."))
		}
		for _, key := range []string{"Min_Age_Months", "Max_Age_Months", "Diet_Type", "Allergen_Tags", "Clinical_Tag", "Growth_Target", "Texture", "Book1_Use", "Book2_Use", "AI_Adaptation_Rule"} {
			if v := r.SourceFields[key]; displayText(v) != "" {
				if key == "Book2_Use" && r.SourceRevision != nil {
					source := casesource.Recipe{CandidateID: r.SourceCandidateID, Citation: *r.SourceRevision, Fields: r.SourceFields}
					v = source.PresentationText(key, "en", v)
				}
				b = append(b, nativeText(key+": "+v))
			}
		}
	case 48:
		if strings.TrimSpace(r.Serving) != "" {
			b = append(b, nativeText("Source serving: "+r.Serving))
		}
		if displayText(r.StorageRule) != "" {
			b = append(b, nativeText(r.StorageRule))
		} else {
			b = append(b, notice("No recipe-specific storage or reheating rule was recorded; general provider SOPs are listed in B2-07.")...)
		}
		b = append(b, nativeWritingHeading("When you cooked this", nativeWritingTable([]string{"Tried on", "Amount accepted", "Response", "Parent note"}, nil, 2))...)
	}
	return b
}

func nativeIngredientIndex(b Book2) []bookdocx.Block {
	var blocks []bookdocx.Block
	type occurrenceIndex struct {
		name, id    string
		refs        []string
		occurrences []bookdocx.RecipeOccurrence
	}
	index := map[string]*occurrenceIndex{}
	var keys []string
	for _, meal := range b.MealSections {
		for _, r := range meal.Recipes {
			for i, v := range r.Ingredients {
				ordinal := v.SourceOrdinal
				if ordinal == 0 {
					ordinal = i + 1
				}
				key := v.SourceID + "\x00" + v.Name
				if index[key] == nil {
					index[key] = &occurrenceIndex{name: v.Name, id: v.SourceID}
					keys = append(keys, key)
				}
				index[key].refs = append(index[key].refs, fmt.Sprintf("%s (%d)", r.RecipeID, ordinal))
				index[key].occurrences = append(index[key].occurrences, recipeOccurrence(r))
			}
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry := index[key]
		label := entry.name
		if displayText(entry.id) != "" {
			label += " [" + entry.id + "]"
		}
		block := nativeText(label + ": " + strings.Join(entry.refs, ", "))
		block.RecipeOccurrences = uniqueRecipeOccurrences(entry.occurrences)
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		blocks = append(blocks, nativeAbsentText("B2-54", "No eligible recipes were selected; the ingredient index is empty."))
	}
	return blocks
}

func nativeSources(b Book2, n *NativeSet) []bookdocx.Block {
	var out []bookdocx.Block
	seen := map[string]bool{}
	archives, members := map[string]bool{}, map[string]bool{}
	for _, meal := range b.MealSections {
		for _, r := range meal.Recipes {
			if seen[r.RecipeID] {
				continue
			}
			seen[r.RecipeID] = true
			start := len(out)
			out = append(out, nativeText(r.RecipeID), nativeLabeledText("Source: ", r.Source), nativeLabeledText("Source review status: ", r.ReviewStatus))
			out[start].Role = "provenance-heading"
			if p := r.SourcePolicy; p != nil {
				out = append(out, nativeText("Policy contract SHA256: "+p.ContractSHA256))
				for _, a := range p.TextAmendments {
					out = append(out, nativeText(fmt.Sprintf("Display amendment: %s (%s); %s!%s; raw SHA256 %s; byte %d: %s -> %s. %s", a.Field, a.Language, a.Sheet, a.Cell, a.RawSHA256, a.ByteOffset, a.Before, a.After, a.Basis)))
				}
				for _, evidence := range p.AllergenEvidence {
					if ref := evidence.Reference; ref != nil {
						out = append(out, nativeText(fmt.Sprintf("%s; ordinal %d; %s; %s row %d; reference SHA256 %s", evidence.Code, evidence.Ordinal, ref.File, ref.Sheet, ref.Row, ref.SHA256)))
					}
				}
			}
			if c := r.SourceRevision; c != nil {
				if !archives[c.ArchiveSHA256] {
					out = append(out, nativeText("Archive SHA256: "+c.ArchiveSHA256))
					archives[c.ArchiveSHA256] = true
				}
				if !members[c.MemberSHA256] {
					out = append(out, nativeText("Workbook: "+c.Workbook), nativeText("Member SHA256: "+c.MemberSHA256))
					members[c.MemberSHA256] = true
				}
				out = append(out, nativeText(fmt.Sprintf("Case %d; %s row %d; workbook %s", c.Case, c.Sheet, c.Row, c.Workbook)))
			} else {
				out = append(out, nativeLabeledText("Revision: ", r.RecipeVersion))
			}
			keys := make([]string, 0, len(r.SourceFields))
			for k := range r.SourceFields {
				if strings.Contains(k, "Status") || strings.Contains(k, "Quality") {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, nativeFields([]string{k, r.SourceFields[k]}))
			}
			original := n.fallback.Cards[r.RecipeID]
			n.nativeOwnBlocks(nativeModulePath(2, "B2-56"), out[start:], start, nativeCardOwner(original, "source-provenance", 0, nativeObjectHash(original.SourceFields)), false)
		}
	}
	if len(out) == 0 {
		out = append(out, nativeAbsentScope("B2-56", "No recipes were selected. No recipe-source approval is implied.", "No recipe-source approval is implied.")...)
	}
	return out
}
