package book

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/models"
)

func navigationPreparedFixture(t *testing.T, number int, language string) bookdocx.ReaderDocument {
	t.Helper()
	doc := readerFixture(t, number, language)
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil {
			scope := navigationScopeSources[m.Code]
			if m.Code >= "B2-16" && m.Code <= "B2-27" || m.Code >= "B2-29" && m.Code <= "B2-31" {
				scope = navigationIndexScope
			}
			if scope != "" {
				m.Content.Blocks = append(m.Content.Blocks, nativeText(scope))
			}
		}
	}
	if err := prepareParentClaims(&doc); err != nil {
		t.Fatal(err)
	}
	if err := prepareParentBook2Prose(&doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestNavigationPurposeRepeatedScopeKeepsEverySource(t *testing.T) {
	part := bookdocx.ContentsPart{Modules: []string{"B2-16", "B2-17"}}
	modules := map[string]*bookdocx.ReaderModule{}
	for _, code := range part.Modules {
		modules[code] = &bookdocx.ReaderModule{Code: code, Content: bookdocx.Module{Blocks: []bookdocx.Block{nativeText(navigationIndexScope)}}}
	}
	purpose, slots, err := navigationPurposeCoverage(part, modules)
	if err != nil || purpose != navigationIndexScope || strings.Join(slots, ",") != "B2-16.output.blocks/0,B2-17.output.blocks/0" {
		t.Fatalf("repeated scope lost text or source: %q %v %v", purpose, slots, err)
	}
	modules["B2-17"].Content.Blocks = []bookdocx.Block{nativeText("Changed scope")}
	if _, _, err := navigationPurposeCoverage(part, modules); err == nil {
		t.Fatal("changed repeated source was accepted")
	}
}

func navigationTestPurposeCell(t *testing.T, doc *bookdocx.ReaderDocument, row string) *[]bookdocx.ReaderParagraph {
	t.Helper()
	for _, node := range doc.Nodes {
		if node.Table == nil {
			continue
		}
		for i := range node.Table.Rows {
			r := &node.Table.Rows[i]
			if len(r.Cells) == 3 && len(r.Cells[0]) == 1 && r.Cells[0][0].SourceSlot == row+"/c1/p1" {
				return &r.Cells[2]
			}
		}
	}
	t.Fatal("missing test contents row " + row)
	return nil
}

func TestNavigationPurposeGuardedOmissions(t *testing.T) {
	for _, language := range []string{"en", "bn", "hi"} {
		for _, number := range []int{1, 2} {
			t.Run(fmt.Sprintf("%d-%s", number, language), func(t *testing.T) {
				doc := navigationPreparedFixture(t, number, language)
				nav, err := nativeNavigation(doc)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range nav.Contents {
					if entry.Purpose == "" || len(entry.PurposeSlots) == 0 {
						t.Fatalf("incomplete contents purpose: %+v", entry)
					}
				}
				row := 3
				if number == 2 {
					row = 6
				}
				if !strings.HasPrefix(nav.Contents[row-2].PurposeSlots[0], fmt.Sprintf("B%d-", number)) {
					t.Fatal("omitted approval claim restored")
				}
			})
		}
	}
}

func TestNavigationPurposeRejectsUnknownBlankAndChangedText(t *testing.T) {
	for _, value := range []string{"", "Changed source purpose"} {
		doc := navigationPreparedFixture(t, 1, "en")
		cell := navigationTestPurposeCell(t, &doc, "master/book1/en/v1/t1/r2")
		parentBook2Replace(&(*cell)[0].Runs, value)
		if _, err := nativeNavigation(doc); err == nil {
			t.Fatalf("accepted unguarded purpose %q", value)
		}
	}
}

func TestNavigationPurposeRejectsRestoredClaimsAndMissingCoverage(t *testing.T) {
	for _, change := range []string{"restored", "empty"} {
		doc := navigationPreparedFixture(t, 1, "en")
		if change == "restored" {
			cell := navigationTestPurposeCell(t, &doc, "master/book1/en/v1/t1/r3")
			*cell = []bookdocx.ReaderParagraph{{Paragraph: bookdocx.Paragraph{Runs: []bookdocx.Run{{Text: "Summarize the approved child profile before planning."}}}}}
		} else {
			for _, node := range doc.Nodes {
				if m := node.Module; m != nil && (m.Code == "B1-05" || m.Code == "B1-06" || m.Code == "B1-07" || m.Code == "B1-08") {
					m.Content = bookdocx.Module{}
				}
			}
		}
		if _, err := nativeNavigation(doc); err == nil {
			t.Fatalf("accepted %s purpose coverage", change)
		}
	}
}

func TestNavigationPurposeHeldBook1RequiresHoldSource(t *testing.T) {
	doc := navigationPreparedFixture(t, 1, "en")
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil && m.Code == "B1-03" {
			m.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}}
		}
	}
	if err := prepareParentHeldContext(&doc); err != nil {
		t.Fatal(err)
	}
	nav, err := nativeNavigation(doc)
	if err != nil {
		t.Fatal(err)
	}
	if nav.Contents[4].Purpose != models.SwallowingReviewMessage || strings.Join(nav.Contents[4].PurposeSlots, ",") != "B1-03.output.blocks/0" {
		t.Fatal("held schedule purpose lost its exact source")
	}
	doc.RecipeReferences = []bookdocx.RecipeReference{{Number: 1}}
	if _, err := nativeNavigation(doc); err == nil {
		t.Fatal("accepted selected recipe references during a hold")
	}
}

