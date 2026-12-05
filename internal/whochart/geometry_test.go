package whochart

import (
	"bytes"
	"image/png"
	"math"
	"testing"
)

func TestGeometryCornersAndNonClamping(t *testing.T) {
	g := Geometry{MinIndex: 0, MaxIndex: 1856, MinValue: 2, MaxValue: 22}
	for _, tc := range []struct {
		day, value float64
		want       Point
	}{
		{0, 2, Point{80, 565}}, {1856, 22, Point{900, 65}}, {928, 12, Point{490, 315}},
	} {
		got, ok := g.Position(tc.day, tc.value)
		if !ok || got != tc.want {
			t.Fatalf("position(%v,%v)=%+v,%t", tc.day, tc.value, got, ok)
		}
	}
	for _, p := range []Observation{{-1, 12}, {1857, 12}, {1, 1.999}, {1, 22.001}, {1, math.NaN()}, {1, math.Inf(1)}} {
		if _, ok := g.Position(float64(p.Index), p.Value); ok {
			t.Fatalf("out-of-range point accepted: %+v", p)
		}
	}
}

func TestGeometryRejectsMalformedCurves(t *testing.T) {
	valid := []Row{{Index: 0, SD: [7]float64{1, 2, 3, 4, 5, 6, 7}}, {Index: 1, SD: [7]float64{2, 3, 4, 5, 6, 7, 8}}}
	for _, edit := range []func([]Row){
		func(r []Row) { r[1].Index = 2 }, func(r []Row) { r[0].Index = -1 },
		func(r []Row) { r[1].SD[2] = r[1].SD[1] }, func(r []Row) { r[0].SD[0] = math.NaN() },
		func(r []Row) { r[0].SD[0] = 0 },
	} {
		r := append([]Row(nil), valid...)
		edit(r)
		if _, err := geometry(r); err == nil {
			t.Fatal("malformed reference accepted")
		}
	}
	if _, err := geometry(valid[:1]); err == nil {
		t.Fatal("single row accepted")
	}
}

func TestRasterPlacesRecordedMarkerAtMappedPixel(t *testing.T) {
	rows := []Row{{Index: 0, SD: [7]float64{1, 2, 3, 4, 5, 6, 7}}, {Index: 1, SD: [7]float64{2, 3, 4, 5, 6, 7, 8}}}
	b, g, err := Render("Geometry test only", "unit", "days", rows, []Observation{{0, 4.5}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Dx() != Width || im.Bounds().Dy() != Height {
		t.Fatal("unexpected image dimensions")
	}
	p, _ := g.Position(0, 4.5)
	r, gg, bb, _ := im.At(int(math.Round(p.X)), int(math.Round(p.Y))).RGBA()
	if r != 25*257 || gg != r || bb != r {
		t.Fatal("recorded marker absent at expected pixel")
	}
	if _, _, err := Render("Geometry test only", "unit", "days", rows, []Observation{{2, 4}}, nil); err == nil {
		t.Fatal("off-chart observation accepted")
	}
}
