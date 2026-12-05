package book

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/casesource"
	"github.com/madamgy/recipie/internal/models"
)

func TestParentBook2PresentationPinnedLocales(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			doc := readerFixture(t, 2, language)
			rules, hash := parentBook2MasterText, parentBook2MasterSHA
			if language != "en" {
				rules, hash = parentBook2OtherMasters[language].Rules, parentBook2OtherMasters[language].SHA
			}
			if doc.TemplateSHA256 != hash {
				t.Fatal("unexpected source hash")
			}
			before := claimParagraphs(doc)
			for slot, rule := range rules {
				if before["master/book2/"+language+"/v1/"+slot] != rule.Source {
					t.Fatalf("source mismatch at %s", slot)
				}
			}
			if err := prepareParentBook2Prose(&doc); err != nil {
				t.Fatal(err)
			}
			after := claimParagraphs(doc)
			for slot, rule := range rules {
				if after["master/book2/"+language+"/v1/"+slot] != rule.Display {
					t.Fatalf("unexpected display at %s", slot)
				}
			}
			for _, change := range []string{"version", "hash", "content"} {
				drift := readerFixture(t, 2, language)
				switch change {
				case "version":
					drift.Version = "changed"
				case "hash":
					drift.TemplateSHA256 = "changed"
				case "content":
					for _, n := range drift.Nodes {
						if n.Table != nil {
							for ri := range n.Table.Rows {
								for ci := range n.Table.Rows[ri].Cells {
									for pi := range n.Table.Rows[ri].Cells[ci] {
										p := &n.Table.Rows[ri].Cells[ci][pi]
										if p.SourceSlot == "master/book2/"+language+"/v1/t1/r8/c3/p1" {
											p.Runs[0].Text += " changed"
										}
									}
								}
							}
						}
					}
				}
				if err := prepareParentBook2Prose(&drift); err == nil {
					t.Fatalf("%s source drift accepted", change)
				}
			}
		})
	}
}

func TestReaderStageComparisonRetainsValues(t *testing.T) {
	table := bookdocx.Table{Header: true, Rows: [][]string{
		{"Stage", "Age", "Meals", "Texture", "Self-feeding", "Variety"},
		{"Previous", "Age A", "Meals A", "Texture A", "Self A", "Variety A"},
		{"Current", "Age B", "Meals B", "Texture B", "Self B", "Variety B"},
		{"Next", "Age C", "Meals C", "Texture C", "Self C", "Variety C"},
	}}
	before, _ := json.Marshal(table)
	for _, code := range []string{"B1-08", "B1-26", "B1-27"} {
		output, ok := readerStageComparison(table, code)
		if !ok {
			t.Fatalf("comparison was not recognized for %s", code)
		}
		for _, row := range table.Rows[1:] {
			for _, value := range row {
				if strings.Count(output, value) != 1 {
					t.Fatalf("value %q missing or repeated", value)
				}
			}
		}
		if strings.Count(output, "reader-details") != 3 {
			t.Fatal("expected one record per stage")
		}
	}
	if _, ok := readerStageComparison(table, "B1-06"); ok {
		t.Fatal("unrelated module accepted")
	}
	after, _ := json.Marshal(table)
	if string(before) != string(after) {
		t.Fatal("source table changed")
	}
	table.Rows[0][0] = "Changed"
	if _, ok := readerStageComparison(table, "B1-06"); ok {
		t.Fatal("unrecognized source accepted")
	}
}

func TestReaderStageComparisonPagination(t *testing.T) {
	defer ShutdownBrowser()
	for _, long := range []bool{false, true} {
		t.Run(fmt.Sprintf("long=%t", long), func(t *testing.T) {
			row := []string{"STAGE-IDENTITY", "AGE-VALUE", "MEALS-VALUE", "TEXTURE-VALUE", "FEEDING-VALUE", "VARIETY-VALUE"}
			if long {
				for i := 1; i < len(row); i++ {
					row[i] += " " + strings.Repeat(fmt.Sprintf("WORD%d ", i), 95)
				}
			}
			table := bookdocx.Table{Header: true, Rows: [][]string{{"Stage", "Age", "Meals", "Texture", "Self-feeding", "Variety"}, row}}
			before, _ := json.Marshal(table)
			comparison, ok := readerStageComparison(table, "B1-08")
			if !ok {
				t.Fatal("stage comparison not recognized")
			}
			var body strings.Builder
			readerRow(&body, comparison)
			pdf, pages := readerNativePDF(t, "en", `<div style="height:150mm">PRECEDING</div><table class="reader-context"><tbody>`+body.String()+`</tbody></table>`)
			if long && len(pages) < 2 {
				t.Fatal("oversized stage did not exercise continuation")
			}
			all := strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
			for i, value := range row {
				marker := strings.Fields(value)[0]
				if i == 0 && strings.Count(all, marker) > 0 {
					continue
				}
				if strings.Count(all, marker) != 1 {
					t.Fatalf("stage value %q missing or duplicated", marker)
				}
				if long && i > 0 && strings.Count(all, fmt.Sprintf("WORD%d", i)) != 95 {
					t.Fatalf("long stage value %d missing or duplicated", i)
				}
			}
			for _, page := range pages {
				if long && strings.Contains(page, "WORD") && !strings.Contains(page, row[0]) {
					t.Fatal("continued stage lacks its heading")
				}
				if !long && strings.Contains(page, row[0]) {
					for _, value := range row[1:] {
						if !strings.Contains(page, value) {
							t.Fatalf("short stage split before %q", value)
						}
					}
				}
			}
			for _, page := range pageBoxes(t, pdf) {
				for _, word := range page.Words {
					if word.XMin < 20*72/25.4-1 || word.XMax > 190*72/25.4+1 || word.YMin < 22*72/25.4-1 || word.YMax > 277*72/25.4+1 {
						t.Fatalf("stage text outside body margins: %+v", word)
					}
				}
			}
			after, _ := json.Marshal(table)
			if !bytes.Equal(before, after) {
				t.Fatal("stage source changed")
			}
		})
	}
}

