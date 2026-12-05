package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
	"github.com/madamgy/recipie/internal/profile"
)

func copyTestOmissionAuthority(t *testing.T, original, copied any) {
	t.Helper()
	copyModule := func(code string, from, to bookdocx.Module) {
		t.Helper()
		if err := bookdocx.CopyModuleDisplayOmissions(code, from, to); err != nil {
			t.Fatalf("exact fixture copy: %v", err)
		}
	}
	switch from := original.(type) {
	case bookdocx.ReaderDocument:
		to := copied.(bookdocx.ReaderDocument)
		if len(from.Nodes) != len(to.Nodes) {
			t.Fatal("fixture copy changed node count")
		}
		for i, node := range from.Nodes {
			if node.Module != nil {
				if to.Nodes[i].Module == nil || node.Module.Code != to.Nodes[i].Module.Code {
					t.Fatal("fixture copy changed module identity")
				}
				copyModule(node.Module.Code, node.Module.Content, to.Nodes[i].Module.Content)
			}
		}
	case bookdocx.Request:
		to := copied.(bookdocx.Request)
		if len(from.Modules) != len(to.Modules) {
			t.Fatal("fixture copy changed module count")
		}
		for code, module := range from.Modules {
			copyModule(code, module, to.Modules[code])
		}
	default:
		t.Fatal("unsupported fixture copy")
	}
}

func TestGeneratedAbsencePublicRenderers(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, book := range []int{1, 2} {
			t.Run(fmt.Sprintf("book%d/held=%t", book, held), func(t *testing.T) {
				s, set := parentTechnicalSelectedFixture(t)
				set.Book1.Sections = append(set.Book1.Sections,
					dataQualitySection([]dataQualityRow{{Field: "Growth measurement recorded"}, {Field: "Allergy status declared"}}),
					Section{BlockID: "B1-NUTRITION-01", TemplateID: "B1-NUTRITION-01", Title: "Recorded synthetic values", Rows: []Row{{Label: "ZERO", Note: "0"}, {Label: "EXACT", Note: "<0.005 & VALUE>"}}},
					Section{BlockID: "B1-015", TemplateID: "B1-ILLNESS-01", Title: "Synthetic illness", Illness: []IllnessBlock{{ID: "ILL-OMISSION-FIXTURE", Situation: "Synthetic illness situation", SupportiveMessage: " \t", WhatToMonitor: "0.005 ILLNESSVALUE", RedFlags: "SYNTHETIC CAUTION; ILLNESS CAUTION", EngineLimit: "ILLNESS SCOPE"}}},
					Section{BlockID: "B1-012", TemplateID: "B1-DAILY-01", Title: "Synthetic daily guidance", Domains: []DailyDomain{{ID: "DL-OMISSION-FIXTURE", Domain: "Synthetic daily domain", Reference: " \n", Goal: "0 DAILYVALUE", RedFlag: "DAILY CAUTION", Referral: "DAILY REFERRAL", AILimit: "DAILY SCOPE"}}},
				)
				set.Book2.Child.AllergyStatus = allergyStatus(nil, nil)
				set.Book2.HoneyRule = "SYNTHETIC CAUTION"
				card := &set.Book2.MealSections[0].Recipes[0]
				card.Safety = "SYNTHETIC CAUTION"
				card.Meta = []RecipeMeta{{Label: "ZERO", Value: "0"}, {Label: "EXACT", Value: "<0.005 & VALUE>"}}
				if held {
					s.Conditions = []profile.ClinicalCondition{{TriggerField: models.SwallowingConcernField, FlagValue: "Yes"}}
					set = parentFixtureHeldSet(s, set)
				}
				before, _ := json.Marshal(set)
				native := NativeBindings(s, set)
				request := native.Books[book-1]
				raw, _ := json.Marshal(request)
				doc, err := bookdocx.ReadContent(context.Background(), request)
				if err != nil {
					t.Fatal(err)
				}
				options := parentFixtureOptions(t, s, set, native, book)
				var reader, legacy bytes.Buffer
				if err := RenderReaderHTML(&reader, doc, options); err != nil {
					t.Fatal(err)
				}
				kind, meta, model := Kind1, set.Book1.Metadata, any(set.Book1)
				if book == 2 {
					kind, meta, model = Kind2, set.Book2.Metadata, set.Book2
				}
				if err := RenderHTML(&legacy, kind, meta, model); err != nil {
					t.Fatal(err)
				}
				for _, rendered := range []struct{ route, output string }{{"reader", reader.String()}, {"legacy", legacy.String()}} {
					route, output := rendered.route, rendered.output
					visible := compactNodeText(parseParentHTML(t, output))
					for _, absent := range []string{
						"No applicable provider content was assembled", "No applicable provider allergen guide was assembled.",
						"No applicable food-safety SOP was assembled", "No eligible recipe", "No recipes were selected.",
						"Cooked yield and household measures are not recorded.", "Verified recipe nutrition is unavailable.",
						"No recipe-specific storage or reheating rule was recorded", "No active allergy declarations recorded",
						"No explicit selected-recipe category mapping", "Source age range not available.", "Source status not available.",
						observationReferenceGap, observationInputGap, oralGap, dentalRecordGap("B1-42"), dentalRecordGap("B1-45"),
						sleepRecordGap("B1-47"), sleepRecordGap("B1-48"), missingFeedingSafetyGuidance, parentBook1FAQDisplayGap,
						"Human approval fields remain blank.", "The remaining fields are blank for completion.",
					} {
						if strings.Contains(visible, absent) {
							t.Fatalf("%s printed generated absence %q", route, absent)
						}
					}
					if !strings.Contains(visible, "SYNTHETIC CAUTION") {
						t.Errorf("%s lost caution %q", route, "SYNTHETIC CAUTION")
					}
					if got := strings.Contains(visible, models.SwallowingReviewMessage); got != held {
						t.Errorf("%s hold message present = %t, want %t", route, got, held)
					}
					if book == 1 || !held {
						if !strings.Contains(visible, "<0.005 & VALUE>") || strings.Contains(output, "<0.005 & VALUE>") || !strings.Contains(visible, "ZERO") {
							t.Fatalf("%s lost exact values or escaping", route)
						}
					}
					if book == 1 && (!strings.Contains(visible, "Prescription") || !strings.Contains(visible, "Signature") || !strings.Contains(visible, "A. Bowel Movement Record")) {
						t.Fatalf("%s lost intentional forms", route)
					}
					if book == 1 {
						for _, value := range []string{"0.005 ILLNESSVALUE", "ILLNESS CAUTION", "ILLNESS SCOPE", "0 DAILYVALUE", "DAILY CAUTION", "DAILY REFERRAL", "DAILY SCOPE"} {
							if !strings.Contains(visible, value) {
								t.Fatalf("%s lost clinical field or scope %q", route, value)
							}
						}
					}
				}
				after, _ := json.Marshal(set)
				afterRequest, _ := json.Marshal(request)
				if !bytes.Equal(before, after) || !bytes.Equal(raw, afterRequest) || !bytes.Contains(raw, []byte("No applicable provider")) {
					t.Fatal("raw model or source gap changed")
				}
			})
		}
	}
}

