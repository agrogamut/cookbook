package casesource

import (
	"strconv"
	"testing"
)

func TestSwallowingSourcesRequireRecordedPlanAndCompatibility(t *testing.T) {
	for _, source := range []struct {
		name  string
		bytes []byte
		final bool
	}{
		{"original", delivery(t), false},
		{"final", bengaliDelivery(t), true},
	} {
		t.Run(source.name, func(t *testing.T) {
			archiveHash := hash(source.bytes)
			members, err := packageFiles(source.bytes, 128)
			if err != nil {
				t.Fatal(err)
			}
			counts := map[int]int{}
			for name, member := range members {
				match := memberName.FindStringSubmatch(name)
				if len(match) != 2 {
					t.Fatalf("unrecognized workbook: %s", name)
				}
				caseNumber, err := strconv.Atoi(match[1])
				if err != nil {
					t.Fatal(err)
				}
				if caseNumber != 24 && caseNumber != 54 && caseNumber != 55 {
					continue
				}
				data, err := readMember(member)
				if err != nil {
					t.Fatal(err)
				}
				memberHash := hash(data)
				remaining := uint64(maxExpanded)
				workbook, err := parseWorkbookFormat(data, caseNumber, &remaining, source.final)
				if err != nil {
					t.Fatal(err)
				}
				for _, sheet := range workbook.Sheets {
					if sheet.Name != "Recipe_Master" {
						continue
					}
					for _, row := range sheet.Rows {
						if row.RecipeID == "" {
							continue
						}
						fields := Fields(sheet, row)
						citation := Citation{ArchiveSHA256: archiveHash, MemberSHA256: memberHash, Workbook: name, Case: caseNumber, Sheet: sheet.Name, Row: row.Number, RecipeID: row.RecipeID}
						recipe := Recipe{CandidateID: CandidateID(citation.ArchiveSHA256, row.RecipeID), Citation: citation, Fields: fields}
						if source.final {
							policy, err := finalPolicy(fields, row.Ingredients)
							if err != nil {
								t.Fatal(err)
							}
							recipe.Policy = &policy
						}
						age, err := strconv.Atoi(fields["Min_Age_Months"])
						if err != nil {
							t.Fatal(err)
						}
						gaps := Assess(recipe, Input{AgeMonths: age})
						found := false
						for _, gap := range gaps {
							if gap.Code == "rule_unmapped" || gap.Code == "age_excluded" || gap.Code == "age_unknown" {
								t.Fatalf("%s: prerequisite check masked by %s", row.RecipeID, gap.Code)
							}
							if gap.Code != "source_prerequisite" {
								continue
							}
							if gap.Field != "Book1_Use" || gap.Evidence == "" || gap.Evidence != fields["Book1_Use"] || gap.Source != citation {
								t.Fatalf("%s: missing exact source evidence: %+v", row.RecipeID, gap)
							}
							found = true
						}
						if !found {
							t.Fatalf("%s: recipe passed without recorded swallowing requirements: %+v", row.RecipeID, gaps)
						}
						counts[caseNumber]++
					}
				}
			}
			for _, caseNumber := range []int{24, 54, 55} {
				if counts[caseNumber] != 100 {
					t.Fatalf("case %d: checked %d recipes, want 100", caseNumber, counts[caseNumber])
				}
			}
			t.Logf("300 swallowing rows retain sourced prerequisites: %v", counts)
		})
	}
}