func TestParentOpeningPromptsRequireExactSource(t *testing.T) {
	for _, source := range []Section{
		{BlockID: "B1-001", Purpose: "Create child's personalized opening profile", Covers: []string{"Child name", "DOB", "age", "sex", "location", "language", "family food pattern", "school/activity context"}},
		{BlockID: "B1-002", Purpose: "Translate consultation into measurable goals", Covers: []string{"Top 3\u20135 goals", "priority problems", "follow-up date", "who approved the plan"}},
		{BlockID: "B1-013", Subtitle: "What to monitor now", Purpose: "Place age-relevant monitoring beside reference/normal parameter", Covers: []string{"Age-specific table: domain/parameter", "reference expectation", "child's actual", "parent note", "when concerning"}},
		{BlockID: "B1-022", Subtitle: "Evidence/version page", Purpose: "Make commercial book auditable", Covers: []string{"Guideline/version list", "generation date", "reviewer names/roles", "limitations", "emergency disclaimer"}},
	} {
		before, _ := json.Marshal(source)
		display := parentSectionContext(source)
		if display.Purpose != "" || len(display.Covers) != 0 || source.BlockID == "B1-022" && display.Subtitle != "" {
			t.Fatal("source prompt retained")
		}
		after, _ := json.Marshal(source)
		if string(before) != string(after) {
			t.Fatal("source section changed")
		}
		source.Purpose += " changed"
		if parentSectionContext(source).Purpose != source.Purpose {
			t.Fatal("changed prompt removed")
		}
	}
}

func TestParentOpeningSourcesRejectDrift(t *testing.T) {
	for _, section := range []Section{
		{BlockID: "B1-001", Purpose: "Create child's personalized opening profile", Covers: []string{"Child name", "DOB", "age", "sex", "location", "language", "family food pattern", "school/activity context"}},
		{BlockID: "B1-002", Purpose: "Translate consultation into measurable goals", Covers: []string{"Top 3\u20135 goals", "priority problems", "follow-up date", "who approved the plan"}},
		{BlockID: "B1-007", Subtitle: "Responsive feeding", Purpose: "Guide HOW parents feed, not just what", Covers: []string{"Hunger/satiety cues", "low-pressure feeding", "repeated exposure", "family mealtime approach"}},
		{BlockID: "B1-013", Subtitle: "What to monitor now", Purpose: "Place age-relevant monitoring beside reference/normal parameter", Covers: []string{"Age-specific table: domain/parameter", "reference expectation", "child's actual", "parent note", "when concerning"}},
		{BlockID: "B1-025", Subtitle: "Sleep habits and sleep-quality monitoring", Purpose: "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding", Covers: []string{"Bedtime/wake routine", "naps when age-relevant", "sleep environment", "screen-before-bed habit", "night waking", "snoring/mouth breathing and daytime sleepiness"}},
		{BlockID: "B1-022", Subtitle: "Evidence/version page", Purpose: "Make commercial book auditable", Covers: []string{"Guideline/version list", "generation date", "reviewer names/roles", "limitations", "emergency disclaimer"}},
	} {
		if err := validateParentOpeningSources(&Book1{Sections: []Section{section}}, true); err != nil {
			t.Fatal(err)
		}
		for _, change := range []string{"purpose", "missing", "extra", "altered", "subtitle"} {
			bad := section
			bad.Covers = append([]string(nil), section.Covers...)
			switch change {
			case "purpose":
				bad.Purpose += " changed"
			case "missing":
				bad.Covers = bad.Covers[:len(bad.Covers)-1]
			case "extra":
				bad.Covers = append(bad.Covers, "extra")
			case "altered":
				bad.Covers[0] += " changed"
			case "subtitle":
				if section.BlockID != "B1-022" && section.BlockID != "B1-013" && section.BlockID != "B1-007" && section.BlockID != "B1-025" {
					continue
				}
				bad.Subtitle += " changed"
			}
			if err := validateParentOpeningSources(&Book1{Sections: []Section{bad}}, true); err == nil {
				t.Fatalf("%s %s accepted", bad.BlockID, change)
			}
			if err := validateParentOpeningSources(&Book1{Sections: []Section{bad}}, false); err == nil {
				t.Fatalf("legacy %s %s accepted", bad.BlockID, change)
			}
			book := Book1{Metadata: Metadata{Language: "en"}, Sections: []Section{bad}}
			var legacy bytes.Buffer
			if err := RenderHTML(&legacy, Kind1, book.Metadata, book); err == nil || legacy.Len() != 0 {
				t.Fatalf("%s %s produced legacy output", bad.BlockID, change)
			}
			doc := readerFixture(t, 1, "en")
			var reader bytes.Buffer
			err := RenderReaderHTML(&reader, doc, ReaderOptions{Book1: &book, ExpectedBook: 1, ExpectedLanguage: "en"})
			if err == nil || reader.Len() != 0 || !strings.Contains(err.Error(), "source is unavailable or changed") {
				t.Fatalf("%s %s produced reader output: %v", bad.BlockID, change, err)
			}
		}
	}
	empty := &Book1{Sections: []Section{{BlockID: "B1-001"}}}
	if err := validateParentOpeningSources(empty, false); err != nil {
		t.Fatal(err)
	}
	if err := validateParentOpeningSources(empty, true); err == nil {
		t.Fatal("current source-free section accepted")
	}
}