func TestGeneratedAbsenceRejectsUnknownIdentity(t *testing.T) {
	const reason = "No applicable provider content was assembled from B1-008 for this child's recorded age and profile."
	_, doc, options := book1ProseFixture(t, false)
	before, _ := json.Marshal(doc)
	sleepBindings := sleepSourceBindings(doc)
	if sleepBindings != [2]bool{true, true} {
		t.Fatalf("fixture lost its raw sleep bindings: %v", sleepBindings)
	}
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	labels, err := newParentLabels(options)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ module, provider string }{{"B1-08", "B1-008"}, {"B1-09", "B1-003"}} {
		reason := "No applicable provider content was assembled from " + tc.provider + " for this child's recorded age and profile."
		if _, err := labels.clean(reason, tc.module); err == nil {
			t.Fatal("fixture did not exercise an absent provider alias")
		}
		for _, document := range []bookdocx.ReaderDocument{doc, prepared} {
			found, recorded := false, false
			for _, node := range document.Nodes {
				if node.Module == nil || node.Module.Code != tc.module {
					continue
				}
				for _, block := range node.Module.Content.Blocks {
					found = found || block.DisplayOmitted() && parentBook2Runs(block.Paragraph.Runs) == reason
				}
			}
			for _, omission := range document.Omissions {
				recorded = recorded || omission.Module == tc.module && omission.Reason == reason
			}
			if !found || !recorded {
				t.Fatal("preparation lost canonical notice authority or exact audit reason")
			}
		}
	}
	var rendered bytes.Buffer
	if err := RenderReaderHTML(&rendered, doc, options); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rendered.String(), "No applicable provider content was assembled") || !strings.Contains(rendered.String(), "Recorded urgent-care warning.") {
		t.Fatal("display retained generated absence or lost neighboring warning")
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) {
		t.Fatal("preparation or rendering changed raw source")
	}
	rendered.Reset()
	if err := renderPreparedParentHTML(&rendered, prepared, options, sleepBindings); err != nil || rendered.Len() == 0 {
		t.Fatalf("unmodified prepared fixture rejected: %v", err)
	}
	rendered.Reset()
	if err := renderPreparedParentHTML(&rendered, prepared, options, [2]bool{}); err == nil || err.Error() != "sleep source bindings changed during preparation" || rendered.Len() != 0 {
		t.Fatalf("missing raw sleep binding missed its earlier guard: %v", err)
	}
	for _, node := range prepared.Nodes {
		if node.Module != nil && node.Module.Code == "B1-08" {
			node.Module.Content.Blocks = append(node.Module.Content.Blocks, nativeText("Recorded warning for B1-UNKNOWN."))
		}
	}
	rendered.Reset()
	if err := renderPreparedParentHTML(&rendered, prepared, options, sleepBindings); err == nil || !strings.Contains(err.Error(), `unresolved code "B1-UNKNOWN"`) || rendered.Len() != 0 {
		t.Fatalf("ordinary text bypassed the parent-label guard: %v", err)
	}
	for _, block := range nativeSection(Section{BlockID: "SYNTHETIC-PROVIDER", Title: "Retained source", Prose: []string{reason}}) {
		if block.DisplayOmitted() {
			t.Fatal("provider prose was mistaken for a generated notice")
		}
	}
	for _, tc := range []struct{ code, reason string }{{"B1-09", reason}, {"B1-08", reason + " Recorded warning."}} {
		block := nativeGapBlock(tc.code, tc.reason)
		if block.DisplayOmitted() {
			t.Fatal("unknown owner or changed paragraph was classified as absent")
		}
		var output strings.Builder
		readerBlocks(&output, []bookdocx.Block{block}, tc.code, readerTestLocale(t, "en"))
		if !strings.Contains(compactNodeText(parseParentHTML(t, output.String())), tc.reason) {
			t.Fatal("unknown content lost")
		}
	}
	for _, change := range []string{"text", "source", "module"} {
		t.Run(change, func(t *testing.T) {
			_, doc, options := book1ProseFixture(t, false)
			block := nativeGapBlock("B1-08", reason)
			code := "B1-08"
			switch change {
			case "text":
				block.Paragraph.Runs[0].Text += " Recorded warning."
			case "source":
				block.Source = "unknown-source"
			case "module":
				code = "B1-60"
			}
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == code {
					node.Module.Content.Blocks = append(node.Module.Content.Blocks, block)
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err == nil || output.Len() != 0 {
				t.Fatal("public renderer accepted forged omission identity")
			}
		})
	}
}

