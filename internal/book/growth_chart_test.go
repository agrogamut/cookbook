package book

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/growth"
	"github.com/madamgy/recipie/internal/profile"
	"github.com/madamgy/recipie/internal/whochart"
)

func chartFixture(sex string, days int) profile.Stored {
	dob := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	w, h, hc := 15.0, 95.0, 48.0
	if days > growth.MaxAgeDays {
		w, h = 22, 118
	}
	edema := false
	return profile.Stored{Sex: sex, DateOfBirth: dob, Growth: []profile.GrowthMeasurement{{MeasuredOn: dob.AddDate(0, 0, days), WeightKg: &w, HeightCm: &h, HeadCircumferenceCm: &hc, MeasurementPosition: growth.Standing, Edema: &edema}}}
}

func bindChartFixture(set *Set, s profile.Stored) {
	set.Book1.Child.Sex, set.Book1.Child.DateOfBirth = s.Sex, s.DateOfBirth.Format("2006-01-02")
	set.Book2.Child = set.Book1.Child
	for i := range set.Book1.Sections {
		if set.Book1.Sections[i].BlockID == "B1-003" {
			set.Book1.Sections[i].Growth = growthRows(s.Growth)
		}
	}
	attachCalculatedGrowth(&set.Book1, s)
}

func chartImages(blocks []bookdocx.Block) int {
	n := 0
	for _, block := range blocks {
		if block.Image != nil {
			n++
		}
	}
	return n
}

func TestWHOChartHistoricalUnknownsAndRecordedScores(t *testing.T) {
	s := chartFixture("female", 1000)
	s.Growth[0].MeasurementPosition = ""
	s.Growth[0].Edema = nil
	z := 99.123
	s.Growth[0].WeightForAgeZ = &z
	before, _ := json.Marshal(s)
	blocks, gaps, err := growthChartBlocks(profile.CalculateGrowth(s))
	if err != nil {
		t.Fatal(err)
	}
	if chartImages(blocks) != 1 {
		t.Fatalf("unknown metadata produced %d charts", chartImages(blocks))
	}
	if !strings.Contains(strings.Join(gaps, " "), "edema_unknown") || !strings.Contains(strings.Join(gaps, " "), "measurement_position_unknown") {
		t.Fatalf("unknowns missing: %v", gaps)
	}
	text, _ := json.Marshal(blocks)
	if bytes.Contains(text, []byte("99.123")) {
		t.Fatal("recorded score used as a chart point")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("chart calculation changed recorded profile")
	}
}

func TestWHOChartAllEligibleIndicatorsBothReferencesAndSexes(t *testing.T) {
	for _, sex := range []string{"male", "female"} {
		t.Run(sex, func(t *testing.T) {
			s := chartFixture(sex, 1000)
			older := chartFixture(sex, 2400)
			s.Growth = append(s.Growth, older.Growth...)
			blocks, _, err := growthChartBlocks(profile.CalculateGrowth(s))
			if err != nil {
				t.Fatal(err)
			}
			if chartImages(blocks) != 8 {
				t.Fatalf("images=%d, want5under5 +3older", chartImages(blocks))
			}
			for _, b := range blocks {
				if b.Image != nil && (!strings.Contains(b.Image.Alt, sex) || !strings.HasPrefix(b.Source, "who-chart/")) {
					t.Fatal("chart sex/source identity missing")
				}
			}
		})
	}
}

