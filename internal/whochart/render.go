package whochart

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type Observation struct {
	Index float64
	Value float64
}

// Render uses straight segments between published rows, never fitted curves.
func Render(title, unit, ageUnit string, rows []Row, observations []Observation, breakAges map[float64]bool) ([]byte, Geometry, error) {
	g, err := geometry(rows)
	if err != nil {
		return nil, Geometry{}, err
	}
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, Geometry{}, fmt.Errorf("parse chart font: %w", err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 20, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, Geometry{}, fmt.Errorf("create chart font: %w", err)
	}
	defer face.Close()
	im := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	ink := color.RGBA{25, 25, 25, 255}
	label := func(x, y int, text string) {
		d := font.Drawer{Dst: im, Src: image.NewUniform(ink), Face: face, Dot: fixed.P(x, y)}
		d.DrawString(text)
	}
	label(80, 28, title)
	label(12, axisUnitBaseline(face), unit)
	grid := color.RGBA{220, 220, 220, 255}
	for i := 0; i <= 5; i++ {
		v := g.MinValue + (g.MaxValue-g.MinValue)*float64(i)/5
		p, _ := g.Position(float64(g.MinIndex), v)
		line(im, Point{left, p.Y}, Point{right, p.Y}, grid, false)
		label(12, int(math.Round(p.Y))+5, strconv.FormatFloat(v, 'f', 1, 64))
	}
	for _, day := range []float64{g.MinIndex, g.MinIndex + (g.MaxIndex-g.MinIndex)/4, g.MinIndex + (g.MaxIndex-g.MinIndex)/2, g.MinIndex + 3*(g.MaxIndex-g.MinIndex)/4, g.MaxIndex} {
		if day < g.MinIndex || day > g.MaxIndex {
			continue
		}
		p, _ := g.Position(float64(day), g.MinValue)
		line(im, Point{p.X, top}, Point{p.X, bottom}, grid, false)
		label(int(math.Round(p.X))-15, 590, strconv.FormatFloat(day, 'f', 1, 64))
	}
	axisLabel := "Age in " + ageUnit + " (derived from recorded dates)"
	if ageUnit == "length_cm" {
		axisLabel = "Length in cm (effective comparison measurement)"
	}
	if ageUnit == "height_cm" {
		axisLabel = "Height in cm (effective comparison measurement)"
	}
	label(220, 622, axisLabel)
	for j := 0; j < 7; j++ {
		c := color.RGBA{100, 100, 100, 255}
		if j == 3 {
			c = ink
		}
		for i := 1; i < len(rows); i++ {
			if breakAges[rows[i].Index] {
				continue
			}
			a, _ := g.Position(float64(rows[i-1].Index), rows[i-1].SD[j])
			b, _ := g.Position(float64(rows[i].Index), rows[i].SD[j])
			line(im, a, b, c, j == 0 || j == 6)
		}
		last := rows[len(rows)-1]
		p, _ := g.Position(float64(last.Index), last.SD[j])
		label(910, int(math.Round(p.Y))+5, fmt.Sprintf("%+d SD", j-3))
	}
	line(im, Point{left, top}, Point{left, bottom}, ink, false)
	line(im, Point{left, bottom}, Point{right, bottom}, ink, false)
	for _, o := range observations {
		p, ok := g.Position(float64(o.Index), o.Value)
		if !ok {
			return nil, Geometry{}, fmt.Errorf("observation outside chart bounds")
		}
		cx, cy := int(math.Round(p.X)), int(math.Round(p.Y))
		for y := -5; y <= 5; y++ {
			for x := -5; x <= 5; x++ {
				if x*x+y*y <= 25 {
					im.Set(cx+x, cy+y, ink)
				}
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, im); err != nil {
		return nil, Geometry{}, fmt.Errorf("encode chart: %w", err)
	}
	return out.Bytes(), g, nil
}

func axisUnitBaseline(face font.Face) int {
	metrics := face.Metrics()
	return int(top) + 5 - metrics.Ascent.Ceil() - metrics.Descent.Ceil() - 8
}

func line(im *image.RGBA, a, b Point, c color.Color, dashed bool) {
	dx, dy := b.X-a.X, b.Y-a.Y
	n := int(math.Ceil(math.Max(math.Abs(dx), math.Abs(dy))))
	if n == 0 {
		n = 1
	}
	for i := 0; i <= n; i++ {
		x, y := int(math.Round(a.X+dx*float64(i)/float64(n))), int(math.Round(a.Y+dy*float64(i)/float64(n)))
		if !dashed || x/7%2 == 0 {
			im.Set(x, y, c)
		}
	}
}
