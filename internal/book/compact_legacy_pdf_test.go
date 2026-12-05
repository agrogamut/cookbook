package book

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestCompactLegacyPDF(t *testing.T) {
	if os.Getenv("BOOK_COMPACT_LEGACY_PDF") != "1" {
		t.Skip("set BOOK_COMPACT_LEGACY_PDF=1 for coordinated legacy pagination")
	}
	for _, tool := range []string{"qpdf", "pdftotext"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal(err)
		}
	}
	if !BrowserAvailable() {
		t.Fatal("Chromium unavailable")
	}
	defer ShutdownBrowser()
	root := os.Getenv("BOOK_COMPACT_LEGACY_OUTPUT")
	if root == "" {
		root = t.TempDir()
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{Kind1, Kind2} {
		for _, populated := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/populated=%t", kind, populated), func(t *testing.T) {
				meta, model := compactLegacyFixture(kind, populated)
				before, err := json.Marshal(model)
				if err != nil {
					t.Fatal(err)
				}
				if kind == Kind1 {
					mismatch := meta
					mismatch.Language = "bn"
					var rejected bytes.Buffer
					if err := RenderHTML(&rejected, kind, mismatch, model); err == nil || err.Error() != "book: Book 1 generation metadata does not match its expected language" || rejected.Len() != 0 {
						t.Fatalf("current source guard changed: %v, %d bytes", err, rejected.Len())
					}
				}
				var output bytes.Buffer
				if err := RenderHTML(&output, kind, meta, model); err != nil {
					t.Fatal(err)
				}
				after, err := json.Marshal(model)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("public rendering changed fixture input: %v", err)
				}
				doc := output.Bytes()
				stem := filepath.Join(root, strings.ReplaceAll(t.Name(), "/", "-"))
				if err := os.WriteFile(stem+".html", doc, 0600); err != nil {
					t.Fatal(err)
				}
				checkCompactLegacyHTML(t, string(doc), kind, populated)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				pdf, err := PrintPDF(ctx, doc, meta)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(stem+".pdf", pdf, 0600); err != nil {
					t.Fatal(err)
				}
				if result, err := exec.CommandContext(ctx, "qpdf", "--check", stem+".pdf").CombinedOutput(); err != nil {
					t.Fatalf("PDF structure: %v: %s", err, result)
				}
				text, err := exec.CommandContext(ctx, "pdftotext", "-layout", stem+".pdf", "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
				checkCompactLegacyPages(t, pages, kind, populated)
				boxes := pageBoxes(t, pdf)
				if len(boxes) == 0 || len(boxes) != len(pages) {
					t.Fatalf("PDF geometry pages %d, want %d nonempty layout pages", len(boxes), len(pages))
				}
				for i, page := range boxes {
					body := false
					for _, word := range page.Words {
						body = body || word.inTextBlock()
						if strings.HasPrefix(word.Text, "FIELD") || strings.HasPrefix(word.Text, "VALUE") || strings.HasPrefix(word.Text, "STATUS") || strings.HasPrefix(word.Text, "WRAPPED") || strings.HasPrefix(word.Text, "ALLERGYWORD") || word.Text == "ALLERGYEND" {
							if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
								t.Fatalf("page %d fixture word outside body: %+v", i+1, word)
							}
						}
					}
					if !body {
						t.Fatalf("page %d has no body text", i+1)
					}
				}
				if kind == Kind1 && populated {
					for i := range 48 {
						compactLegacyRowGeometry(t, boxes, fmt.Sprintf("FIELD%02d", i), fmt.Sprintf("VALUE%02d", i))
					}
					compactLegacyRowGeometry(t, boxes, "STATUSZERO", "0")
					compactLegacyRowGeometry(t, boxes, "STATUSEXACT", "0.005")
				}
				t.Logf("FULL_PUBLIC_FIXTURE html_sha256=%x pdf_sha256=%x pdf_bytes=%d pages=%d", sha256.Sum256(doc), sha256.Sum256(pdf), len(pdf), len(boxes))
			})
		}
	}
}