func TestGeneratedAbsenceLocalizationKeepsAuthority(t *testing.T) {
	const reason = "No applicable provider content was assembled from B1-008 for this child's recorded age and profile."
	for _, language := range []string{"bn", "hi"} {
		const mixed = "Source quantities are in grams. No validated household-measure conversion, cooked-yield or serving-count table was supplied."
		native := NativeSet{Books: [2]bookdocx.Request{
			{Language: language, Modules: map[string]bookdocx.Module{"B1-08": {Blocks: []bookdocx.Block{nativeAbsentText("B1-08", reason), nativeText("Ordinary synthetic text.")}}}},
			{Language: language, Modules: map[string]bookdocx.Module{"B2-04": {Blocks: nativeAbsentScope("B2-04", mixed, "Source quantities are in grams.")}}},
		}}
		if err := LocalizeNative(context.Background(), &native, &translateFakeDrafter{transform: strings.ToUpper}); err != nil {
			t.Fatal(err)
		}
		module := native.Books[0].Modules["B1-08"]
		if err := module.ValidateDisplayOmissions("B1-08"); err != nil || !module.Blocks[0].DisplayOmitted() || parentBook2Runs(module.Blocks[0].Paragraph.Runs) != reason {
			t.Fatalf("guarded localization lost omission authority: %v", err)
		}
		if parentBook2Runs(module.Blocks[1].Paragraph.Runs) != "ORDINARY SYNTHETIC TEXT." {
			t.Fatal("ordinary localization did not execute")
		}
		mixedModule := native.Books[1].Modules["B2-04"]
		if err := mixedModule.ValidateDisplayOmissions("B2-04"); err != nil || parentBook2Runs(mixedModule.Blocks[0].Paragraph.Runs) != mixed || parentBook2Runs(mixedModule.Blocks[1].Paragraph.Runs) != "Source quantities are in grams." {
			t.Fatal("localization changed protected source or scope")
		}
		module.Blocks[0].Paragraph.Runs[0].Text = "Changed after localization."
		if err := module.ValidateDisplayOmissions("B1-08"); err == nil {
			t.Fatal("post-localization modification accepted")
		}
		before, _ := json.Marshal(native)
		fake := &translateFakeDrafter{transform: strings.ToUpper}
		if err := LocalizeNative(context.Background(), &native, fake); err == nil || fake.calls != 0 {
			t.Fatal("localization accepted or translated a modified notice")
		}
		after, _ := json.Marshal(native)
		if !bytes.Equal(before, after) {
			t.Fatal("rejected localization changed its input")
		}
	}
}

