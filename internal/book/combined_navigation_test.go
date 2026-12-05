package book

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"reflect"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
)

func TestCombinedNavigationVisibleScopeKeepsSourceSlots(t *testing.T) {
	doc := combinedOmissionDocument()
	absence := "No birth or medical history was recorded in this profile."
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-05", Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeAbsentText("B1-05", absence)}}}})
	doc.Omissions = []bookdocx.Omission{{Module: "B1-19", Reason: absentScopeParagraphs["B1-19"][0].Source}, {Module: "B1-05", Reason: absence}}
	before, _ := json.Marshal(doc)
	visible, err := navigationDisplayDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]*bookdocx.ReaderModule{}
	for _, node := range visible.Nodes {
		modules[node.Module.Code] = node.Module
	}
	purpose, slots, err := navigationPurposeCoverage(bookdocx.ContentsPart{Modules: []string{"B1-05", "B1-19"}}, modules)
	if err != nil || purpose != navigationScopeSources["B1-19"] || !reflect.DeepEqual(slots, []string{"B1-19.output.blocks/1"}) {
		t.Fatalf("visible scope lost its original slot: %q %v %v", purpose, slots, err)
	}
	labels, err := newParentLabels(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	display, err := projectReaderNotices(doc, labels)
	if err != nil {
		t.Fatal(err)
	}
	var rendered strings.Builder
	readerBlocks(&rendered, display.Nodes[0].Module.Content.Blocks, "B1-19", nil)
	body := `<section id="B1-19"><h3>Selected meals</h3><table><tbody>` + rendered.String() + `</tbody></table></section>`
	nav := navigationDocument{Contents: []navigationContents{{Purpose: purpose, PurposeSlots: slots}}}
	bound, err := bindNativeNavigationPurposes([]byte(body), nav, doc)
	if err != nil || bound.Contents[0].Purpose != purpose || !reflect.DeepEqual(bound.Contents[0].PurposeSlots, slots) {
		t.Fatalf("rendered scope binding: %v", err)
	}
	if strings.Contains(body, "No clock times were recorded.") || strings.Contains(body, absence) {
		t.Fatal("raw absence returned to the visible page")
	}
	for _, damaged := range []string{strings.ReplaceAll(body, purpose, "Changed scope"), body + body} {
		if _, err := bindNativeNavigationPurposes([]byte(damaged), nav, doc); err == nil {
			t.Fatal("missing or ambiguous rendered scope accepted")
		}
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !doc.Nodes[0].Module.Content.Blocks[0].DisplayOmitted() || len(doc.Omissions) != 2 {
		t.Fatal("navigation changed raw source, audit or private proof")
	}
}

func TestCombinedPreparedPairNavigation(t *testing.T) {
	for _, state := range []string{"available", "none_selected", "held"} {
		t.Run(state, func(t *testing.T) {
			stored, set := navigationPreparationFixture(t, state)
			stored.GrowthPlan = &profile.GrowthPlan{Target: "0", TargetDate: "2026-12-31", Plan: "Recorded 0.005 <unit>", RecordedBy: "Synthetic author", Source: "Source ID"}
			set.Book1.Sections = insertRecordedGrowthPlan(set.Book1.Sections, stored.GrowthPlan)
			_, _, upload := navigationPrescriptionFixture(t)
			photo := *upload.Metadata.PrescriptionPhoto
			photo.Caption = "Scan #123 <recorded> & R-9"
			set.Book1.Metadata.PrescriptionPhoto = &photo
			prepared, expected := navigationPrepareCurrentPair(t, stored, set)
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, PairedReferences: &expected}
			for i, result := range prepared {
				before, _ := json.Marshal(result.PreparedDocument)
				nav, err := nativeNavigation(*result.PreparedDocument, options)
				if err != nil {
					t.Fatal(err)
				}
				nav, err = bindNativeNavigationPurposes(result.HTML, nav, *result.PreparedDocument, options)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 && state == "held" {
					combinedHeldNavigationIdentity(t, result, options)
				}
				for _, paired := range []bool{false, true} {
					body, err := applyNavigationOccurrences(result.HTML, *result.PreparedDocument, paired, options)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := applyNativeNavigationMode(body, nav, paired); err != nil {
						t.Fatal(err)
					}
				}
				if i == 0 {
					for _, row := range recordedGrowthPlanSection(stored.GrowthPlan).Rows {
						recordedPlanCell(t, string(result.HTML), row.Label, row.Note)
					}
					if state != "held" {
						found := false
						for _, entry := range nav.Contents {
							if strings.Contains(entry.Purpose, navigationScopeSources["B1-19"]) {
								found = true
							}
							if strings.Contains(entry.Purpose, "No clock times were recorded.") {
								t.Fatal("navigation restored the hidden absence sentence")
							}
						}
						if !found || !bytes.Contains(before, []byte("No clock times were recorded.")) {
							t.Fatal("visible scope or raw audit notice was lost")
						}
					}
					body, err := applyNavigationOccurrences(result.HTML, *result.PreparedDocument, true, options)
					if err != nil {
						t.Fatal(err)
					}
					body, err = applyNativeNavigation(body, nav)
					if err != nil {
						t.Fatal(err)
					}
					rawNotice := combinedPrescriptionScopeAudit(t, result, body)
					if state == "available" {
						combinedPrescriptionScopeRejections(t, body, nav, set.Book1, rawNotice)
					}
					body, _, omissions, err := appendNavigationPrescription(context.Background(), body, nav, set.Book1, aidraft.Disabled)
					if err != nil || len(omissions) != 0 {
						t.Fatalf("combined caption annex: %v, omissions=%v", err, omissions)
					}
					labels, err := newParentLabels(options)
					if err != nil {
						t.Fatal(err)
					}
					if err := validateNavigationPrescriptionHTML(body, labels, &photo); err != nil {
						t.Fatal(err)
					}
					if validateParentHTML(body, labels) == nil {
						t.Fatal("caption fixture did not exercise the ordinary prose guard")
					}
					if err := validateNavigationPrescriptionHTML(bytes.Replace(body, []byte("Scan #123"), []byte("Scan #124"), 1), labels, &photo); err == nil {
						t.Fatal("combined caption boundary accepted a changed upload caption")
					}
				}
				after, _ := json.Marshal(result.PreparedDocument)
				if !bytes.Equal(before, after) {
					t.Fatal("navigation modified prepared audit")
				}
				if err := validateReaderPreparation(result, set, expected); err != nil {
					t.Fatal(err)
				}
				if i == 1 {
					combinedBook2PurposeControls(t, prepared, set, expected, state, nav)
				}
			}
		})
	}
}