func compactLegacyFixture(kind Kind, populated bool) (Metadata, any) {
	meta := Metadata{Title: "SYNTHETIC COMPACT LEGACY", Language: "en", BookVersion: "synthetic-layout", GenerationDate: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Logo: logoDataURI}
	child := ChildSummary{DisplayName: "Synthetic layout child", AgeLabel: "24 months", AgeMonths: 24, AllergyStatus: "Synthetic layout text only"}
	if kind == Kind2 {
		child.FoodPractice = " \n\t"
		if populated {
			child.FoodPractice = "<PRACTICE & VALUE>"
			child.AllergyStatus = strings.Repeat("ALLERGYWORD ", 80) + "ALLERGYEND"
		}
		return meta, Book2{Metadata: meta, Child: child, MealSections: []MealSection{{Title: "OMITMEAL"}, {Title: "SYNTHETIC MEAL", Recipes: []RecipeCard{compactLegacyRecipe(populated)}}}}
	}
	rows := []Row{{Label: "OMITFIELD", Note: " \n\t"}}
	status := []Row{{Label: "OMITSTATUS"}}
	daily := DailyDomain{Domain: "SYNTHETIC DAILY", Reference: " \n", Goal: "\t", RedFlag: book1SafetyScope}
	illness := IllnessBlock{Situation: "SYNTHETIC ILLNESS", SupportiveMessage: " \t", WhatToMonitor: "\n", RedFlags: book1SafetyScope}
	stage := AgeStage{StageName: "SYNTHETIC STAGE", Phase: "\t", MilkContext: " \n", HardExclusion: book1SafetyScope}
	if populated {
		for i := range 48 {
			rows = append(rows, Row{Label: fmt.Sprintf("FIELD%02d", i), Note: fmt.Sprintf("VALUE%02d 0.005 g", i)})
		}
		rows = append(rows, Row{Label: "WRAPPEDFIELD", Note: strings.Repeat("WRAPPEDWORD ", 80) + "WRAPPEDEND"})
		status = append(status, Row{Label: "STATUSZERO", Note: "0"}, Row{Label: "STATUSEXACT", Note: "0.005 g"}, Row{Label: "STATUSREFERENCE", Reference: "<REFERENCE & VALUE>"})
		daily.Reference, illness.SupportiveMessage, stage.Phase = "DAILYVALUE", "ILLNESSVALUE", "STAGEVALUE"
	}
	return meta, Book1{Metadata: meta, Child: child, Sections: []Section{
		{BlockID: "B1-NUTRITION-01", TemplateID: "B1-NUTRITION-01", Title: "SYNTHETIC TARGET", Rows: rows},
		{BlockID: "B1-DATAQUALITY-01", TemplateID: "B1-DATAQUALITY-01", Title: "SYNTHETIC STATUS", Rows: status},
		{BlockID: "LAYOUT-DAILY", TemplateID: "B1-DAILY-01", Title: "SYNTHETIC DAILY SECTION", Domains: []DailyDomain{daily}},
		{BlockID: "LAYOUT-ILLNESS", TemplateID: "B1-ILLNESS-01", Title: "SYNTHETIC ILLNESS SECTION", Illness: []IllnessBlock{illness}},
		{BlockID: "LAYOUT-STAGE", TemplateID: "B1-STAGE-01", Title: "SYNTHETIC STAGE SECTION", Stage: &StagePage{Facet: "target", Current: &stage}},
	}}
}

func checkCompactLegacyHTML(t *testing.T, doc string, kind Kind, populated bool) {
	t.Helper()
	for _, absent := range []string{"OMITFIELD", "OMITSTATUS", "OMITMEAL", "ABSENTMETA"} {
		if strings.Contains(doc, absent) {
			t.Fatalf("empty display field or section retained: %s", absent)
		}
	}
	if kind == Kind1 {
		for _, title := range []string{"SYNTHETIC TARGET", "SYNTHETIC STATUS"} {
			if strings.Contains(doc, title) != populated {
				t.Fatalf("wrong section/contents visibility: %s", title)
			}
		}
		compactLegacyWritingRow(t, doc, "Where this child is now", true)
		for _, label := range []string{"Goal", "Watch for", "Milk / breastfeeding"} {
			if len(compactLegacyLabels(t, doc, label)) != 0 {
				t.Fatalf("empty optional field label printed: %s", label)
			}
		}
		if populated {
			for _, label := range []string{"FIELD00", "FIELD47", "WRAPPEDFIELD", "STATUSZERO", "STATUSEXACT", "What is typical", "What to do", "Feeding phase"} {
				labels := compactLegacyLabels(t, doc, label)
				if len(labels) != 1 {
					t.Fatalf("missing semantic field row: %s", label)
				}
				for _, row := range compactRows(labels[0].Parent.Parent.Parent) {
					if len(row) != 2 {
						t.Fatalf("field table has %d columns, want two", len(row))
					}
				}
			}
			if strings.Contains(doc, "<REFERENCE & VALUE>") {
				t.Fatal("reference value was not escaped")
			}
		}
		if !strings.Contains(compactNodeText(parseParentHTML(t, doc)), book1SafetyScope) {
			t.Fatal("source caution lost")
		}
		return
	}
	compactLegacyWritingRow(t, doc, "Food practice", !populated)
	facts := compactHTMLNodes(t, doc, func(n *html.Node) bool { return compactClass(n, "cover-facts") })
	if len(facts) != 1 || strings.Contains(compactNodeText(facts[0]), "Food practice") != populated || strings.Contains(compactNodeText(facts[0]), "Not recorded") {
		t.Fatal("optional cover field visibility changed")
	}
	if strings.Contains(doc, "<PRACTICE & VALUE>") {
		t.Fatal("food practice was not escaped")
	}
	checkCompactRecipeFields(t, doc, populated)
}

func compactLegacyLabels(t *testing.T, doc, label string) []*html.Node {
	t.Helper()
	return compactHTMLNodes(t, doc, func(n *html.Node) bool {
		return n.Data == "th" && compactAttr(n, "scope") == "row" && strings.TrimSpace(compactNodeText(n)) == label
	})
}