func TestParentMonitoringOutlinePreservesTracker(t *testing.T) {
	b1, b2 := recordedParentBooks()
	section := Section{
		BlockID: "B1-013", TemplateID: "B1-TRACKER-01", Title: "Age-specific Monitoring", Subtitle: "What to monitor now",
		Purpose:  "Place age-relevant monitoring beside reference/normal parameter",
		Covers:   []string{"Age-specific table: domain/parameter", "reference expectation", "child's actual", "parent note", "when concerning"},
		Trackers: []TrackerSpec{{Title: "Recorded tracker", Reference: "Recorded reference", Columns: []string{"Date", "Actual"}, Rows: 1, Alarm: "Recorded alarm", Review: "Recorded review"}},
	}
	b1.Sections = []Section{section}
	before, _ := json.Marshal(b1)
	doc := recordedParentDocument(1, b1, b2)
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B1-13", Content: bookdocx.Module{Blocks: nativeSection(section)}}})
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}); err != nil {
		t.Fatal(err)
	}
	visible := compactNodeText(parseParentHTML(t, output.String()))
	for _, value := range []string{"What to monitor now", "Recorded tracker", "Recorded reference", "Recorded alarm", "Recorded review"} {
		if !strings.Contains(visible, value) {
			t.Fatalf("monitoring content missing %q", value)
		}
	}
	for _, value := range append([]string{section.Purpose}, section.Covers...) {
		if strings.Contains(visible, value) {
			t.Fatalf("monitoring outline printed %q", value)
		}
	}
	if !strings.Contains(output.String(), `class="write-line"`) {
		t.Fatal("monitoring writing field missing")
	}
	after, _ := json.Marshal(b1)
	if !bytes.Equal(before, after) {
		t.Fatal("monitoring source changed")
	}
}

func TestParentPurposeOnlyProjectionPreservesContent(t *testing.T) {
	for _, entry := range []struct {
		section Section
		codes   []string
	}{
		{Section{BlockID: "B1-007", Title: "Feeding Approach", Subtitle: "Responsive feeding", Purpose: "Guide HOW parents feed, not just what", Covers: []string{"Hunger/satiety cues", "low-pressure feeding", "repeated exposure", "family mealtime approach"}}, []string{"B1-28", "B1-29", "B1-30"}},
		{Section{BlockID: "B1-025", Title: "Sleep & Routine", Subtitle: "Sleep habits and sleep-quality monitoring", Purpose: "Support healthy daily routine and identify sleep concerns affecting growth, behaviour or feeding", Covers: []string{"Bedtime/wake routine", "naps when age-relevant", "sleep environment", "screen-before-bed habit", "night waking", "snoring/mouth breathing and daytime sleepiness"}}, []string{"B1-47", "B1-48"}},
	} {
		for _, held := range []bool{false, true} {
			section := entry.section
			if held {
				section.RecipeHold = &models.RecipeHold{Message: models.SwallowingReviewMessage}
			}
			section.Prose = []string{"Recorded source limitation"}
			section.Callout = &Callout{Severity: "warning", Heading: "Recorded warning", Body: "Recorded referral"}
			section.Trackers = []TrackerSpec{{Title: "Recorded tracker", Columns: []string{"Date", "Actual"}, Rows: 1, Alarm: "Recorded alarm", Review: "Recorded review"}}
			before, _ := json.Marshal(section)
			display := parentSectionContext(section)
			if display.Purpose != "" || display.Subtitle != section.Subtitle || !slices.Equal(display.Covers, section.Covers) {
				t.Fatalf("%s topic projection changed", section.BlockID)
			}
			for _, code := range entry.codes {
				var output strings.Builder
				readerBlocks(&output, nativeSection(section), code, nil)
				visible := compactNodeText(parseParentHTML(t, output.String()))
				if strings.Contains(visible, section.Purpose) {
					t.Fatalf("%s authoring purpose printed", code)
				}
				for _, value := range append(append([]string{section.Subtitle}, section.Covers...), "Recorded source limitation", "Recorded warning", "Recorded referral", "Recorded tracker", "Recorded alarm", "Recorded review") {
					if !strings.Contains(visible, value) {
						t.Fatalf("%s lost %q", code, value)
					}
				}
				if !strings.Contains(output.String(), `class="write-line"`) {
					t.Fatalf("%s lost the writing field", code)
				}
			}
			after, _ := json.Marshal(section)
			if !bytes.Equal(before, after) {
				t.Fatalf("%s source changed", section.BlockID)
			}
		}
	}
}

