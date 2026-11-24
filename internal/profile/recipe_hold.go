package profile

import "github.com/madamgy/recipie/internal/models"

func (s Stored) HasRecordedSwallowingConcern() bool {
	if s.LinkedSwallowingConcern {
		return true
	}
	for _, condition := range s.Conditions {
		if models.IsSwallowingConcern(condition.TriggerField, condition.FlagValue) {
			return true
		}
	}
	return false
}
