package book

import (
	"strings"

	"github.com/madamgy/recipie/internal/bookdocx"
)

func nativeFeedingSafety(b Book2) []bookdocx.Block {
	blocks := []bookdocx.Block{nativeText(b.HoneyRule)}
	if len(b.FeedingSafetySources) == 0 {
		return append(blocks, nativeText(strings.Join(b.ChokingHazards, "\n")))
	}
	for _, stage := range b.FeedingSafetyGuidance() {
		rows := [][]string{{"Age", stage.DisplayAge}, {"Choking safety", stage.ChokingControl}}
		if stage.StageCode == "AF00" && stage.HardExclusion != "" {
			rows = append(rows, []string{"Source limitation", stage.HardExclusion})
		}
		rows = append(rows, []string{"Source review status", stage.ReviewStatus})
		blocks = append(blocks, nativeTable(rows...))
	}
	return blocks
}