func TestCombinedOccurrenceCompaction(t *testing.T) {
	_, set := pairReferenceFixture(t)
	ref := set.RecipeReferences[0].Pointer
	occurrence := referenceOccurrence(ref)
	for _, layout := range []string{"fields", "long_fields", "empty_reference_value", "stacked_header", "identity_only", "writing"} {
		t.Run(layout, func(t *testing.T) {
			table := bookdocx.Table{KeyValue: true, Rows: [][]string{{"Absent field", " \t"}, {"Recorded field", "0.005"}}, RecipeOccurrences: map[int][]bookdocx.RecipeOccurrence{1: {occurrence}}}
			switch layout {
			case "long_fields":
				table.Rows[1][1] = strings.Repeat("Recorded wording. ", 100)
			case "empty_reference_value":
				table.Rows[1][1] = ""
			case "stacked_header", "identity_only":
				table.KeyValue, table.Header = false, true
				table.Rows = [][]string{{"Item", "Field", "Reference", "Note"}, {"Synthetic selected recipe", "", "", ""}}
				if layout == "stacked_header" {
					table.Rows[1][1] = "Recorded value"
				}
			case "writing":
				table.KeyValue, table.Header, table.Writable = false, true, true
				table.Rows = [][]string{{"Meal", "Dish", "Note"}, {"Synthetic meal", "Synthetic selected recipe", ""}}
			}
			before, _ := json.Marshal(table)
			block := bookdocx.Block{Table: &table}
			doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}, RecipeReferences: []bookdocx.RecipeReference{ref}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-05", Content: bookdocx.Module{Blocks: []bookdocx.Block{block}}}}}}
			body := []byte(readerTable(table))
			if _, err := applyNavigationOccurrences(body, doc, true); err != nil {
				t.Fatalf("compacted occurrence: %v", err)
			}
			if table.KeyValue && strings.Contains(string(body), "Absent field") {
				t.Fatal("unpopulated field remained visible")
			}
			if layout == "writing" && !strings.Contains(string(body), "write-line") {
				t.Fatal("intentional writing field was lost")
			}
			if _, err := applyNavigationOccurrences(bytes.ReplaceAll(body, []byte(readerOccurrenceMarker([]bookdocx.RecipeOccurrence{occurrence})), nil), doc, true); err == nil {
				t.Fatal("lost selected occurrence was accepted")
			}
			after, _ := json.Marshal(table)
			if !bytes.Equal(before, after) {
				t.Fatal("compaction changed source rows or occurrence ownership")
			}
		})
	}
}

