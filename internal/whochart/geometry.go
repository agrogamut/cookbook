// Package whochart draws published reference values without calculating child scores.
package whochart

import (
	"fmt"
	"math"
)

const (
	Width  = 1000
	Height = 650
	left   = 80.0
	right  = 900.0
	top    = 65.0
	bottom = 565.0
)

type Row struct {
	Index float64
	SD    [7]float64
}

type Point struct{ X, Y float64 }

type Geometry struct {
	MinIndex, MaxIndex float64
	MinValue, MaxValue float64
}

func geometry(rows []Row) (Geometry, error) {
	if len(rows) < 2 {
		return Geometry{}, fmt.Errorf("chart requires at least two reference rows")
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	step := rows[1].Index - rows[0].Index
	if math.Abs(step-1) > 1e-8 && math.Abs(step-.1) > 1e-8 {
		return Geometry{}, fmt.Errorf("unsupported reference spacing")
	}
	for i, r := range rows {
		if !finite(r.Index) || r.Index < 0 || i > 0 && math.Abs(r.Index-rows[i-1].Index-step) > 1e-8 {
			return Geometry{}, fmt.Errorf("reference axis is incomplete")
		}
		for j, v := range r.SD {
			if !finite(v) || v <= 0 || j > 0 && v <= r.SD[j-1] {
				return Geometry{}, fmt.Errorf("invalid reference curve at age %g", r.Index)
			}
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	pad := (hi - lo) * 0.05
	return Geometry{rows[0].Index, rows[len(rows)-1].Index, math.Floor(lo - pad), math.Ceil(hi + pad)}, nil
}

func (g Geometry) Position(day, value float64) (Point, bool) {
	if !finite(day) || !finite(value) || day < float64(g.MinIndex) || day > float64(g.MaxIndex) || value < g.MinValue || value > g.MaxValue || g.MaxIndex <= g.MinIndex || g.MaxValue <= g.MinValue {
		return Point{}, false
	}
	return Point{left + (day-float64(g.MinIndex))/float64(g.MaxIndex-g.MinIndex)*(right-left), bottom - (value-g.MinValue)/(g.MaxValue-g.MinValue)*(bottom-top)}, true
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