func TestParentLegacySignoffOutsideSourceModule(t *testing.T) {
	b1, b2 := recordedParentBooks()
	doc := recordedParentDocument(2, b1, b2)
	options := ReaderOptions{Book1: &b1, Book2: &b2, Book1SourceContract: Book1SourceLegacyUnbound}
	var output bytes.Buffer
	if err := RenderReaderHTML(&output, doc, options); err != nil {
		t.Fatal(err)
	}
	visible := compactNodeText(parseParentHTML(t, output.String()))
	for _, want := range []string{b2.SignoffCredits[0].Role, b2.SignoffCredits[0].Name, "Signature", "Date"} {
		if !strings.Contains(visible, want) {
			t.Fatalf("legacy sign-off missing %q", want)
		}
	}
	if strings.Count(output.String(), `class="write-line"`) < 2 {
		t.Fatal("legacy signature or date is not blank")
	}
	missing := recordedParentDocument(2, b1, b2)
	missing.Nodes[0].Module.Content.Blocks = missing.Nodes[0].Module.Content.Blocks[:1]
	output.Reset()
	if err := RenderReaderHTML(&output, missing, options); err == nil || err.Error() != "Book 2 sign-off does not match the generation credits" || output.Len() != 0 {
		t.Fatalf("missing legacy sign-off accepted: %v", err)
	}
	doc.Nodes = append(doc.Nodes, bookdocx.ReaderNode{Module: &bookdocx.ReaderModule{Code: "B2-56", Content: bookdocx.Module{Blocks: nativeSignoff(b2.Child, b2.Metadata, []CreditRow{{Role: "Unexpected"}})}}})
	output.Reset()
	if err := RenderReaderHTML(&output, doc, options); err == nil || err.Error() != "Book 2 sign-off does not match the generation credits" || output.Len() != 0 {
		t.Fatalf("legacy claim accepted: %v", err)
	}
}

func TestParentBook2SignoffRejectsMissingOrChangedPairs(t *testing.T) {
	s, set := recipeContextFixture(t)
	set.Book2.SignoffCredits = []CreditRow{{Role: "Reviewer one", Name: "Recorded name"}, {Role: "Reviewer two"}}
	native := NativeBindings(s, set)
	options := parentFixtureOptions(t, s, set, native, 2)
	if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
		t.Fatal(err)
	}
	snapshot, err := native.Book2SignoffExpectation(set.Book2)
	if err != nil {
		t.Fatal(err)
	}
	options.Book2Signoff = snapshot
	for _, change := range []string{"valid", "removed", "stripped", "reordered", "extra", "subject-changed"} {
		t.Run(change, func(t *testing.T) {
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range doc.Nodes {
				if node.Module == nil || node.Module.Code != "B2-56" {
					continue
				}
				blocks := node.Module.Content.Blocks
				start := len(blocks) - len(nativeSignoff(set.Book2.Child, set.Book2.Metadata, set.Book2.SignoffCredits))
				switch change {
				case "removed":
					node.Module.Content.Blocks = blocks[:start]
				case "stripped":
					blocks[start+2].Role, blocks[start+3].Role = "", ""
				case "reordered":
					blocks[start+2], blocks[start+4] = blocks[start+4], blocks[start+2]
				case "extra":
					node.Module.Content.Blocks = append(blocks, blocks[start+2], blocks[start+3])
				case "subject-changed":
					blocks[start+1].Paragraph.Runs[0].Text = "Different recorded child"
				}
			}
			var output bytes.Buffer
			err = RenderReaderHTML(&output, doc, options)
			if change == "valid" {
				if err != nil || !strings.Contains(output.String(), "Reviewer one") || !strings.Contains(output.String(), "Recorded name") {
					t.Fatalf("valid sign-off missing: %v", err)
				}
				return
			}
			if err == nil || err.Error() != "Book 2 sign-off does not match the generation credits" || output.Len() != 0 {
				t.Fatalf("%s produced output or wrong error: %v", change, err)
			}
			if change == "subject-changed" {
				encoded, _ := json.Marshal(native.Books[1])
				var request bookdocx.Request
				if err := json.Unmarshal(encoded, &request); err != nil {
					t.Fatal(err)
				}
				copyTestOmissionAuthority(t, native.Books[1], request)
				m := request.Modules["B2-56"]
				start := len(m.Blocks) - len(nativeSignoff(set.Book2.Child, set.Book2.Metadata, set.Book2.SignoffCredits))
				m.Blocks[start+1].Paragraph.Runs[0].Text = "Different recorded child"
				request.Modules["B2-56"] = m
				result, err := RenderReader(context.Background(), request, options)
				if err == nil || err.Error() != "Book 2 sign-off does not match the generation credits" || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.RawDocument != nil || result.PreparedDocument != nil {
					t.Fatalf("altered subject produced output or wrong error: %v", err)
				}
			}
		})
	}
}