func TestCombinedServingReferencesKeepAbsenceAudit(t *testing.T) {
	_, set := pairReferenceFixture(t)
	ref := set.RecipeReferences[0].Pointer
	blocks := nativeServing(set.Book2)
	if len(blocks) != 2 || !blocks[1].DisplayOmitted() || !reflect.DeepEqual(blocks[0].RecipeOccurrences, []bookdocx.RecipeOccurrence{referenceOccurrence(ref)}) {
		t.Fatal("absent values lost the selected occurrence or its raw absence notice")
	}
	doc := bookdocx.ReaderDocument{Document: bookdocx.Document{Book: 2}, RecipeReferences: []bookdocx.RecipeReference{ref}, Nodes: []bookdocx.ReaderNode{{Module: &bookdocx.ReaderModule{Code: "B2-05", Content: bookdocx.Module{Blocks: blocks}}}}}
	before, _ := json.Marshal(doc)
	var rendered strings.Builder
	readerBlocks(&rendered, blocks, "B2-05", nil)
	body := []byte("<table><tbody>" + rendered.String() + "</tbody></table>")
	if result, err := applyNavigationOccurrences(body, doc, true); err == nil || err.Error() != "rendered recipe reference is outside its source projection" || len(result) != 0 {
		t.Fatalf("unprojected list was accepted or rejected by another guard: %v", err)
	}
	visible := projectRecipeLists(doc)
	rendered.Reset()
	readerBlocks(&rendered, visible.Nodes[0].Module.Content.Blocks, "B2-05", nil)
	body = []byte("<table><tbody>" + rendered.String() + "</tbody></table>")
	if _, err := applyNavigationOccurrences(body, doc, true); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"No eligible recipe", "source texture:", "data-navigation-occurrences", `data-slot="B2-05"`} {
		if strings.Contains(rendered.String(), forbidden) {
			t.Fatalf("projected serving list retained %q", forbidden)
		}
	}
	after, _ := json.Marshal(doc)
	if !bytes.Equal(before, after) || !blocks[1].DisplayOmitted() || !reflect.DeepEqual(blocks[0].RecipeOccurrences, []bookdocx.RecipeOccurrence{referenceOccurrence(ref)}) {
		t.Fatal("projection changed the raw absence audit or source-qualified occurrence")
	}
}