func TestAbsentPlannerRetainsRequiredSourceChecks(t *testing.T) {
	for _, change := range []string{"none", "gap", "title", "remove"} {
		t.Run(change, func(t *testing.T) {
			_, _, _, doc, options := plannerFullFixture(t, nil, false)
			found := false
			for i, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B1-49" {
					continue
				}
				found = true
				if !node.Module.Content.Suppressed || node.Module.Content.Gap != plannerMissing {
					t.Fatal("empty planner lost raw gap or display suppression")
				}
				switch change {
				case "gap":
					node.Module.Content.Gap = "Changed source gap."
				case "title":
					node.Module.Title[0].Runs[0].Text = "Changed source title."
				case "remove":
					doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
				}
				break
			}
			if !found {
				t.Fatal("required planner destination removed before validation")
			}
			var output bytes.Buffer
			err := RenderReaderHTML(&output, doc, options)
			if change == "none" {
				if err != nil || output.Len() == 0 || strings.Contains(output.String(), plannerMissing) {
					t.Fatalf("empty planner display: %v", err)
				}
			} else if err == nil || output.Len() != 0 {
				t.Fatal("hidden planner bypassed its source guard")
			}
		})
	}
}

func TestCompactNativeEmptyRecipeLabels(t *testing.T) {
	for _, value := range []string{" \n", "0", " 0.005 g "} {
		texture := "\t"
		card := RecipeCard{RecipeID: "SYNTHETIC", Source: "provider", RecipeVersion: "synthetic-v1", Serving: value, TextureServing: &texture, SourceFields: map[string]string{"Nutrient_Gap": " \t"}}
		book := Book2{MealSections: []MealSection{{Recipes: []RecipeCard{card}}}}
		before, _ := json.Marshal(book)
		var output strings.Builder
		readerBlocks(&output, nativeServing(book), "B2-05", readerTestLocale(t, "en"))
		visible := compactNodeText(parseParentHTML(t, output.String()))
		if displayText(value) == "" {
			if visible != card.RecipeID {
				t.Fatal("empty serving lost selected identity or retained an empty field label")
			}
		} else if visible != "SYNTHETIC: "+value {
			t.Fatalf("serving bytes changed: %q", visible)
		}
		output.Reset()
		readerBlocks(&output, nativeRecipe(card, "", 46), "B2-46", readerTestLocale(t, "en"))
		if strings.Contains(output.String(), "Nutrient_Gap:") || !strings.Contains(output.String(), "Source estimates have no validated ingredient equivalence") {
			t.Fatal("blank nutrition label retained or source qualification lost")
		}
		after, _ := json.Marshal(book)
		if !bytes.Equal(before, after) {
			t.Fatal("serving source changed")
		}
	}
}