func TestBook2SignoffSubjectPresentation(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, credits := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%t/credits=%t", held, credits), func(t *testing.T) {
				s, set := recipeContextFixture(t)
				s.DisplayName = "Synthetic child <recorded>"
				set.Book1.Child.DisplayName, set.Book2.Child.DisplayName = s.DisplayName, s.DisplayName
				set.Book2.Metadata.ReleaseID = "synthetic-release-must-not-print"
				if credits {
					set.Book2.SignoffCredits = []CreditRow{{Role: "Recorded clinician", Name: "Recorded reviewer"}}
				}
				if held {
					s.LinkedSwallowingConcern = true
					feedingTestHold(s, &set)
				}
				native := NativeBindings(s, set)
				options := parentFixtureOptions(t, s, set, native, 2)
				doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
				if err != nil {
					t.Fatal(err)
				}
				var output bytes.Buffer
				if err := RenderReaderHTML(&output, doc, options); err != nil {
					t.Fatal(err)
				}
				markup := output.String()
				start := strings.Index(markup, `data-module="B2-56"`)
				if !credits {
					if start >= 0 {
						t.Fatal("empty sign-off unexpectedly printed")
					}
					return
				}
				if start < 0 {
					t.Fatal("sign-off missing")
				}
				end := strings.Index(markup[start:], "</section>")
				if end < 0 {
					t.Fatal("sign-off section did not end")
				}
				section := markup[start : start+end]
				headerEnd := strings.Index(section, "</thead>")
				if headerEnd < 0 || !strings.Contains(section[:headerEnd], "Synthetic child &lt;recorded&gt;") {
					t.Fatal("sign-off subject is not in repeating header")
				}
				for _, want := range []string{"Synthetic child &lt;recorded&gt;", "Recorded clinician", "Recorded reviewer", "Signature", "Date", `class="write-line"`} {
					if !strings.Contains(section, want) {
						t.Fatalf("sign-off missing %q", want)
					}
				}
				if strings.Contains(section, "synthetic-release-must-not-print") || strings.Contains(section, "Evidence and version") {
					t.Fatal("release metadata printed in sign-off")
				}
			})
		}
	}
}

func TestBook2SignoffLocalizedSnapshot(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			s, set := recipeContextFixture(t)
			set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
			set.Book2.SignoffCredits = []CreditRow{{Role: "Director", Name: "Recorded multiword name"}, {Role: "Dietitian", Name: ""}}
			native := NativeBindings(s, set)
			if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
				t.Fatal(err)
			}
			snapshot, err := native.Book2SignoffExpectation(set.Book2)
			if err != nil {
				t.Fatal(err)
			}
			blocks := native.Books[1].Modules["B2-56"].Blocks
			heading := blocks[len(blocks)-4].Paragraph.Runs[0].Text
			blocks[len(blocks)-4].Paragraph.Runs[0].Text += " changed"
			if _, err := native.Book2SignoffExpectation(set.Book2); err == nil {
				t.Fatal("localized heading change accepted")
			}
			blocks[len(blocks)-4].Paragraph.Runs[0].Text = heading
			label := blocks[len(blocks)-3].Table.Rows[0][1]
			blocks[len(blocks)-3].Table.Rows[0][1] += " changed"
			if _, err := native.Book2SignoffExpectation(set.Book2); err == nil {
				t.Fatal("localized column label change accepted")
			}
			blocks[len(blocks)-3].Table.Rows[0][1] = label
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: language, Book2Signoff: snapshot}
			if err := validateParentBook2Signoff(doc, options); err != nil {
				t.Fatal(err)
			}
			markup := string(readerBody(doc, readerTestLocale(t, language), options))
			start := strings.Index(markup, `data-module="B2-56"`)
			if start < 0 {
				t.Fatal("localized sign-off missing")
			}
			end := strings.Index(markup[start:], "</section>")
			if end < 0 || !strings.Contains(markup[start:start+end], set.Book2.Child.DisplayName) || !strings.Contains(markup[start:start+end], `class="write-line"`) {
				t.Fatal("localized subject or blank sign-off fields missing")
			}
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == "B2-56" {
					node.Module.Content.Blocks = node.Module.Content.Blocks[:len(node.Module.Content.Blocks)-2]
				}
			}
			if err := validateParentBook2Signoff(doc, options); err == nil {
				t.Fatal("missing pair accepted")
			}
		})
	}
}

func TestSignoffLocalizationPreservesRecordedNames(t *testing.T) {
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			s, set := recipeContextFixture(t)
			set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
			set.Book2.SignoffCredits = []CreditRow{{Role: "Senior reviewer", Name: "Recorded multiword name"}}
			native := NativeBindings(s, set)
			if err := LocalizeNative(context.Background(), &native, &translateFakeDrafter{transform: strings.ToUpper}); err != nil {
				t.Fatal(err)
			}
			blocks := native.Books[1].Modules["B2-56"].Blocks
			if got := blocks[len(blocks)-1].Table.Rows[1][0]; got != "Recorded multiword name" {
				t.Fatalf("name changed to %q", got)
			}
			if _, err := native.Book2SignoffExpectation(set.Book2); err != nil {
				t.Fatal(err)
			}
			if err := LocalizeNative(context.Background(), &native, &translateFakeDrafter{transform: strings.ToUpper}); err == nil {
				t.Fatal("already localized source accepted again")
			}
		})
	}
}

