package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/xuri/excelize/v2"
)

func TestSpecialCareLabelsMatchPinnedWorkbook(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("../../data/provider", specialCareWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != specialCareWorkbookSHA256 {
		t.Fatalf("condition workbook changed: %s", got)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if got, err := f.GetCellValue(specialCareSheet, "B4"); err != nil || got != specialCareFieldLabel {
		t.Fatalf("condition field label source changed at B4: %q, %v", got, err)
	}
	for _, source := range specialCareSourceLabels() {
		for column, want := range map[string]string{"A": source.ID, "B": source.Label} {
			cell := fmt.Sprintf("%s%d", column, source.Row)
			got, err := f.GetCellValue(specialCareSheet, cell)
			if err != nil || got != want {
				t.Fatalf("source differs at %s/%s: %q, %v", specialCareSheet, cell, got, err)
			}
		}
	}
}

func TestSpecialCareLabelsRejectChangedCatalog(t *testing.T) {
	for name, change := range map[string]func([]specialCareLabel) []specialCareLabel{
		"missing":   func(v []specialCareLabel) []specialCareLabel { return v[1:] },
		"extra":     func(v []specialCareLabel) []specialCareLabel { return append(v, v[0]) },
		"duplicate": func(v []specialCareLabel) []specialCareLabel { v[1] = v[0]; return v },
		"empty":     func(v []specialCareLabel) []specialCareLabel { v[0].Label = ""; return v },
		"changed":   func(v []specialCareLabel) []specialCareLabel { v[0].Label += " changed"; return v },
		"coded":     func(v []specialCareLabel) []specialCareLabel { v[0].Label = "SC-DS"; return v },
		"unknown":   func(v []specialCareLabel) []specialCareLabel { v[0].ID = "SC-UNKNOWN"; return v },
		"wrong row": func(v []specialCareLabel) []specialCareLabel { v[0].Row++; return v },
	} {
		t.Run(name, func(t *testing.T) {
			if labels, err := specialCareLabelMap(change(specialCareSourceLabels())); err == nil || labels != nil {
				t.Fatalf("changed catalog accepted: %v, %v", labels, err)
			}
		})
	}
	if labels, err := specialCareLabelMap(specialCareSourceLabels()); err != nil || len(labels) != 6 {
		t.Fatalf("pinned catalog rejected: %v, %v", labels, err)
	}
}

func specialCareParentFixture(t *testing.T, conditions []profile.ClinicalCondition) (bookdocx.ReaderDocument, ReaderOptions) {
	t.Helper()
	_, options := parentCurrentDocument(t, 1, "en", nil)
	binding, err := newSpecialCareContext(conditions, "synthetic-parent-child", options.Book1.Child, "en", specialCareSourceLabels())
	if err != nil {
		t.Fatal(err)
	}
	options.Book1.specialCare, options.Book1.specialCareSeal = binding, binding.seal
	childID := "synthetic-parent-child"
	options.ExpectedChildID = &childID
	dob, err := time.Parse("2006-01-02", options.Book1.Child.DateOfBirth)
	if err != nil {
		t.Fatal(err)
	}
	stored := profile.Stored{ChildID: childID, DisplayName: options.Book1.Child.DisplayName, DateOfBirth: dob, LanguageID: "en", Conditions: conditions}
	set := Set{ChildID: childID, AsOf: options.Book1.Metadata.GenerationDate, Book1: *options.Book1, Book2: *options.Book2}
	native := NativeBindings(stored, set)
	if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
		t.Fatal(err)
	}
	pair := native.PairedReferenceExpectation()
	options.PairedReferences = &pair
	options.Book2Signoff, err = native.Book2SignoffExpectation(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[0])
	if err != nil {
		t.Fatal(err)
	}
	return doc, options
}

func specialCareModule(t *testing.T, doc *bookdocx.ReaderDocument, code string) *bookdocx.ReaderModule {
	t.Helper()
	for _, node := range doc.Nodes {
		if node.Module != nil && node.Module.Code == code {
			return node.Module
		}
	}
	t.Fatalf("missing module %s", code)
	return nil
}

func TestSpecialCareParentLabelsPreserveRecordedRows(t *testing.T) {
	for _, source := range specialCareSourceLabels() {
		t.Run(source.ID, func(t *testing.T) {
			conditions := []profile.ClinicalCondition{
				{TriggerField: specialCareField, FlagValue: source.ID, Class: "congenital"},
				{TriggerField: "Recorded observation", FlagValue: "No diagnosis recorded", Class: "chronic"},
				{TriggerField: specialCareField, FlagValue: source.ID, Class: "chronic"},
			}
			doc, options := specialCareParentFixture(t, conditions)
			before, _ := json.Marshal(doc)
			modelBefore, _ := json.Marshal(options)
			contextBefore := nativeObjectHash(options.Book1.specialCare.snapshot)
			prepared, err := PrepareParentReader(doc, options)
			if err != nil {
				t.Fatal(err)
			}
			for _, code := range []string{"B1-05", "B1-52", "B1-60"} {
				rows := specialCareModule(t, &prepared, code).Content.Blocks[0].Table.Rows
				if len(rows) != 4 || !reflect.DeepEqual(rows[1], []string{specialCareFieldLabel, source.Label, "congenital"}) || !reflect.DeepEqual(rows[3], []string{specialCareFieldLabel, source.Label, "chronic"}) || !reflect.DeepEqual(rows[2], []string{"Recorded observation", "No diagnosis recorded", "chronic"}) {
					t.Fatalf("recorded rows changed beyond typed labels at %s: %#v", code, rows)
				}
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), source.Label) || strings.Contains(output.String(), source.ID) || strings.Contains(output.String(), specialCareField) {
				t.Fatal("public output did not project the verified condition label")
			}
			after, _ := json.Marshal(doc)
			modelAfter, _ := json.Marshal(options)
			if !bytes.Equal(before, after) || !bytes.Equal(modelBefore, modelAfter) || contextBefore != nativeObjectHash(options.Book1.specialCare.snapshot) {
				t.Fatal("raw document, model or source context mutated")
			}
			for _, code := range []string{"B1-05", "B1-52", "B1-60"} {
				if got := specialCareModule(t, &doc, code).Content.Blocks[0].Table.Rows[1][1]; got != source.ID {
					t.Fatalf("raw audit lost recorded condition: %q", got)
				}
			}
		})
	}
}