func TestGeneratedNoticePublicReaderRejectsOccurrenceDrift(t *testing.T) {
	const reason = "Verified recipe nutrition is unavailable. Source estimates have no validated ingredient equivalence and are not presented as verified nutrition."
	for _, change := range []string{"notice-text", "notice-source", "entry", "source-key", "copied-proof", "scope-missing", "scope-text", "scope-moved"} {
		t.Run(change, func(t *testing.T) {
			s, set := parentTechnicalSelectedFixture(t)
			native := NativeBindings(s, set)
			request := native.Books[1]
			options := parentFixtureOptions(t, s, set, native, 2)
			doc, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			var positive bytes.Buffer
			if err := RenderReaderHTML(&positive, doc, options); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(positive.String(), "Verified recipe nutrition is unavailable.") || !strings.Contains(positive.String(), "Source estimates have no validated ingredient equivalence") {
				t.Fatal("positive scope control changed")
			}
			mutate := func(module *bookdocx.Module) {
				t.Helper()
				if len(module.Entries) != 1 {
					t.Fatal("fixture entry missing")
				}
				entry := &module.Entries[0]
				for i := range entry.Blocks {
					block := &entry.Blocks[i]
					if block.Paragraph == nil || parentBook2Runs(block.Paragraph.Runs) != reason {
						continue
					}
					if !block.DisplayOmitted() || i+1 == len(entry.Blocks) || !entry.Blocks[i+1].ProtectedNotice() {
						t.Fatal("fixture lacks bound mixed notice")
					}
					switch change {
					case "notice-text":
						block.Paragraph.Runs[0].Text += " Recorded warning."
					case "notice-source":
						block.Source = "changed-source"
					case "entry":
						entry.ID = "ANOTHER-ENTRY"
					case "source-key":
						entry.SourceKey = "another-source-revision"
					case "copied-proof":
						other := nativeNoticeBlocks(bookdocx.NoticeOwner{Module: "B2-09", EntryID: "ANOTHER-ENTRY", SourceKey: "another-source-revision"}, "", reason)
						entry.Blocks[i], entry.Blocks[i+1] = other[0], other[1]
					case "scope-missing":
						entry.Blocks = append(entry.Blocks[:i+1], entry.Blocks[i+2:]...)
					case "scope-text":
						entry.Blocks[i+1].Paragraph.Runs[0].Text = "Changed clinical scope."
					case "scope-moved":
						entry.Blocks[i+1], entry.Blocks[i+2] = entry.Blocks[i+2], entry.Blocks[i+1]
					}
					return
				}
				t.Fatal("fixture notice missing")
			}
			module := request.Modules["B2-09"]
			mutate(&module)
			request.Modules["B2-09"] = module
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B2-09" {
					mutate(&node.Module.Content)
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err == nil || output.Len() != 0 {
				t.Fatal("HTML renderer accepted changed notice authority")
			}
			result, err := RenderReader(context.Background(), request, options)
			if err == nil || !fixedGuidanceNoResult(result) {
				t.Fatal("public reader accepted changed notice authority")
			}
		})
	}
}

func TestGeneratedNoticePreparedProjectionAndRawAudit(t *testing.T) {
	const reason = "No eligible recipe serving or texture was selected for this child."
	s, set := parentTechnicalSelectedFixture(t)
	native := NativeBindings(s, set)
	options := parentFixtureOptions(t, s, set, native, 2)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(doc)
	raw := rawReaderSnapshot(doc)
	prepared, err := PrepareParentReader(doc, options)
	if err != nil {
		t.Fatal(err)
	}
	checkAudit := func(document bookdocx.ReaderDocument) {
		t.Helper()
		module, record := false, false
		for _, node := range document.Nodes {
			if node.Module != nil && node.Module.Code == "B2-05" {
				for _, block := range node.Module.Content.Blocks {
					module = module || block.DisplayOmitted() && parentBook2Runs(block.Paragraph.Runs) == reason
				}
			}
		}
		for _, omission := range document.Omissions {
			record = record || omission.Module == "B2-05" && omission.Reason == reason
		}
		if !module || !record {
			t.Fatal("returned raw module or exact audit reason lost")
		}
	}
	checkAudit(raw)
	checkAudit(prepared)
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, options); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), reason) || strings.Contains(output.String(), `data-slot="B2-05"`) || strings.Contains(output.String(), `data-module="B2-05"`) {
		t.Fatal("display retained its absence notice or repeated serving list")
	}
	if len(doc.RecipeReferences) == 0 {
		t.Fatal("selected recipe positive control is empty")
	}
	for _, ref := range doc.RecipeReferences {
		if strings.Count(output.String(), readerPairReturn(ref)) != 1 || !strings.Contains(output.String(), fmt.Sprintf(`id="selected-recipe-%d"><h2>%s</h2>`, ref.Number, html.EscapeString(ref.Title))) {
			t.Fatal("selected card title or its exact source-qualified return occurrence was lost")
		}
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) {
		t.Fatal("public rendering changed raw source")
	}
	for _, node := range prepared.Nodes {
		if node.Module == nil || node.Module.Code != "B2-09" {
			continue
		}
		for i := range node.Module.Content.Entries[0].Blocks {
			block := &node.Module.Content.Entries[0].Blocks[i]
			if block.ProtectedNotice() && !block.DisplayOmitted() {
				block.Paragraph.Runs[0].Text += " Changed after preparation."
			}
		}
	}
	output.Reset()
	if err := renderPreparedParentHTML(&output, prepared, options, [2]bool{}); err == nil || output.Len() != 0 {
		t.Fatal("prepared mutation acquired display authority")
	}
	checkAudit(raw)
}