func TestWarningPresentationUsesReviewedContainers(t *testing.T) {
	css, err := templateFS.ReadFile("templates/reader.css")
	if err != nil {
		t.Fatal(err)
	}
	styles := string(css)
	for _, selector := range []string{`[data-module="B1-07"]`, `[data-module="B1-08"]`, `[data-module="B1-13"]`, `[data-module="B1-28"]`, `[data-module="B2-02"]`, `.reader-responsive[data-module="B1-28"] .callout.warning`} {
		if !strings.Contains(styles, selector) {
			t.Fatalf("missing reviewed selector %s", selector)
		}
	}
	if strings.Contains(styles, `.reader-module:not([data-module=`) {
		t.Fatal("negative warning scope includes unknown modules")
	}
	if !strings.Contains(styles, `.reader-flow .domain-limit { font-size: 14pt; font-weight: 700;`) {
		t.Fatal("source limitation prominence changed")
	}
	tokens, err := templateFS.ReadFile("templates/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, selector := range []string{`.recipe .safety-band`, `.book2-profile .note.warning`, `.oral-source:is([data-module="B1-44"]`, `.dental-source:is([data-module="B1-42"]`} {
		if !strings.Contains(string(tokens), selector) {
			t.Fatalf("missing scoped Book 2 selector %s", selector)
		}
	}
}

func TestOralTraumaContextRemainsWithEachRow(t *testing.T) {
	markup := oralBody("B1-46", oralBlocks("B1-46"), "")
	start := strings.Index(markup, `data-source="`+oralPrefix+`D1066/T69"`)
	if start < 0 {
		t.Fatal("source trauma table missing")
	}
	end := strings.Index(markup[start:], "</table>")
	if end < 0 {
		t.Fatal("source trauma table did not end")
	}
	table := markup[start : start+end]
	rows := 0
	for _, source := range oralSource.Blocks {
		if source.D == 1066 {
			rows = len(source.Rows) - 1
		}
	}
	if rows == 0 {
		t.Fatal("source trauma rows missing")
	}
	for _, id := range []int{1065, 1067} {
		for _, source := range oralSource.Blocks {
			if source.D == id && strings.Count(table, html.EscapeString(source.Text)) != rows {
				t.Fatalf("source context D%d did not accompany each row", id)
			}
		}
	}
	if !strings.Contains(table, "Knocked-out permanent tooth") {
		t.Fatal("source injury row missing")
	}
}

func TestLocalizedInternalReferenceProjection(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			s, set := recipeContextFixture(t)
			s.LanguageID = language
			set.Book1.Metadata.Language, set.Book2.Metadata.Language = language, language
			first := &set.Book2.MealSections[0].Recipes[0]
			first.SourcePolicy = &casesource.Policy{Version: "synthetic-policy", ContractSHA256: strings.Repeat("c", 64)}
			second := *first
			second.Number, second.RecipeID, second.Title = 2, "SYNTHETIC-002", "Synthetic second dish"
			second.SourcePolicy = nil
			second.Source, second.RecipeVersion = casesource.CandidateSource, strings.Repeat("a", 64)
			second.SourceCandidateID = casesource.CandidateID(second.RecipeVersion, second.RecipeID)
			second.SourceRevision = &casesource.Citation{ArchiveSHA256: second.RecipeVersion, MemberSHA256: strings.Repeat("b", 64), Workbook: "synthetic.xlsx", Sheet: "Recipes", Row: 5, Case: 1, RecipeID: second.RecipeID}
			set.Book2.MealSections[0].Recipes = append(set.Book2.MealSections[0].Recipes, second)
			set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
			set.Book2.SelectionRuns = []SelectionRun{{State: "ran_with_selected_ids", Result: models.EngineResult{Recipes: []models.RankedRecipe{{RecipeID: first.RecipeID, RecipeName: first.Title, Source: first.Source}, {RecipeID: second.RecipeID, RecipeName: second.Title, Source: second.Source}}}}}
			native := NativeBindings(s, set)
			if len(native.internalReferences) < 4 {
				t.Fatalf("missing internal source controls: %d", len(native.internalReferences))
			}
			if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err != nil {
				t.Fatal(err)
			}
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(doc)
			pair := native.PairedReferenceExpectation()
			options := ReaderOptions{Book1: &set.Book1, Book2: &set.Book2, ExpectedBook: 2, ExpectedLanguage: language, PairedReferences: &pair}
			var output bytes.Buffer
			err = RenderReaderHTML(&output, doc, options)
			if language != "en" {
				if err == nil || !strings.Contains(err.Error(), "named reference wording is available only in English") || output.Len() != 0 {
					t.Fatalf("selected localized output was not rejected: %v", err)
				}
				prepared, prepErr := PrepareParentReader(doc, options)
				if prepErr != nil {
					t.Fatal(prepErr)
				}
				copy, copyErr := readerLocale(language)
				if copyErr != nil {
					t.Fatal(copyErr)
				}
				output.WriteString(string(readerBody(prepared, copy)))
			} else if err != nil {
				t.Fatal(err)
			}
			visible := compactNodeText(parseParentHTML(t, output.String()))
			for _, forbidden := range []string{"B2-56", "Immutable revision and source locator", "Derived source contract", "Evidence and version"} {
				if strings.Contains(visible, forbidden) {
					t.Fatalf("internal reference remains: %s", forbidden)
				}
			}
			if !bytes.Contains(raw, []byte("B2-56")) {
				t.Fatal("raw source locator absent")
			}
			after, _ := json.Marshal(doc)
			if !bytes.Equal(raw, after) {
				t.Fatal("raw source changed")
			}
		})
	}
}