func TestWHOChartUsesEffectiveLengthAndPreservesUnsupportedEndpoints(t *testing.T) {
	s := chartFixture("male", 730)
	h, w := 84.3, 11.5
	s.Growth[0].HeightCm = &h
	s.Growth[0].WeightKg = &w
	calculations := profile.CalculateGrowth(s)
	blocks, gaps, err := growthChartBlocks(calculations)
	if err != nil {
		t.Fatal(err)
	}
	if chartImages(blocks) != 5 {
		t.Fatalf("eligible transition charts missing: %v", gaps)
	}
	found := false
	for _, b := range blocks {
		if b.Table != nil {
			for _, row := range b.Table.Rows {
				if reflect.DeepEqual(row, []string{calculations[0].MeasuredOn, "730 days", "85 cm"}) {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("effective85cm length was not plotted")
	}
	for _, day := range []int{1827, 1856, 3682, 6970, 6971} {
		s := chartFixture("male", day)
		_, gaps, err := growthChartBlocks(profile.CalculateGrowth(s))
		if err != nil {
			t.Fatal(err)
		}
		if len(gaps) == 0 {
			t.Fatalf("day%d hidden boundary", day)
		}
		if day == 1827 || day == 1856 {
			b, g, err := growthChartBlocks(profile.CalculateGrowth(s))
			if err != nil {
				t.Fatal(err)
			}
			if chartImages(b) != 0 || !strings.Contains(strings.Join(g, " "), "outside published chart axis") {
				t.Fatalf("day%d invented endpoint: %v", day, g)
			}
		}
	}
}

func TestWHOChartRejectsTamperedCalculationSnapshots(t *testing.T) {
	s := chartFixture("male", 1000)
	for _, change := range []string{"flag_missing", "flagged", "provenance", "off_scale", "sex", "unit"} {
		t.Run(change, func(t *testing.T) {
			c := profile.CalculateGrowth(s)
			for i := range c[0].Result.Scores {
				x := &c[0].Result.Scores[i]
				if x.Status != "derived" {
					t.Fatal("fixture must be derived")
				}
				switch change {
				case "flag_missing":
					x.Flagged = nil
				case "flagged":
					v := true
					x.Flagged = &v
				case "provenance":
					x.Provenance = nil
				case "off_scale":
					x.Provenance.Measurement = 1e6
				case "sex":
					x.Provenance.Sex = "female"
				case "unit":
					x.Provenance.Unit = "incorrect"
				}
			}
			b, g, err := growthChartBlocks(c)
			if err != nil {
				t.Fatal(err)
			}
			if chartImages(b) != 0 || len(g) != 5 {
				t.Fatalf("unsafe chart emitted: %d %v", chartImages(b), g)
			}
		})
	}
}

func TestWHOChartFreshFlaggedAndOffScaleCalculations(t *testing.T) {
	tables, err := whochart.Tables()
	if err != nil {
		t.Fatal(err)
	}
	var geometry whochart.Geometry
	for _, table := range tables {
		if table.Source.Indicator == string(growth.HeadCircumferenceForAge) && table.Source.Sex == "male" {
			geometry, err = table.Geometry()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if geometry.MinValue != 29 || geometry.MaxValue != 57 {
		t.Fatalf("unexpected published HC chart bounds: %+v", geometry)
	}
	for _, tc := range []struct {
		name    string
		hc      float64
		flagged bool
		visible bool
		gap     string
	}{
		{"visible", 56, false, true, ""},
		{"off_scale", 58, false, false, "outside visible measurement range; point not clamped"},
		{"flagged", 60, true, false, "calculation flagged; point not plotted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := chartFixture("male", 1826)
			s.Growth[0].WeightKg, s.Growth[0].HeightCm = nil, nil
			s.Growth[0].MeasurementPosition, s.Growth[0].Edema = "", nil
			s.Growth[0].HeadCircumferenceCm = &tc.hc
			before, _ := json.Marshal(s)
			calculations := profile.CalculateGrowth(s)
			if len(calculations) != 1 || !calculations[0].Valid() {
				t.Fatal("fresh calculation must pass snapshot validation")
			}
			var hc *growth.Score
			for i := range calculations[0].Result.Scores {
				if calculations[0].Result.Scores[i].Indicator == growth.HeadCircumferenceForAge {
					hc = &calculations[0].Result.Scores[i]
				}
			}
			if hc == nil || hc.Status != "derived" || hc.Flagged == nil || *hc.Flagged != tc.flagged || hc.ZScore == nil || hc.Provenance == nil || hc.Provenance.Measurement != tc.hc {
				t.Fatalf("unexpected fresh HC calculation: %+v", hc)
			}
			if _, visible := geometry.Position(1826, hc.Provenance.Measurement); visible != tc.visible {
				t.Fatalf("geometry visibility=%v, want %v", visible, tc.visible)
			}
			blocks, gaps, err := growthChartBlocks(calculations)
			if err != nil {
				t.Fatal(err)
			}
			wantImages := 0
			if tc.visible {
				wantImages = 1
			}
			if chartImages(blocks) != wantImages {
				t.Fatalf("images=%d, want %d; gaps=%v", chartImages(blocks), wantImages, gaps)
			}
			prefix := calculations[0].MeasuredOn + " " + string(growth.HeadCircumferenceForAge) + ": "
			var hcGaps []string
			for _, gap := range gaps {
				if strings.HasPrefix(gap, prefix) {
					hcGaps = append(hcGaps, strings.TrimPrefix(gap, prefix))
				}
			}
			if tc.gap == "" && len(hcGaps) != 0 || tc.gap != "" && !reflect.DeepEqual(hcGaps, []string{tc.gap}) {
				t.Fatalf("HC gaps=%v, want %q", hcGaps, tc.gap)
			}
			after, _ := json.Marshal(s)
			if !bytes.Equal(before, after) {
				t.Fatal("chart changed the recorded measurement")
			}
			t.Logf("fresh HC day1826 value=%g z=%g flagged=%v visible=%v rows=%v", tc.hc, *hc.ZScore, *hc.Flagged, tc.visible, hc.Provenance.RowIDs)
		})
	}
}

func TestWHOChartNativeModuleRetainsImageAndOmitsUnknowns(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	for _, sex := range []string{"male", "female", ""} {
		input := chartFixture(sex, 1000)
		s.DateOfBirth = input.DateOfBirth
		s.Sex = sex
		s.Growth = input.Growth
		n := NativeBindings(s, set)
		m := n.Books[0].Modules["B1-10"]
		if sex == "" {
			if !m.Suppressed || len(m.Blocks) != 0 {
				t.Fatal("unknown sex rendered")
			}
		} else {
			if m.Suppressed || chartImages(m.Blocks) != 5 {
				t.Fatalf("native module not wired for %s", sex)
			}
			for _, b := range m.Blocks {
				if b.Image != nil {
					c, err := png.DecodeConfig(bytes.NewReader(b.Image.Data))
					if err != nil {
						t.Fatal(err)
					}
					if b.Image.WidthTwips*c.Height != b.Image.HeightTwips*c.Width {
						t.Fatal("native chart aspect ratio changed")
					}
				}
			}
		}
	}
}

func TestWHOChartLegacySharesNativeImagesAndRejectsStaleResults(t *testing.T) {
	for _, sex := range []string{"male", "female"} {
		s, set := fixedGuidanceFixture(t)
		input := chartFixture(sex, 1000)
		s.Sex, s.DateOfBirth, s.Growth = input.Sex, input.DateOfBirth, input.Growth
		calculations := profile.CalculateGrowth(s)
		bindChartFixture(&set, s)
		var out bytes.Buffer
		if err := RenderHTML(&out, Kind1, set.Book1.Metadata, set.Book1); err != nil {
			t.Fatal(err)
		}
		n := NativeBindings(s, set)
		for _, block := range n.Books[0].Modules["B1-10"].Blocks {
			if block.Image != nil && !strings.Contains(out.String(), base64.StdEncoding.EncodeToString(block.Image.Data)) {
				t.Fatal("legacy chart bytes differ from native")
			}
		}
		calculations[0].Input.MeasuredOn = "2022-01-01"
		if h, err := legacyWHOCharts(calculations); err == nil || h != "" {
			t.Fatal("stale calculated result rendered")
		}
	}
	s := chartFixture("", 1000)
	h, err := legacyWHOCharts(profile.CalculateGrowth(s))
	if err != nil || strings.Contains(string(h), "<img") || !strings.Contains(string(h), "No eligible WHO chart points") {
		t.Fatalf("legacy unknown state changed: %v", err)
	}
}

func TestWHOChartSourceAllowanceRemainsBoundAndExact(t *testing.T) {
	calculations := profile.CalculateGrowth(chartFixture("male", 1000))
	book := Book1{Sections: []Section{{TemplateID: "B1-CALCULATED-GROWTH-01", GrowthCalculations: calculations}}}
	labels, err := newParentLabels(ReaderOptions{Book1: &book})
	if err != nil {
		t.Fatal(err)
	}
	for token := range labels.chartSources {
		if err := labels.check(token, "chart/source"); err != nil {
			t.Fatalf("verified source rejected: %v", err)
		}
	}
	for _, token := range []string{"WFA_boys_z_exp_modified", strings.Repeat("a", 64), "B1-UNKNOWN", "ALG-UNRESOLVED"} {
		if err := labels.check(token, "chart/source"); err == nil {
			t.Fatalf("unverified source/code accepted: %s", token)
		}
	}
	unbound, err := newParentLabels(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := unbound.check("WFA_boys_z_exp", "chart/source"); err == nil {
		t.Fatal("source allowance escaped its calculation context")
	}
	book.Sections[0].GrowthCalculations[0].SnapshotSHA256 = "changed"
	if _, err := newParentLabels(ReaderOptions{Book1: &book}); err == nil {
		t.Fatal("stale snapshot authorized source tokens")
	}
}

func TestWHOChartNativeRejectsMissingMovedAndChangedSource(t *testing.T) {
	s, set := fixedGuidanceFixture(t)
	input := chartFixture("female", 1000)
	s.Sex, s.DateOfBirth, s.Growth = input.Sex, input.DateOfBirth, input.Growth
	bindChartFixture(&set, s)
	for _, change := range []string{"none", "missing", "moved", "pixels", "source", "citation", "axis", "visit"} {
		t.Run(change, func(t *testing.T) {
			n := NativeBindings(s, set)
			doc, err := bookdocx.ReadContent(context.Background(), n.Books[0])
			if err != nil {
				t.Fatal(err)
			}
			options := fixedGuidanceReaderOptions(t, s, set, n)
			if change == "visit" {
				other := *options.Book1
				other.Sections = append([]Section(nil), other.Sections...)
				for i := range other.Sections {
					if other.Sections[i].BlockID == "B1-CALCULATED-GROWTH-01" {
						other.Sections[i].GrowthCalculations = profile.CalculateGrowth(chartFixture("female", 1001))
					}
				}
				options.Book1 = &other
			}
			for i := range doc.Nodes {
				m := doc.Nodes[i].Module
				if m == nil || m.Code != "B1-10" {
					continue
				}
				switch change {
				case "missing":
					doc.Nodes = append(doc.Nodes[:i], doc.Nodes[i+1:]...)
				case "moved":
					m.Code = "B1-11"
				case "citation":
					m.Content.Blocks[0].Paragraph.Runs[0].Text = "Changed reference claim"
				default:
					for j := range m.Content.Blocks {
						b := &m.Content.Blocks[j]
						if b.Image == nil {
							continue
						}
						switch change {
						case "pixels":
							b.Image.Data = append([]byte(nil), b.Image.Data...)
							b.Image.Data[len(b.Image.Data)-1] ^= 1
						case "source":
							b.Source = "changed"
						case "axis":
							b.Image.WidthTwips++
						}
						break
					}
				}
				break
			}
			err = validateWHOChartSource(doc, options)
			if change == "none" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil {
					t.Fatal("changed chart source accepted")
				}
				var out bytes.Buffer
				if err := RenderReaderHTML(&out, doc, options); err == nil || out.Len() != 0 {
					t.Fatal("changed chart reached public HTML")
				}
			}
		})
	}
}

func TestWHOChartSourceFreeEmptyBlocks(t *testing.T) {
	for _, contract := range []struct {
		name  string
		value Book1SourceContract
	}{{"current", Book1SourceCurrent}, {"legacy", Book1SourceLegacyUnbound}} {
		for _, change := range []string{"copied empty", "nil", "text", "source claim", "entry", "duplicate", "suppressed"} {
			t.Run(contract.name+"/"+change, func(t *testing.T) {
				doc, err := bookdocx.ReadContent(context.Background(), oralSourceFreeRequest(t))
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, node := range doc.Nodes {
					if node.Module == nil || node.Module.Code != "B1-10" {
						continue
					}
					found = true
					module := &node.Module.Content
					if len(module.Blocks) != 0 || len(module.Entries) != 0 {
						t.Fatal("source-free fixture contains chart content")
					}
					switch change {
					case "nil":
						module.Blocks = nil
					case "text":
						module.Blocks = []bookdocx.Block{nativeText("Unsupported chart content")}
					case "source claim":
						module.Blocks = []bookdocx.Block{{Source: "who-chart/unbound"}}
					case "entry":
						module.Entries = append(module.Entries, bookdocx.Entry{})
					case "duplicate":
						doc.Nodes = append(doc.Nodes, node)
					case "suppressed":
						module.Suppressed = true
					}
					break
				}
				if !found {
					t.Fatal("chart gap fixture missing")
				}
				options := ReaderOptions{Book1: &Book1{}, Book1SourceContract: contract.value}
				err = validateWHOChartSource(doc, options)
				valid := change == "copied empty" || change == "nil"
				if valid && err != nil || !valid && err == nil {
					t.Fatalf("valid=%t: %v", valid, err)
				}
			})
		}
	}
}

func TestWHOChartPublicSourceFreeLegacy(t *testing.T) {
	blocks, _, err := growthChartBlocks(profile.CalculateGrowth(chartFixture("female", 1000)))
	if err != nil || chartImages(blocks) == 0 {
		t.Fatalf("populated chart control: %v", err)
	}
	for _, change := range []string{"absent", "text", "source claim", "populated"} {
		t.Run(change, func(t *testing.T) {
			request := oralSourceFreeRequest(t)
			module := request.Modules["B1-10"]
			switch change {
			case "text":
				module.Blocks = []bookdocx.Block{nativeText("Unsupported chart content")}
			case "source claim":
				claim := nativeText("Unsupported chart source")
				claim.Source = "who-chart/unbound"
				module.Blocks = []bookdocx.Block{claim}
			case "populated":
				module.Blocks = blocks
			}
			if change != "absent" {
				module.Gap = ""
			}
			request.Modules["B1-10"] = module
			before, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := bookdocx.ReadContent(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			options := ReaderOptions{Book1: &Book1{Metadata: Metadata{Language: "en"}}, Book1SourceContract: Book1SourceLegacyUnbound}
			var output bytes.Buffer
			err = RenderReaderHTML(&output, doc, options)
			if change == "absent" {
				if err != nil || output.Len() == 0 {
					t.Fatalf("source-free legacy HTML: %v", err)
				}
				result, err := PrepareReader(context.Background(), request, options)
				if err != nil || len(result.HTML) == 0 {
					t.Fatalf("source-free legacy request: %v", err)
				}
			} else {
				const want = "WHO chart content differs from its verified visit and reference sources"
				if err == nil || err.Error() != want || output.Len() != 0 {
					t.Fatalf("unsupported legacy chart emitted HTML or missed chart guard: %v", err)
				}
				result, err := RenderReader(context.Background(), request, options)
				if err == nil || err.Error() != want || !reflect.DeepEqual(result, ReaderResult{}) {
					t.Fatalf("unsupported legacy chart returned output or missed chart guard: %v", err)
				}
			}
			after, err := json.Marshal(request)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("public chart validation changed its request")
			}
		})
	}
}