func TestCombinedRecordedPlanConstructorsKeepExactFields(t *testing.T) {
	p := &profile.GrowthPlan{Target: "0", TargetDate: "2026-12-31", Plan: "Recorded 0.005 <unit>", RecordedBy: "Synthetic author", Source: "Source ID"}
	b1, b2 := recordedParentBooks()
	b1.Sections = insertRecordedGrowthPlan(b1.Sections, p)
	native := NativeBindings(profile.Stored{GrowthPlan: p}, Set{Book1: b1, Book2: b2})
	options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
	labels, err := newParentLabels(options)
	if err != nil {
		t.Fatal(err)
	}
	for _, blocks := range [][]bookdocx.Block{native.Books[0].Modules["B1-12"].Blocks, nativeSectionRows(recordedGrowthPlanSection(p))} {
		if len(blocks) != 1 || blocks[0].Table == nil || !blocks[0].Table.KeyValue {
			t.Fatal("recorded-plan constructor lost explicit field metadata")
		}
		if err := validateParentRecordedTable(blocks[0].Table, labels, "B1-12"); err != nil {
			t.Fatal(err)
		}
		for i, row := range recordedGrowthPlanSection(p).Rows {
			if !reflect.DeepEqual(blocks[0].Table.Rows[i], []string{row.Label, row.Note}) {
				t.Fatal("recorded value changed during construction")
			}
		}
	}
	var legacy bytes.Buffer
	if err := RenderHTMLWithBook1SourceContract(&legacy, Kind1, b1.Metadata, b1, Book1SourceLegacyUnbound); err != nil {
		t.Fatal(err)
	}
	for _, row := range recordedGrowthPlanSection(p).Rows {
		recordedPlanCell(t, legacy.String(), row.Label, row.Note)
	}
	p.Source = "B1-UNKNOWN"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	b1.Sections = []Section{recordedGrowthPlanSection(p)}
	if _, err := newParentLabels(ReaderOptions{Book1: &b1}); err == nil {
		t.Fatal("recorded-value bypass accepted an unresolved source code")
	}
}

func combinedPrescriptionScopeAudit(t *testing.T, result ReaderResult, body []byte) string {
	t.Helper()
	notice, err := bookdocx.NewGeneratedNotice("notice-101", bookdocx.NoticeOwner{Module: "B1-60"})
	if err != nil || len(notice) != 2 {
		t.Fatalf("canonical prescription notice: %v", err)
	}
	raw := parentBook2Runs(notice[0].Paragraph.Runs)
	scope := parentBook2Runs(notice[1].Paragraph.Runs)
	if scope != navigationPrescriptionScope || raw == scope {
		t.Fatal("navigation scope differs from the canonical protected scope")
	}
	for _, doc := range []*bookdocx.ReaderDocument{result.RawDocument, result.PreparedDocument} {
		owners, pairs := 0, 0
		for _, node := range doc.Nodes {
			if node.Module == nil || node.Module.Code != "B1-60" {
				continue
			}
			owners++
			module := node.Module.Content
			if err := module.ValidateDisplayOmissions("B1-60"); err != nil {
				t.Fatal(err)
			}
			for i, block := range module.Blocks {
				if block.Paragraph == nil || parentBook2Runs(block.Paragraph.Runs) != raw {
					continue
				}
				if !block.DisplayOmitted() || i+1 >= len(module.Blocks) || !module.Blocks[i+1].ProtectedNotice() || parentBook2Runs(module.Blocks[i+1].Paragraph.Runs) != scope {
					t.Fatal("raw prescription notice lost its adjacent protected scope")
				}
				pairs++
			}
		}
		if owners != 1 || pairs != 1 {
			t.Fatal("raw prescription source owner or occurrence changed")
		}
	}
	if bytes.Count(body, []byte(html.EscapeString(scope))) != 1 || bytes.Contains(body, []byte(html.EscapeString(raw))) {
		t.Fatal("prescription display lost its scope or restored the raw notice")
	}
	return raw
}