func TestInternalReferenceSourceRejectsDrift(t *testing.T) {
	for _, change := range []string{"module", "cell", "owner", "unexpected"} {
		t.Run(change, func(t *testing.T) {
			s, set := recipeContextFixture(t)
			native := NativeBindings(s, set)
			path := nativeModulePath(2, "B2-43") + "/Blocks/0/Paragraph/Runs/0/Text"
			switch change {
			case "module":
				delete(native.Books[1].Modules, "B2-43")
			case "cell":
				native.Books[1].Modules["B2-43"].Blocks[0].Paragraph.Runs[0].Text += " changed"
			case "owner":
				binding := native.fallback.Bindings[path]
				binding.Owner.Source = "changed"
				native.fallback.Bindings[path] = binding
			case "unexpected":
				native.Books[1].Modules["B2-43"].Blocks[0].Paragraph.Runs[0].Text = "Unrecognized reference B2-56"
			}
			if err := LocalizeNative(context.Background(), &native, aidraft.Disabled); err == nil || !strings.Contains(err.Error(), "Book 2 internal reference source") {
				t.Fatalf("%s accepted: %v", change, err)
			}
		})
	}
}

func TestInternalReferenceLocalizationIsSelective(t *testing.T) {
	s, set := recipeContextFixture(t)
	s.LanguageID = "bn"
	set.Book1.Metadata.Language, set.Book2.Metadata.Language = "bn", "bn"
	card := &set.Book2.MealSections[0].Recipes[0]
	card.Safety = "Synthetic safety wording remains visible"
	card.SourcePolicy = &casesource.Policy{Version: "synthetic-policy", ContractSHA256: strings.Repeat("c", 64)}
	native := NativeBindings(s, set)
	if len(native.internalReferences) < 3 {
		t.Fatal("internal source controls missing")
	}
	if err := LocalizeNative(context.Background(), &native, &translateFakeDrafter{transform: strings.ToUpper}); err != nil {
		t.Fatal(err)
	}
	if err := native.verifyInternalReferences(); err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, module := range native.Books[1].Modules {
		for _, entry := range module.Entries {
			for _, block := range entry.Blocks {
				if block.Paragraph != nil && strings.Contains(parentBook2Runs(block.Paragraph.Runs), "SYNTHETIC SAFETY WORDING REMAINS VISIBLE") {
					changed = true
				}
			}
		}
	}
	if !changed {
		t.Fatal("ordinary safety text did not reach the translator")
	}
}

func TestDirectReaderRejectsUnknownBook2References(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%t", legacy), func(t *testing.T) {
			s, set := recipeContextFixture(t)
			set.Book2.MealSections[0].Recipes[0].SourcePolicy = &casesource.Policy{Version: "synthetic-policy", ContractSHA256: strings.Repeat("c", 64)}
			native := NativeBindings(s, set)
			options := parentFixtureOptions(t, s, set, native, 2)
			if legacy {
				options.Book1SourceContract = Book1SourceLegacyUnbound
			}
			valid, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			var positive bytes.Buffer
			if err := RenderReaderHTML(&positive, valid, options); err != nil || positive.Len() == 0 {
				t.Fatalf("valid source rejected: %v", err)
			}
			changes := []string{"paragraph", "table", "entry"}
			if !legacy {
				changes = append(changes, "summary-token-removed", "entry-token-removed", "policy-token-removed", "entry-removed", "entry-duplicate", "entry-moved")
			}
			for _, change := range changes {
				t.Run(change, func(t *testing.T) {
					encoded, _ := json.Marshal(native.Books[1])
					var req bookdocx.Request
					if err := json.Unmarshal(encoded, &req); err != nil {
						t.Fatal(err)
					}
					copyTestOmissionAuthority(t, native.Books[1], req)
					m := req.Modules["B2-43"]
					switch change {
					case "paragraph":
						m.Blocks[0].Paragraph.Runs[0].Text += " changed"
					case "table":
						m.Blocks = append(m.Blocks, nativeTable([]string{"Unrecognized B2-56"}))
					case "summary-token-removed":
						m.Blocks[0].Paragraph.Runs[0].Text = "Unrecognized provenance"
					case "entry", "entry-token-removed", "policy-token-removed", "entry-removed", "entry-duplicate", "entry-moved":
						changed := false
						for key, module := range req.Modules {
							for i := range module.Entries {
								if change == "entry-removed" {
									module.Entries = nil
									module.Gap = "No eligible recipe"
									changed = true
									break
								}
								if change == "entry-moved" {
									module.Entries[i].Blocks[3], module.Entries[i].Blocks[4] = module.Entries[i].Blocks[4], module.Entries[i].Blocks[3]
									changed = true
									break
								}
								if change == "entry-duplicate" {
									module.Entries[i].Blocks = append(module.Entries[i].Blocks, module.Entries[i].Blocks[4])
									changed = true
									break
								}
								for j := range module.Entries[i].Blocks {
									p := module.Entries[i].Blocks[j].Paragraph
									if p != nil && ((change == "policy-token-removed" && strings.Contains(parentBook2Runs(p.Runs), "Derived source contract:")) || (change != "policy-token-removed" && strings.Contains(parentBook2Runs(p.Runs), "Immutable revision and source locator: B2-56"))) {
										if change == "entry" {
											p.Runs[0].Text += " changed"
										} else {
											p.Runs[0].Text = "Unrecognized provenance"
										}
										changed = true
									}
								}
							}
							req.Modules[key] = module
						}
						if !changed {
							t.Fatal("source entry control missing")
						}
					}
					if change == "paragraph" || change == "table" || change == "summary-token-removed" {
						req.Modules["B2-43"] = m
					}
					docReq := req
					if change == "entry-removed" {
						docReq = native.Books[1]
					}
					doc, err := bookdocx.ReadContent(context.Background(), docReq)
					if err != nil {
						t.Fatal(err)
					}
					if change == "entry-removed" {
						for i := range doc.Nodes {
							module := doc.Nodes[i].Module
							if module != nil && len(module.Content.Entries) != 0 {
								module.Content.Entries = nil
							}
						}
					}
					var output bytes.Buffer
					const want = "Book 2 internal reference source is unavailable or changed"
					if err := RenderReaderHTML(&output, doc, options); err == nil || err.Error() != want || output.Len() != 0 {
						t.Fatalf("HTML output or wrong guard: %v", err)
					}
					result, err := RenderReader(context.Background(), req, options)
					readerWant := want
					if change == "entry-removed" {
						readerWant = "reader content: recipe pair destination is absent"
					}
					if err == nil || err.Error() != readerWant || len(result.HTML) != 0 || len(result.PDF) != 0 || len(result.DOCX) != 0 || result.RawDocument != nil || result.PreparedDocument != nil {
						t.Fatalf("reader output or wrong guard: %v", err)
					}
				})
			}
		})
	}
}