func TestSpecialCareParentRejectsUnboundOrChangedRecords(t *testing.T) {
	type mutate func(*bookdocx.ReaderDocument, *ReaderOptions)
	for name, change := range map[string]mutate{
		"missing context":        func(_ *bookdocx.ReaderDocument, o *ReaderOptions) { o.Book1.specialCare = nil },
		"missing expected child": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) { o.ExpectedChildID = nil },
		"missing context and seal": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) {
			o.Book1.specialCare, o.Book1.specialCareSeal = nil, ""
		},
		"other child context": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) {
			other := *o.Book1.specialCare
			other.snapshot.ChildID = "another-record-with-same-name-and-birthday"
			other.seal = nativeObjectHash(other.snapshot)
			o.Book1.specialCare = &other
			o.Book1.specialCareSeal = other.seal
		},
		"missing seal": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) { o.Book1.specialCareSeal = "" },
		"changed source": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) {
			o.Book1.specialCare.snapshot.SourceSHA256 = "changed"
		},
		"changed label": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) {
			o.Book1.specialCare.snapshot.Labels[0].Label = "changed"
		},
		"changed child":    func(_ *bookdocx.ReaderDocument, o *ReaderOptions) { o.Book1.Child.DisplayName = "Different child" },
		"changed birthday": func(_ *bookdocx.ReaderDocument, o *ReaderOptions) { o.Book1.Child.DateOfBirth = "2022-01-15" },
		"changed class": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			specialCareModule(t, d, "B1-05").Content.Blocks[0].Table.Rows[1][2] = "acute"
		},
		"changed value": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			specialCareModule(t, d, "B1-52").Content.Blocks[0].Table.Rows[1][1] = "SC-ID"
		},
		"changed field": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			specialCareModule(t, d, "B1-60").Content.Blocks[0].Table.Rows[1][0] = "Recorded observation"
		},
		"changed header": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			specialCareModule(t, d, "B1-05").Content.Blocks[0].Table.Rows[0][0] = "Other"
		},
		"removed header flag": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			specialCareModule(t, d, "B1-05").Content.Blocks[0].Table.Header = false
		},
		"reordered rows": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			rows := specialCareModule(t, d, "B1-05").Content.Blocks[0].Table.Rows
			rows[1], rows[2] = rows[2], rows[1]
		},
		"removed module": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			for i, n := range d.Nodes {
				if n.Module != nil && n.Module.Code == "B1-52" {
					d.Nodes = append(d.Nodes[:i], d.Nodes[i+1:]...)
					return
				}
			}
		},
		"duplicate module": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			d.Nodes = append(d.Nodes, bookdocx.ReaderNode{Module: specialCareModule(t, d, "B1-05")})
		},
		"empty duplicate module": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			d.Nodes = append(d.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-05"}})
		},
		"extra table": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			m := specialCareModule(t, d, "B1-05")
			m.Content.Blocks = append(m.Content.Blocks, m.Content.Blocks[0])
		},
		"extra ordinary table": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			m := specialCareModule(t, d, "B1-05")
			m.Content.Blocks = append(m.Content.Blocks, nativeTable([]string{"Recorded field", "Recorded value", "Class"}, []string{"Other", "Other", "chronic"}))
		},
		"transplanted table": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			m := specialCareModule(t, d, "B1-06")
			m.Content.Blocks = append(m.Content.Blocks, specialCareModule(t, d, "B1-05").Content.Blocks[0])
		},
		"entry table": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			m := specialCareModule(t, d, "B1-05")
			m.Content.Entries = append(m.Content.Entries, bookdocx.Entry{ID: "extra", Blocks: []bookdocx.Block{m.Content.Blocks[0]}})
		},
		"unbound reader table": func(d *bookdocx.ReaderDocument, _ *ReaderOptions) {
			d.Nodes = append(d.Nodes, bookdocx.ReaderNode{Table: &bookdocx.ReaderTable{Rows: []bookdocx.ReaderRow{{Cells: [][]bookdocx.ReaderParagraph{{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: specialCareField}}}}}}}}}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc, options := specialCareParentFixture(t, []profile.ClinicalCondition{{TriggerField: specialCareField, FlagValue: "SC-ASD", Class: "chronic"}, {TriggerField: specialCareField, FlagValue: "SC-ID", Class: "congenital"}})
			change(&doc, &options)
			before, _ := json.Marshal(doc)
			prepared, err := PrepareParentReader(doc, options)
			if err == nil || !strings.Contains(err.Error(), "special-care") || !reflect.DeepEqual(prepared, bookdocx.ReaderDocument{}) {
				t.Fatalf("changed special-care input accepted or wrong guard: %v", err)
			}
			var output bytes.Buffer
			if err := RenderReaderHTML(&output, doc, options); err == nil || !strings.Contains(err.Error(), "special-care") || output.Len() != 0 {
				t.Fatalf("public renderer accepted changed source or wrote partial output: %v", err)
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(before, after) {
				t.Fatal("refusal changed raw input")
			}
		})
	}
}