func TestNavigationPurposeUsesVisibleGapAndWritingForm(t *testing.T) {
	doc := navigationPreparedFixture(t, 1, "en")
	*navigationTestPurposeCell(t, &doc, "master/book1/en/v1/t1/r3") = nil
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil {
			switch m.Code {
			case "B1-05":
				m.Content.Suppressed = true
			case "B1-06":
				m.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(" \t")}}
			case "B1-07":
				m.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeWritingTable([]string{"Observation"}, nil, 2)}}
			}
		}
	}
	nav, err := nativeNavigation(doc)
	if err != nil {
		t.Fatal(err)
	}
	entry := nav.Contents[1]
	if strings.Contains(entry.Purpose, "source gap B1-05") || !strings.Contains(entry.Purpose, "source gap B1-08") || strings.Join(entry.PurposeSlots, ",") != "B1-07.title,B1-08.output.gap" {
		t.Fatalf("purpose does not describe retained content: %+v", entry)
	}
}

func TestNavigationPurposeHeldBook2UsesRetainedRoles(t *testing.T) {
	manifest, err := bookdocx.Bindings(2, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	req := bookdocx.Request{Book: 2, Language: "en", Version: "v1", Modules: map[string]bookdocx.Module{}}
	for _, binding := range manifest.Bindings {
		req.Modules[binding.Code] = bookdocx.Module{Gap: "source gap " + binding.Code}
	}
	for number := 9; number <= 54; number++ {
		req.Modules[fmt.Sprintf("B2-%02d", number)] = bookdocx.Module{Suppressed: true, Gap: models.SwallowingReviewMessage}
	}
	req.Modules["B2-03"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(models.SwallowingReviewMessage)}}
	heading := nativeText("Director")
	heading.Role = "signoff-heading"
	table := nativeWritingTable([]string{"Printed name", "Signature", "Date"}, [][]string{{"Synthetic signatory", "", ""}}, 0)
	table.Role = "signoff-table"
	req.Modules["B2-56"] = bookdocx.Module{Blocks: []bookdocx.Block{nativeText("Hidden provenance"), heading, table}}
	doc, err := bookdocx.ReadContent(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	nav, err := nativeNavigation(doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(nav.Contents) != 3 || nav.Contents[0].Purpose != models.SwallowingReviewMessage || nav.Contents[2].Purpose != "source gap B2-55; Director" {
		t.Fatalf("held contents do not match retained sections: %+v", nav.Contents)
	}
	if strings.Join(nav.Contents[2].PurposeSlots, ",") != "B2-55.output.gap,B2-56.output.blocks/1" {
		t.Fatal("held sign-off purpose lacks exact display provenance")
	}
	for _, node := range doc.Nodes {
		if m := node.Module; m != nil && m.Code == "B2-03" {
			m.Content.Blocks = []bookdocx.Block{nativeText("Changed hold message")}
		}
	}
	if _, err := nativeNavigation(doc); err == nil {
		t.Fatal("held purposes accepted without their exact hold source")
	}
}

func TestNavigationPurposeRejectsMissingRetainedPart(t *testing.T) {
	doc := navigationPreparedFixture(t, 2, "en")
	parts, err := bookdocx.MasterContents(2, "en", "v1")
	if err != nil {
		t.Fatal(err)
	}
	part := parts[0]
	var nodes []bookdocx.ReaderNode
	for _, node := range doc.Nodes {
		if node.Paragraph != nil && node.Paragraph.SourceSlot == part.HeadingSlot {
			continue
		}
		if table := node.Table; table != nil {
			var rows []bookdocx.ReaderRow
			for _, row := range table.Rows {
				if len(row.Cells) == 3 && len(row.Cells[0]) == 1 && row.Cells[0][0].SourceSlot == part.RowSlot+"/c1/p1" {
					continue
				}
				rows = append(rows, row)
			}
			table.Rows = rows
		}
		nodes = append(nodes, node)
	}
	doc.Nodes = nodes
	if _, err := nativeNavigation(doc); err == nil {
		t.Fatal("silently dropped a retained part from contents")
	}
}

func TestNavigationPurposeReplacesUnsupportedNonblankPromises(t *testing.T) {
	for _, tc := range []struct {
		book int
		rows []int
	}{{1, []int{5, 6}}, {2, []int{2, 4, 5, 7, 10}}} {
		doc := navigationPreparedFixture(t, tc.book, "en")
		nav, err := nativeNavigation(doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range tc.rows {
			entry := nav.Contents[row-2]
			if entry.Purpose == "" || len(entry.PurposeSlots) == 0 || strings.HasPrefix(entry.PurposeSlots[0], "master/") {
				t.Fatalf("book %d row %d restored a promise instead of retained coverage: %+v", tc.book, row, entry)
			}
		}
	}
}

func TestNavigationPurposeScopeMustMatchRetainedSource(t *testing.T) {
	for _, code := range []string{"B1-14", "B1-15", "B1-16", "B1-19", "B2-16", "B2-29"} {
		t.Run(code, func(t *testing.T) {
			book := 1
			if strings.HasPrefix(code, "B2") {
				book = 2
			}
			doc := navigationPreparedFixture(t, book, "en")
			want := navigationScopeSources[code]
			if want == "" {
				want = navigationIndexScope
			}
			var module *bookdocx.ReaderModule
			for _, node := range doc.Nodes {
				if node.Module != nil && node.Module.Code == code {
					module = node.Module
				}
			}
			if module == nil {
				t.Fatal("fixture module missing")
			}
			module.Content = bookdocx.Module{Blocks: []bookdocx.Block{nativeText(want)}}
			nav, err := nativeNavigation(doc)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range nav.Contents {
				if strings.Contains(entry.Purpose, want) && strings.Contains(strings.Join(entry.PurposeSlots, ","), code+".output.blocks/0") {
					found = true
				}
			}
			if !found {
				t.Fatal("retained scope and its exact location were lost")
			}
			module.Content.Blocks[0] = nativeText(want + " changed")
			if _, err := nativeNavigation(doc); err == nil {
				t.Fatal("changed scope silently became a broader title")
			}
		})
	}
}