func TestDirectReaderReferenceSourceOccurrences(t *testing.T) {
	s, set := recipeContextFixture(t)
	first := set.Book2.MealSections[0].Recipes[0]
	second := first
	second.Number = 2
	second.Title = "Synthetic second source"
	second.RecipeVersion = "synthetic-second-version"
	set.Book2.MealSections = []MealSection{{Title: "Snack", Recipes: []RecipeCard{first}}, {Title: "Evening snack", Recipes: []RecipeCard{second}}}
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	native := NativeBindings(s, set)
	doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := validateParentBook2References(doc, ReaderOptions{Book2: &set.Book2}); err != nil {
		t.Fatalf("distinct source identities rejected: %v", err)
	}

	set.Book2.MealSections[1].Recipes[0] = first
	set.RecipeReferences, _ = buildRecipeReferences(set.Book2)
	native = NativeBindings(s, set)
	if _, err := bookdocx.ReadContent(context.Background(), native.Books[1]); err == nil {
		t.Fatal("duplicate source identity in one module was accepted")
	}
}

func TestDirectReaderReferenceEmptyAndHeld(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held=%t", held), func(t *testing.T) {
			s, set := recipeContextFixture(t)
			if held {
				s.LinkedSwallowingConcern = true
				feedingTestHold(s, &set)
			} else {
				set.Book2.MealSections = nil
				set.RecipeReferences = nil
			}
			native := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), native.Books[1])
			if err != nil {
				t.Fatal(err)
			}
			if err := validateParentBook2References(doc, ReaderOptions{Book2: &set.Book2}); err != nil {
				t.Fatalf("valid view rejected: %v", err)
			}
		})
	}
}

func TestReaderTargetedPresentationRetainsSource(t *testing.T) {
	for _, code := range []string{"en", "bn", "hi", "unknown"} {
		table := bookdocx.Table{Header: true, Writable: true, Rows: [][]string{{"Current profile", "Personalized summary"}, {"Language", code}}}
		before, _ := json.Marshal(table)
		var out strings.Builder
		readerBlocks(&out, []bookdocx.Block{{Table: &table}}, "B1-01", nil)
		want := map[string]string{"en": "English", "bn": "বাংলা", "hi": "हिन्दी", "unknown": "unknown"}[code]
		if !strings.Contains(out.String(), want) {
			t.Fatalf("language %q missing %q", code, want)
		}
		after, _ := json.Marshal(table)
		if !bytes.Equal(before, after) {
			t.Fatal("language source changed")
		}
	}
	tracker := nativeTracker(TrackerSpec{Columns: []string{"Parent priority", "target date", "notes"}, Rows: 4})
	var out strings.Builder
	readerBlocks(&out, tracker, "B1-62", nil)
	if strings.Contains(out.String(), `reader-intro-row`) || !strings.Contains(out.String(), "Parent priority") || !strings.Contains(out.String(), `class="write-line"`) {
		t.Fatal("empty tracker prompt or writing fields changed")
	}
	for _, evidence := range []string{"", "Recorded evidence"} {
		book := Book2{SafetySOP: []SafetyGuideline{{SOPID: "SOP-01", Area: "Recorded area", Rule: "Recorded safety rule", Status: "Recorded status", EvidenceTitle: evidence, EvidenceAuthority: "Recorded authority", EvidenceYear: "2020", SourceURL: "https://example.test/source"}}}
		blocks := nativeSafety(book)
		before, _ := json.Marshal(blocks)
		out.Reset()
		readerBlocks(&out, blocks, "B2-07", nil)
		for _, want := range []string{"SOP-01", "Recorded area", "Recorded safety rule", "Recorded status"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("safety content missing %q", want)
			}
		}
		for _, forbidden := range []string{"Evidence title", "Evidence authority", "Evidence year", "Source URL", "Recorded evidence", "Recorded authority", "example.test"} {
			if strings.Contains(out.String(), forbidden) {
				t.Fatalf("evidence printed %q", forbidden)
			}
		}
		after, _ := json.Marshal(blocks)
		if !bytes.Equal(before, after) {
			t.Fatal("safety source changed")
		}
	}
}
