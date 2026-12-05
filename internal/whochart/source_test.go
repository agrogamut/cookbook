package whochart

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image/png"
	"io"
	"math"
	"strconv"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestRasterAxisUnitClearance(t *testing.T) {
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 20, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	tables, err := Tables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		t.Run(table.Source.File, func(t *testing.T) {
			data, g, err := Render(table.Source.Title, table.Source.Unit, table.Source.Axis, table.Rows, nil, table.Breaks())
			if err != nil {
				t.Fatal(err)
			}
			unit, _ := font.BoundString(face, table.Source.Unit)
			unit = unit.Add(fixed.P(12, axisUnitBaseline(face)))
			tick, _ := font.BoundString(face, strconv.FormatFloat(g.MaxValue, 'f', 1, 64))
			tick = tick.Add(fixed.P(12, 70))
			if unit.Min.Y.Floor() < 0 || unit.Max.X.Ceil() >= 80 || tick.Min.Y.Floor()-unit.Max.Y.Ceil() < 8 {
				t.Fatalf("unit/tick bounds lack clearance: %v %v", unit, tick)
			}
			old, _ := font.BoundString(face, table.Source.Unit)
			old = old.Add(fixed.P(12, 55))
			if tick.Min.Y.Floor()-old.Max.Y.Ceil() >= 8 {
				t.Fatal("prior crowded baseline unexpectedly passes clearance control")
			}
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			for y := unit.Max.Y.Ceil(); y < tick.Min.Y.Floor(); y++ {
				for x := 0; x < 75; x++ {
					r, g, b, _ := im.At(x, y).RGBA()
					if r != 65535 || g != 65535 || b != 65535 {
						t.Fatalf("unit/tick raster clearance occupied at %d,%d", x, y)
					}
				}
			}
		})
	}
}

func TestRasterRetainsPublishedCurveVertices(t *testing.T) {
	tables, err := Tables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		t.Run(table.Source.File, func(t *testing.T) {
			b, g, err := Render(table.Source.Title, table.Source.Unit, table.Source.Axis, table.Rows, nil, table.Breaks())
			if err != nil {
				t.Fatal(err)
			}
			im, err := png.Decode(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range table.Rows {
				x := int(math.Round(80 + (row.Index-g.MinIndex)/(g.MaxIndex-g.MinIndex)*820))
				for j, value := range row.SD {
					if (j == 0 || j == 6) && x/7%2 != 0 {
						continue
					}
					y := int(math.Round(565 - (value-g.MinValue)/(g.MaxValue-g.MinValue)*500))
					r, green, blue, _ := im.At(x, y).RGBA()
					if r > 100*257 || r != green || r != blue {
						t.Fatalf("published curve absent at index %g SD %+d pixel %d,%d", row.Index, j-3, x, y)
					}
				}
			}
		})
	}
}

func TestOfficialSourcesAndEveryCurveVertex(t *testing.T) {
	tables, err := Tables()
	if err != nil {
		t.Fatal(err)
	}
	vertices := 0
	for _, table := range tables {
		t.Run(table.Source.File, func(t *testing.T) {
			b, err := files.ReadFile("data/" + table.Source.File)
			if err != nil {
				t.Fatal(err)
			}
			z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				t.Fatal(err)
			}
			var sheet struct {
				Rows []struct {
					Cells []struct {
						Ref   string `xml:"r,attr"`
						Value string `xml:"v"`
					} `xml:"c"`
				} `xml:"sheetData>row"`
			}
			for _, member := range z.File {
				if member.Name == "xl/worksheets/sheet1.xml" {
					r, err := member.Open()
					if err != nil {
						t.Fatal(err)
					}
					raw, err := io.ReadAll(r)
					r.Close()
					if err != nil {
						t.Fatal(err)
					}
					if err := xml.Unmarshal(raw, &sheet); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(sheet.Rows) != len(table.Rows)+1 {
				t.Fatal("raw worksheet row count differs")
			}
			g, err := table.Geometry()
			if err != nil {
				t.Fatal(err)
			}
			for i, row := range table.Rows {
				cells := map[string]string{}
				for _, cell := range sheet.Rows[i+1].Cells {
					cells[cell.Ref] = cell.Value
				}
				for j, name := range []string{"SD3neg", "SD2neg", "SD1neg", "SD0", "SD1", "SD2", "SD3"} {
					column := -1
					for c, h := range table.Source.Headers {
						if h == name {
							column = c
						}
					}
					ref := fmt.Sprintf("%c%d", 'A'+column, i+2)
					want, err := strconv.ParseFloat(cells[ref], 64)
					if err != nil {
						t.Fatal(err)
					}
					if row.SD[j] != want {
						t.Fatalf("published value changed at %s", ref)
					}
					p, ok := g.Position(row.Index, row.SD[j])
					if !ok {
						t.Fatalf("reference vertex outside plot at %s", ref)
					}
					age := g.MinIndex + (p.X-80)/820*(g.MaxIndex-g.MinIndex)
					value := g.MinValue + (565-p.Y)/500*(g.MaxValue-g.MinValue)
					if math.Abs(age-row.Index) > 1e-10 || math.Abs(value-want) > 1e-10 {
						t.Fatalf("geometry shifted at %s", ref)
					}
					vertices++
				}
			}
			bad := append([]byte(nil), b...)
			bad[len(bad)/2] ^= 1
			if _, err := readTable(table.Source, bad); err == nil {
				t.Fatal("changed source bytes accepted")
			}
			badSource := table.Source
			badSource.Sheet = "incorrect"
			if _, err := readTable(badSource, b); err == nil {
				t.Fatal("wrong worksheet accepted")
			}
			badSource = table.Source
			badSource.Rows--
			if _, err := readTable(badSource, b); err == nil {
				t.Fatal("truncated source accepted")
			}
		})
	}
	t.Logf("verified %d published SD vertices across %d original WHO workbooks", vertices, len(tables))
}

func TestSourceIdentityRangesAndCopyIsolation(t *testing.T) {
	tables, err := Tables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		s := table.Source
		if s.Axis == "days" {
			if s.MinIndex != 0 || s.MaxIndex != 1856 || s.Rows != 1857 {
				t.Fatal("daily source coverage changed")
			}
		} else if s.Axis == "months" {
			last := 228.0
			if s.Indicator == "weight_for_age" {
				last = 120
			}
			if s.MinIndex != 61 || s.MaxIndex != last {
				t.Fatal("older source endpoints changed")
			}
		} else {
			lo, hi, count := 45.0, 110.0, 651
			if s.Axis == "height_cm" {
				lo, hi, count = 65, 120, 551
			}
			if s.MinIndex != lo || s.MaxIndex != hi || s.Rows != count || s.Step != .1 {
				t.Fatal("length/height source endpoints changed")
			}
		}
		if s.Indicator == "length_height_for_age" && s.Axis == "days" {
			if !table.Breaks()[731] || table.Rows[731].SD[3] >= table.Rows[730].SD[3] {
				t.Fatal("length/height discontinuity lost")
			}
		}
		if s.Indicator == "weight_for_age" && s.Axis == "days" && s.Sex == "male" && table.Rows[0].SD[3] != 3.346 {
			t.Fatal("published SD0 replaced by LMS median")
		}
	}
	tables[0].Rows[0].SD[0] = 999
	tables[0].Source.Headers[0] = "changed"
	again, err := Tables()
	if err != nil {
		t.Fatal(err)
	}
	if again[0].Rows[0].SD[0] == 999 || again[0].Source.Headers[0] == "changed" {
		t.Fatal("caller changed cached source")
	}
}
