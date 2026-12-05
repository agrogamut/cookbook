package handlers

import (
	"fmt"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

type profileDetailsDTO struct {
	profileDTO
	Growth             []generateGrowthDTO         `json:"growth"`
	GrowthCalculations []profile.GrowthCalculation `json:"growth_calculations"`
	Conditions         []generateConditionDTO      `json:"conditions"`
	Preferences        []preferenceDTO             `json:"preferences"`
	GrowthRevision     string                      `json:"growth_revision"`
	GrowthPlanRevision string                      `json:"growth_plan_revision"`
}

type preferenceDTO struct {
	IngredientID string `json:"ingredient_id"`
	Kind         string `json:"kind"`
	EnteredBy    string `json:"entered_by,omitempty"`
}

func optionalDate(d *time.Time) string {
	if d == nil {
		return ""
	}
	return d.UTC().Format(dateLayout)
}

func toProfileDetailsDTO(s profile.Stored) profileDetailsDTO {
	d := profileDetailsDTO{profileDTO: toDTO(s), Growth: []generateGrowthDTO{}, Conditions: []generateConditionDTO{}, Preferences: []preferenceDTO{}}
	d.GrowthRevision = s.GrowthRevision
	d.GrowthCalculations = profile.CalculateGrowth(s)
	d.GrowthPlanRevision = profile.GrowthPlanRevision(s.GrowthPlan)
	for _, g := range s.Growth {
		d.Growth = append(d.Growth, generateGrowthDTO{
			MeasurementPosition: g.MeasurementPosition, Edema: g.Edema,
			MeasuredOn: g.MeasuredOn.UTC().Format(dateLayout), WeightKg: g.WeightKg, HeightCm: g.HeightCm,
			HeadCircumferenceCm: g.HeadCircumferenceCm, BMIForAgeZ: g.BMIForAgeZ,
			WeightForAgeZ: g.WeightForAgeZ, HeightForAgeZ: g.HeightForAgeZ,
			Interpretation: g.Interpretation, MeasuredBy: g.MeasuredBy,
			ExactValues: g.ExactValues,
		})
	}
	for _, c := range s.Conditions {
		d.Conditions = append(d.Conditions, generateConditionDTO{
			TriggerField: c.TriggerField, FlagValue: c.FlagValue, Class: c.Class,
			OnsetDate: optionalDate(c.OnsetDate), ExpiresAfterDays: c.ExpiresAfterDays,
			SpecialistTargetID: c.SpecialistTargetID, EnteredBy: c.EnteredBy,
		})
	}
	for _, p := range s.Preferences {
		d.Preferences = append(d.Preferences, preferenceDTO{p.IngredientID, p.Kind, p.EnteredBy})
	}
	return d
}

func (d profileDetailsDTO) toStored() (profile.Stored, error) {
	s, err := (generateRequest{profileDTO: d.profileDTO, Growth: d.Growth, Conditions: d.Conditions}).toStored()
	if err != nil {
		return profile.Stored{}, err
	}
	s.GrowthRevision = d.GrowthRevision
	s.GrowthPlanRevision = d.GrowthPlanRevision
	for _, p := range d.Preferences {
		if p.Kind != "like" && p.Kind != "dislike" && p.Kind != "accepted" {
			return profile.Stored{}, fmt.Errorf("preference kind %q must be like, dislike or accepted", p.Kind)
		}
		s.Preferences = append(s.Preferences, profile.Preference{IngredientID: p.IngredientID, Kind: p.Kind, EnteredBy: p.EnteredBy})
	}
	for _, c := range s.Conditions {
		if c.Class != "acute" && c.Class != "chronic" && c.Class != "congenital" {
			return profile.Stored{}, fmt.Errorf("condition %s: class must be acute, chronic or congenital", c.TriggerField)
		}
		if c.Class == "acute" && c.OnsetDate == nil {
			return profile.Stored{}, fmt.Errorf("condition %s: acute class requires onset_date", c.TriggerField)
		}
	}
	return s, nil
}