func TestSpecialCareParentKeepsUntypedCodeGuard(t *testing.T) {
	for _, condition := range []profile.ClinicalCondition{
		{TriggerField: "Recorded observation", FlagValue: "SC-ASD", Class: "chronic"},
		{TriggerField: specialCareField, FlagValue: "SC-ASD", Class: "SC-ASD"},
	} {
		doc, options := specialCareParentFixture(t, []profile.ClinicalCondition{{TriggerField: specialCareField, FlagValue: "SC-ASD", Class: "chronic"}, condition})
		var output bytes.Buffer
		if err := RenderReaderHTML(&output, doc, options); err == nil || !strings.Contains(err.Error(), "unresolved code") || output.Len() != 0 {
			t.Fatalf("typed mapping escaped its recorded value column: %v", err)
		}
	}
}

func TestSpecialCareParentLanguageScope(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			doc, options := parentCurrentDocument(t, 1, language, nil)
			if _, err := PrepareParentReader(doc, options); err != nil {
				t.Fatalf("ordinary no-special-care projection changed: %v", err)
			}
			if language == "en" {
				var output bytes.Buffer
				if err := RenderReaderHTML(&output, doc, options); err != nil {
					t.Fatal(err)
				}
				return
			}
			binding, err := newSpecialCareContext([]profile.ClinicalCondition{{TriggerField: specialCareField, FlagValue: "SC-ASD", Class: "chronic"}}, "synthetic-parent-child", options.Book1.Child, language, specialCareSourceLabels())
			if err != nil {
				t.Fatal(err)
			}
			options.Book1.specialCare, options.Book1.specialCareSeal = binding, binding.seal
			childID := "synthetic-parent-child"
			options.ExpectedChildID = &childID
			if prepared, err := PrepareParentReader(doc, options); err == nil || !strings.Contains(err.Error(), "special-care") || !reflect.DeepEqual(prepared, bookdocx.ReaderDocument{}) {
				t.Fatalf("unverified translated label accepted: %v", err)
			}
		})
	}
}

