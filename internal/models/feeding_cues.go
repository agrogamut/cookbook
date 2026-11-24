package models

import "strings"

const FeedingCueConcernField = "Force_Feeding_or_Cue_Issue"

// HasFeedingCueConcern matches CR-FEED-001 on the already time-filtered engine input.
func (p ChildProfile) HasFeedingCueConcern() bool {
	return strings.EqualFold(p.ClinicalFlags[FeedingCueConcernField], "Present")
}
