package book

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/profile"
)

func TestNativeVeganDeclarationRequiresAffirmativeRecord(t *testing.T) {
	for _, vegan := range []bool{false, true} {
		t.Run(map[bool]string{false: "unrecorded", true: "recorded yes"}[vegan], func(t *testing.T) {
			s := profile.Stored{DisplayName: "Synthetic food record", DietType: "Vegetarian", Vegan: vegan, RegionCulture: "Recorded region", CuisineCode: "Recorded cuisine", ReligiousRestriction: "Recorded restriction", BudgetBand: "Recorded budget"}
			before, _ := json.Marshal(s)
			native := NativeBindings(s, Set{AsOf: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)})
			want := [][]string{{"Diet", s.DietType}}
			if vegan {
				want = append(want, []string{"Vegan declaration", "Yes"})
			}
			want = append(want, []string{"Region", s.RegionCulture}, []string{"Cuisine", s.CuisineCode}, []string{"Religious restriction", s.ReligiousRestriction}, []string{"Budget band", s.BudgetBand})
			for number, code := range []string{"B1-06", "B2-02"} {
				module := native.Books[number].Modules[code]
				if len(module.Blocks) == 0 || module.Blocks[0].Table == nil || !reflect.DeepEqual(module.Blocks[0].Table.Rows, want) {
					t.Fatalf("%s changed recorded food values or asserted an unrecorded negative", code)
				}
			}
			after, _ := json.Marshal(s)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("profile or engine input changed")
			}
		})
	}
}