func TestSpecialCareImportedSourceRejectsChangedRows(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	conditions := []profile.ClinicalCondition{{TriggerField: specialCareField, FlagValue: "SC-ASD", Class: "chronic"}}
	child := ChildSummary{DisplayName: "Synthetic condition child", DateOfBirth: "2023-01-15"}
	if binding, err := loadSpecialCareContext(ctx, pool, conditions, "synthetic-source-child", child, "en"); err != nil || binding == nil {
		t.Fatalf("verified imported source rejected: %v", err)
	}
	for name, query := range map[string]string{
		"changed": "UPDATE special_care_condition_gate SET condition='Changed label' WHERE condition_id='SC-ASD'",
		"empty":   "UPDATE special_care_condition_gate SET condition='' WHERE condition_id='SC-ASD'",
		"coded":   "UPDATE special_care_condition_gate SET condition='SC-ASD' WHERE condition_id='SC-ASD'",
		"missing": "DELETE FROM special_care_condition_gate WHERE condition_id='SC-ASD'",
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if name == "missing" {
				for _, table := range []string{"special_care_feeding_style", "special_care_recipe_candidate"} {
					if tag, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE condition_id=$1", "SC-ASD"); err != nil || tag.RowsAffected() == 0 {
						t.Fatalf("missing-source prerequisite failed at %s: %v", table, err)
					}
				}
			}
			if tag, err := tx.Exec(ctx, query); err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("fixture mutation failed: %v", err)
			}
			wantError := `special-care label source changed at "SC-ASD"`
			if name == "missing" {
				wantError = "special-care label source is incomplete"
			}
			if binding, err := loadSpecialCareContext(ctx, tx, conditions, "synthetic-source-child", child, "en"); err == nil || err.Error() != wantError || binding != nil {
				t.Fatalf("changed imported source accepted or wrong guard: %v", err)
			}
			if binding, err := loadSpecialCareContext(ctx, tx, nil, "synthetic-source-child", child, "en"); err != nil || binding != nil {
				t.Fatalf("unused special-care catalog affected ordinary profile: %v", err)
			}
			if err := tx.Rollback(ctx); err != nil {
				t.Fatalf("source fixture rollback: %v", err)
			}
			if binding, err := loadSpecialCareContext(ctx, pool, conditions, "synthetic-source-child", child, "en"); err != nil || binding == nil {
				t.Fatalf("source fixture was not restored: %v", err)
			}
		})
	}
	conditions[0].FlagValue = "SC-UNKNOWN"
	if binding, err := loadSpecialCareContext(ctx, pool, conditions, "synthetic-source-child", child, "en"); err == nil || binding != nil {
		t.Fatalf("unknown recorded condition accepted: %v", err)
	}
}