func compactLegacyWritingRow(t *testing.T, doc, label string, blank bool) {
	t.Helper()
	labels := compactLegacyLabels(t, doc, label)
	if len(labels) != 1 {
		t.Fatalf("writing field %q occurs %d times", label, len(labels))
	}
	var row bytes.Buffer
	if err := html.Render(&row, labels[0].Parent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.String(), `class="write-line"`) != blank {
		t.Fatalf("wrong writing field behavior: %s", label)
	}
}

func checkCompactLegacyPages(t *testing.T, pages []string, kind Kind, populated bool) {
	t.Helper()
	all := strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
	for _, absent := range []string{"OMITFIELD", "OMITSTATUS", "OMITMEAL"} {
		if strings.Contains(all, absent) {
			t.Fatalf("PDF retained absent field or section: %s", absent)
		}
	}
	if kind == Kind1 {
		if !strings.Contains(all, book1SafetyScope) || !strings.Contains(all, "Where this child is now") {
			t.Fatal("PDF lost source caution or writing-field label")
		}
		if !populated {
			if strings.Contains(all, "SYNTHETIC TARGET") || strings.Contains(all, "SYNTHETIC STATUS") {
				t.Fatal("empty section or contents item printed")
			}
			return
		}
		if strings.Count(all, "WRAPPEDWORD") != 80 || strings.Count(all, "WRAPPEDEND") != 1 || strings.Count(all, "<REFERENCE & VALUE>") != 1 {
			t.Fatal("long or escaped field content changed in PDF")
		}
		for _, value := range []string{"DAILYVALUE", "ILLNESSVALUE", "STAGEVALUE"} {
			if strings.Count(all, value) != 1 {
				t.Fatalf("legacy value lost or duplicated: %s", value)
			}
		}
		valuePages := 0
		for _, page := range pages {
			page = strings.Join(strings.Fields(page), " ")
			if strings.Contains(page, "WRAPPEDWORD") && (!strings.Contains(page, "WRAPPEDFIELD") || !strings.Contains(page, "WRAPPEDEND")) {
				t.Fatal("wrapped legacy field lost its label or final value")
			}
			hasField := false
			for i := range 48 {
				hasField = hasField || strings.Contains(page, fmt.Sprintf("VALUE%02d", i))
			}
			if hasField {
				valuePages++
				if !strings.Contains(page, "DOMAIN") || !strings.Contains(page, "GUIDANCE") {
					t.Fatal("continued target table lost its column headers")
				}
			}
		}
		if valuePages < 2 {
			t.Fatal("fixture did not exercise a multi-page field table")
		}
		for i := range 48 {
			if strings.Count(all, fmt.Sprintf("VALUE%02d 0.005 g", i)) != 1 {
				t.Fatalf("precise field value %d lost or duplicated", i)
			}
		}
		return
	}
	if !strings.Contains(all, "Food practice") || !strings.Contains(all, "This does not establish the absence of unrecorded allergens.") {
		t.Fatal("profile field label or selection caution lost")
	}
	if len(pages) < 2 || !strings.Contains(strings.Join(strings.Fields(pages[1]), " "), "RECIPE TITLE PURPOSE PAGE") {
		t.Fatal("Book 2 contents column heading missing or wrapped within a word")
	}
	want := 0
	if populated {
		want = 2
		if strings.Count(all, "ALLERGYWORD") != 80 || strings.Count(all, "ALLERGYEND") != 1 {
			t.Fatal("profile wrapped value lost or duplicated")
		}
		for _, page := range pages {
			page = strings.Join(strings.Fields(page), " ")
			if strings.Contains(page, "ALLERGYWORD") && (!strings.Contains(page, "Allergy status") || !strings.Contains(page, "ALLERGYEND")) {
				t.Fatal("wrapped profile value lost its row label")
			}
		}
	}
	if strings.Count(all, "<PRACTICE & VALUE>") != want {
		t.Fatal("cover/profile recorded value count changed")
	}
	for _, value := range []string{"METHODVALUE", "INGREDIENTVALUE", "REASONVALUE", "TAGVALUE", "<0.005 g & VALUE>"} {
		count := 0
		if populated {
			count = 1
		}
		if strings.Count(all, value) != count {
			t.Fatalf("recipe value lost, duplicated or invented: %s", value)
		}
	}
	if strings.Contains(all, "ABSENTMETA") || !strings.Contains(all, book1SafetyScope) || !strings.Contains(all, "WHEN YOU COOKED THIS") {
		t.Fatal("recipe omission, safety or writable tracker changed")
	}
}

func compactLegacyRowGeometry(t *testing.T, pages []bboxPage, label, value string) {
	t.Helper()
	found := 0
	for _, page := range pages {
		for _, field := range page.Words {
			if field.Text != label {
				continue
			}
			found++
			associated := false
			for _, candidate := range page.Words {
				if candidate.Text == value && candidate.XMin > field.XMax && candidate.YMin <= field.YMax+4 && candidate.YMax >= field.YMin-4 {
					associated = true
				}
			}
			if !associated {
				t.Fatalf("field %s has no aligned value %s", label, value)
			}
		}
	}
	if found != 1 {
		t.Fatalf("field %s count %d, want 1", label, found)
	}
}
