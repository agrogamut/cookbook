package book

import (
	"fmt"

	"github.com/madamgy/recipie/internal/bookdocx"
)

const missingFeedingSafetyGuidance = "No feeding-stage choking guidance is available for the recorded age."

func (b Book2) FeedingSafetyGap() string {
	if len(b.FeedingSafetyGuidance()) == 0 {
		return missingFeedingSafetyGuidance
	}
	return ""
}

func validateParentFeedingSafety(options ReaderOptions) error {
	if b := options.Book2; b != nil && len(b.FeedingSafetySources) == 0 && len(b.ChokingHazards) > 0 {
		return fmt.Errorf("parent feeding safety source age scope is unavailable")
	}
	return nil
}

func nativeFeedingSafety(b Book2) []bookdocx.Block {
	blocks := []bookdocx.Block{nativeText(b.HoneyRule)}
	if gap := b.FeedingSafetyGap(); gap != "" {
		return append(blocks, nativeAbsentText("B2-08", gap))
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