func combinedPrescriptionScopeRejections(t *testing.T, body []byte, nav navigationDocument, book Book1, raw string) {
	t.Helper()
	text := string(body)
	scope := html.EscapeString(navigationPrescriptionScope)
	for _, change := range []string{"changed", "missing", "duplicate_scope", "wrong_owner", "duplicate_owner", "moved_scope", "raw_notice"} {
		var damaged string
		switch change {
		case "changed":
			damaged = strings.Replace(text, scope, "Changed "+scope, 1)
		case "missing":
			damaged = strings.Replace(text, scope, "", 1)
		case "duplicate_scope":
			damaged = strings.Replace(text, scope, scope+"<span>"+scope+"</span>", 1)
		case "wrong_owner":
			damaged = strings.Replace(text, `data-module="B1-60"`, `data-module="changed"`, 1)
		case "duplicate_owner":
			damaged = strings.Replace(text, "</body>", `<section data-module="B1-60"></section></body>`, 1)
		case "moved_scope":
			damaged = strings.Replace(text, scope, "", 1)
			damaged = strings.Replace(damaged, "</body>", "<p>"+scope+"</p></body>", 1)
		case "raw_notice":
			damaged = strings.Replace(text, scope, html.EscapeString(raw), 1)
		}
		if damaged == text {
			t.Fatalf("prescription %s control did not change its target", change)
		}
		if rendered, _, _, err := appendNavigationPrescription(context.Background(), []byte(damaged), nav, book, aidraft.Disabled); err == nil || len(rendered) != 0 || !strings.Contains(err.Error(), "prescription") {
			t.Fatalf("prescription %s source was not rejected: %v", change, err)
		}
	}
}

func combinedHeldNavigationIdentity(t *testing.T, result ReaderResult, options ReaderOptions) {
	t.Helper()
	text := string(result.HTML)
	for _, slot := range []string{"B1-08", "B1-08.title"} {
		if strings.Count(text, `id="`+slot+`"`) != 1 {
			t.Fatalf("held navigation identity %s is missing or ambiguous", slot)
		}
	}
	nav := navigationDocument{Contents: []navigationContents{{RowSlot: "synthetic/held", PurposeSlots: []string{"B1-08.title"}}}}
	if _, err := bindNativeNavigationPurposes(result.HTML, nav, *result.PreparedDocument, options); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"missing_module", "duplicate_module", "moved_module", "duplicate_heading", "moved_heading"} {
		var damaged string
		switch change {
		case "missing_module":
			damaged = strings.Replace(text, `id="B1-08"`, "", 1)
		case "duplicate_module":
			damaged = strings.Replace(text, "</body>", `<section id="B1-08"></section></body>`, 1)
		case "moved_module":
			damaged = strings.Replace(text, `id="B1-08"`, "", 1)
			damaged = strings.Replace(damaged, "</body>", `<section id="B1-08"></section></body>`, 1)
		case "duplicate_heading":
			damaged = strings.Replace(text, "</body>", `<h3 id="B1-08.title">Moved heading</h3></body>`, 1)
		case "moved_heading":
			damaged = strings.Replace(text, `id="B1-08.title"`, "", 1)
			damaged = strings.Replace(damaged, "</body>", `<h3 id="B1-08.title">Moved heading</h3></body>`, 1)
		}
		if damaged == text {
			t.Fatalf("held %s control did not change its target", change)
		}
		if _, err := bindNativeNavigationPurposes([]byte(damaged), nav, *result.PreparedDocument, options); err == nil {
			t.Fatalf("held %s identity was accepted", change)
		}
	}
	for _, node := range result.PreparedDocument.Nodes {
		if node.Module == nil || node.Module.Code != "B1-08" {
			continue
		}
		module := *node.Module
		module.Content = bookdocx.Module{Blocks: swallowingSourceBlocks()}
		var body strings.Builder
		if !readerSwallowingModule(&body, module, nil, readerBlockContext{}) {
			t.Fatal("source-only swallowing module was not rendered")
		}
		if strings.Count(body.String(), `id="B1-08.title"`) != 1 {
			t.Fatal("source-only swallowing heading identity is missing")
		}
		doc := *result.PreparedDocument
		doc.Nodes = []bookdocx.ReaderNode{{Module: &module}}
		if _, err := bindNativeNavigationPurposes([]byte(body.String()), nav, doc, options); err != nil {
			t.Fatalf("source-only swallowing identity: %v", err)
		}
		return
	}
	t.Fatal("held swallowing source module is missing")
}
