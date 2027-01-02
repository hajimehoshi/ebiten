// Copyright 2024 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package vector_test

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"reflect"
	"runtime"
	"sync"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

func TestArePointsCollinear(t *testing.T) {
	const large = math.MaxFloat32
	const tiny = math.SmallestNonzeroFloat32
	tests := []struct {
		name       string
		p0, p1, p2 vector.Point
		want       bool
	}{
		{
			name: "horizontal",
			p0:   vector.Point{X: -2, Y: 3},
			p1:   vector.Point{X: 1, Y: 3},
			p2:   vector.Point{X: 4, Y: 3},
			want: true,
		},
		{
			name: "vertical",
			p0:   vector.Point{X: 3, Y: -2},
			p1:   vector.Point{X: 3, Y: 1},
			p2:   vector.Point{X: 3, Y: 4},
			want: true,
		},
		{
			name: "diagonal",
			p0:   vector.Point{X: -2, Y: 5},
			p1:   vector.Point{X: 1, Y: -1},
			p2:   vector.Point{X: 4, Y: -7},
			want: true,
		},
		{
			name: "noncollinear",
			p0:   vector.Point{X: -2, Y: 5},
			p1:   vector.Point{X: 1, Y: -1},
			p2:   vector.Point{X: 4, Y: -6},
		},
		{
			name: "two coincident points",
			p0:   vector.Point{X: 1, Y: 2},
			p1:   vector.Point{X: 1, Y: 2},
			p2:   vector.Point{X: -3, Y: 5},
			want: true,
		},
		{
			name: "all coincident points",
			p0:   vector.Point{X: 1, Y: 2},
			p1:   vector.Point{X: 1, Y: 2},
			p2:   vector.Point{X: 1, Y: 2},
			want: true,
		},
		{
			name: "large horizontal differences",
			p0:   vector.Point{X: -large, Y: 3},
			p1:   vector.Point{X: large, Y: 3},
			p2:   vector.Point{X: 0, Y: 3},
			want: true,
		},
		{
			name: "large diagonal products",
			p0:   vector.Point{X: -large, Y: -large},
			p1:   vector.Point{X: 0, Y: 0},
			p2:   vector.Point{X: large, Y: large},
			want: true,
		},
		{
			name: "large noncollinear products",
			p0:   vector.Point{X: 0, Y: 0},
			p1:   vector.Point{X: large, Y: large},
			p2:   vector.Point{X: large / 2, Y: large / 4},
		},
		{
			name: "tiny diagonal products",
			p0:   vector.Point{X: -tiny, Y: -tiny},
			p1:   vector.Point{X: 0, Y: 0},
			p2:   vector.Point{X: tiny, Y: tiny},
			want: true,
		},
		{
			name: "tiny noncollinear products",
			p0:   vector.Point{X: 0, Y: 0},
			p1:   vector.Point{X: tiny, Y: 0},
			p2:   vector.Point{X: 0, Y: tiny},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := vector.ArePointsCollinear(test.p0, test.p1, test.p2); got != test.want {
				t.Errorf("ArePointsCollinear(%v, %v, %v): got %v, want %v", test.p0, test.p1, test.p2, got, test.want)
			}
		})
	}
}

func TestIsPointCloseToSegment(t *testing.T) {
	testCases := []struct {
		p     vector.Point
		p0    vector.Point
		p1    vector.Point
		allow float32
		want  bool
	}{
		{
			p:     vector.Point{0.5, 0.5},
			p0:    vector.Point{0, 0},
			p1:    vector.Point{1, 0},
			allow: 1,
			want:  true,
		},
		{
			p:     vector.Point{0.5, 1.5},
			p0:    vector.Point{0, 0},
			p1:    vector.Point{1, 0},
			allow: 1,
			want:  false,
		},
		{
			p:     vector.Point{0.5, 0.5},
			p0:    vector.Point{0, 0},
			p1:    vector.Point{1, 1},
			allow: 0,
			want:  true,
		},
		{
			p:     vector.Point{0, 1},
			p0:    vector.Point{0, 0},
			p1:    vector.Point{1, 1},
			allow: 0.7,
			want:  false,
		},
		{
			p:     vector.Point{0, 1},
			p0:    vector.Point{0, 0},
			p1:    vector.Point{1, 1},
			allow: 0.8,
			want:  true,
		},
		{
			// p0 and p1 are the same.
			p:     vector.Point{0, 1},
			p0:    vector.Point{0.5, 0.5},
			p1:    vector.Point{0.5, 0.5},
			allow: 0.7,
			want:  false,
		},
		{
			// p0 and p1 are the same.
			p:     vector.Point{0, 1},
			p0:    vector.Point{0.5, 0.5},
			p1:    vector.Point{0.5, 0.5},
			allow: 0.8,
			want:  true,
		},
	}
	for _, tc := range testCases {
		if got := vector.IsPointCloseToSegment(tc.p, tc.p0, tc.p1, tc.allow); got != tc.want {
			t.Errorf("got: %v, want: %v", got, tc.want)
		}
	}
}

func TestMoveToAndClose(t *testing.T) {
	var path vector.Path
	if _, ok := vector.CurrentPosition(&path); ok != false {
		t.Errorf("expected no last position, got one")
	}
	if got, want := vector.SubPathCount(&path), 0; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.MoveTo(10, 20)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{10, 20}) || !ok {
		t.Errorf("expected last position to be (10, 20), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.MoveTo(30, 40)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{30, 40}) || !ok {
		t.Errorf("expected last position to be (30, 40), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.LineTo(50, 60)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{50, 60}) || !ok {
		t.Errorf("expected last position to be (50, 60), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.Close()
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{30, 40}) || !ok {
		t.Errorf("expected last position to be (30, 40) after close, got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.MoveTo(70, 80)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{70, 80}) || !ok {
		t.Errorf("expected last position to be (70, 80), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 2; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	path.LineTo(90, 100)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{90, 100}) || !ok {
		t.Errorf("expected last position to be (50, 60), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 2; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}

	// MoveTo without closing forces to create a new sub-path.
	// The previous sub-path is left unclosed.
	path.MoveTo(110, 120)
	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{110, 120}) || !ok {
		t.Errorf("expected last position to be (70, 80), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 3; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}
}

func TestAddPath(t *testing.T) {
	var path vector.Path
	path.MoveTo(10, 20)
	path.LineTo(30, 40)
	path.Close()

	op := &vector.AddPathOptions{}
	op.GeoM.Translate(100, 100)
	var path2 vector.Path
	path2.AddPath(&path, op)

	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{10, 20}) || !ok {
		t.Errorf("expected last position to be (10, 20), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}
	if p, ok := vector.CurrentPosition(&path2); p != (vector.Point{110, 120}) || !ok {
		t.Errorf("expected last position to be (110, 120), got %v", p)
	}
	if got, want := vector.SubPathCount(&path2), 1; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}
}

func TestAddPathSelf(t *testing.T) {
	var path vector.Path
	path.MoveTo(10, 20)
	path.LineTo(30, 40)
	path.Close()

	op := &vector.AddPathOptions{}
	op.GeoM.Translate(100, 100)
	path.AddPath(&path, op)

	if p, ok := vector.CurrentPosition(&path); p != (vector.Point{110, 120}) || !ok {
		t.Errorf("expected last position to be (110, 120), got %v", p)
	}
	if got, want := vector.SubPathCount(&path), 2; got != want {
		t.Errorf("expected close count to be %d, got %d", want, got)
	}
}

func TestArcAndGeoM(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("the result might be flaky in this environment")
	}

	testCases := []struct {
		name     string
		geoM     ebiten.GeoM
		origPath vector.Path
		refPath  vector.Path
	}{
		{
			name: "identity",
			geoM: ebiten.GeoM{},
			origPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(16, 0, 16, 16, 16)
				return p
			}(),
			refPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(16, 0, 16, 16, 16)
				return p
			}(),
		},
		{
			name: "scale 2x",
			geoM: func() (geoM ebiten.GeoM) {
				geoM.Scale(2, 2)
				return geoM
			}(),
			origPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(8, 0, 8, 8, 8)
				return p
			}(),
			refPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(16, 0, 16, 16, 16)
				return p
			}(),
		},
		{
			name: "scale 256x",
			geoM: func() (geoM ebiten.GeoM) {
				geoM.Scale(256, 256)
				return geoM
			}(),
			origPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(1.0/16.0, 0, 1.0/16.0, 1.0/16.0, 1.0/16.0)
				return p
			}(),
			refPath: func() (p vector.Path) {
				p.MoveTo(0, 0)
				p.ArcTo(16, 0, 16, 16, 16)
				return p
			}(),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			origDst := ebiten.NewImage(16, 16)
			defer origDst.Deallocate()
			refDst := ebiten.NewImage(16, 16)
			defer refDst.Deallocate()

			var path vector.Path
			op := &vector.AddPathOptions{}
			op.GeoM = tc.geoM
			path.AddPath(&tc.origPath, op)

			strokeOp := &vector.StrokeOptions{
				Width: 1,
			}
			// Do not use alpha blending, which can cause non-deterministic results.
			vector.StrokePath(origDst, &path, strokeOp, nil)
			vector.StrokePath(refDst, &tc.refPath, strokeOp, nil)

			for j := range 16 {
				for i := range 16 {
					got := origDst.At(i, j)
					want := refDst.At(i, j)
					if got != want {
						t.Errorf("At(%d, %d): got: %v, want: %v", i, j, got, want)
					}
				}
			}
		})
	}
}

// Issue #3666
func TestArcHugeAngle(t *testing.T) {
	// For an angle this big, the float32 spacing is bigger than the angle by which an arc is split.
	// Splitting such an arc must still terminate.
	testCases := []struct {
		name       string
		startAngle float32
		sweep      float32
		dir        vector.Direction
	}{
		{
			name:       "clockwise",
			startAngle: 2e7,
			sweep:      2,
			dir:        vector.Clockwise,
		},
		{
			name:       "clockwise, small sweep",
			startAngle: 1 << 24,
			sweep:      1.6,
			dir:        vector.Clockwise,
		},
		{
			name:       "clockwise, full circle",
			startAngle: 1 << 24,
			sweep:      2 * math.Pi,
			dir:        vector.Clockwise,
		},
		{
			name:       "clockwise, negative angle",
			startAngle: -(1 << 25),
			sweep:      4,
			dir:        vector.Clockwise,
		},
		{
			name:       "clockwise, wider spacing",
			startAngle: 1 << 26,
			sweep:      8,
			dir:        vector.Clockwise,
		},
		{
			name:       "counterclockwise",
			startAngle: 2e7,
			sweep:      -2,
			dir:        vector.CounterClockwise,
		},
		{
			name:       "counterclockwise, negative angle",
			startAngle: -(1 << 25),
			sweep:      -4,
			dir:        vector.CounterClockwise,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			const (
				cx     = 100
				cy     = 100
				radius = 5
			)
			var p vector.Path
			p.Arc(cx, cy, radius, tc.startAngle, tc.startAngle+tc.sweep, tc.dir)

			// The angles are degenerate, so the shape is not specified, but it must be finite.
			// The control points of the approximated Bézier curves can reach out this far.
			const allow = 32 * radius
			bounds := p.Bounds()
			if want := image.Rect(cx-allow, cy-allow, cx+allow, cy+allow); !bounds.In(want) {
				t.Errorf("bounds: got: %v, want: a rectangle in %v", bounds, want)
			}
		})
	}
}

func TestArcFullCircle(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// The sum of a float32 angle and 2π is rounded, so the difference of the two angles can be
	// slightly smaller or bigger than 2π. The arc must be a full circle in either case.
	// Five turns are included because the scaled float32 turn only differs from the
	// float32 turn from n = 5 on: with 35° and 5 turns the scaled turn (31.4159278870)
	// is the only turn value inside the sweep interval.
	for _, turns := range []int{1, 2, 5} {
		for deg := range 360 {
			for _, dir := range []vector.Direction{vector.Clockwise, vector.CounterClockwise} {
				start := float32(deg) * math.Pi / 180
				end := start + float32(turns)*2*math.Pi
				if dir == vector.CounterClockwise {
					start, end = end, start
				}

				var p vector.Path
				p.Arc(cx, cy, radius, start, end, dir)

				got := p.Bounds()
				inner := image.Rect(cx-radius+1, cy-radius+1, cx+radius-1, cy+radius-1)
				outer := image.Rect(cx-radius-1, cy-radius-1, cx+radius+1, cy+radius+1)
				if !inner.In(got) || !got.In(outer) {
					t.Errorf("turns: %d, start: %d [deg], dir: %d: bounds: got: %v, want: a rectangle between %v and %v", turns, deg, dir, got, inner, outer)
				}
			}
		}
	}
}

func TestArcSmallSweep(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A small sweep must not be treated as a full circle.
	for _, dir := range []vector.Direction{vector.Clockwise, vector.CounterClockwise} {
		start := float32(1)
		end := math.Nextafter32(start, 2)
		if dir == vector.CounterClockwise {
			start, end = end, start
		}

		var p vector.Path
		p.Arc(cx, cy, radius, start, end, dir)

		if got := p.Bounds(); got.Dx() > 1 || got.Dy() > 1 {
			t.Errorf("dir: %d: bounds: got: %v, want: a rectangle not bigger than 1x1", dir, got)
		}
	}
}

func TestArcPartialSweepAtLargeAngles(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A partial arc at large angles must not be treated as a full circle.
	// 1_000_006.375 is one float32 step away from the full-turn endpoint 1_000_006.3125,
	// so the remainder is representable and the arc is only a tiny sweep.
	var p vector.Path
	p.Arc(cx, cy, radius, 1_000_000, 1_000_006.375, vector.Clockwise)

	if got := p.Bounds(); got.Dx() > 2 || got.Dy() > 4 {
		t.Errorf("bounds: got: %v, want: a rectangle not bigger than 2x4", got)
	}
}

func TestArcPartialSweepEndingAtPowerOfTwo(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A partial arc ending exactly at a power of two must not be treated as a full circle.
	// The sweep is 6.375 radians, about 0.0918 above one turn. The float32 step below
	// 1<<20 is 0.0625, half the step above it, so the endpoints' rounding intervals can
	// shrink the sweep by at most 0.0625 and cannot reach a whole turn. Reproduced by
	// Hajime Hoshi on PR #4097: this gave Bounds (50,49)-(151,151), a full circle,
	// instead of the partial arc's (147,112)-(149,116).
	var p vector.Path
	p.Arc(cx, cy, radius, 1_048_569.625, 1<<20, vector.Clockwise)

	if got := p.Bounds(); got.Dx() > 2 || got.Dy() > 4 {
		t.Errorf("bounds: got: %v, want: a rectangle not bigger than 2x4", got)
	}
}

func TestArcPartialSweepJustBelowFullTurn(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A partial arc just below a full turn must not be treated as a full circle, even
	// though it is within the rounding error of the float32 turn constant. The largest
	// sweep consistent with the endpoints' rounding intervals is 6.2831851711, below
	// both 2π (6.2831853072) and float32(2π) (6.2831854820), so neither turn value lies
	// in the interval. Reproduced by Hajime Hoshi on PR #4097: this gave Bounds
	// (50,49)-(150,151), a full circle, instead of the partial arc's (149,100)-(150,101).
	start := float32(0.001)
	end := math.Nextafter32(start+2*math.Pi, 0)

	var p vector.Path
	p.Arc(cx, cy, radius, start, end, vector.CounterClockwise)

	if got := p.Bounds(); got.Dx() > 2 || got.Dy() > 4 {
		t.Errorf("bounds: got: %v, want: a rectangle not bigger than 2x4", got)
	}
}

func TestArcFullCircleCounterClockwise(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A counterclockwise full turn must be a full circle, even when the end angle is
	// numerically larger than the start angle. This is the angle order from issue #3234.
	a := float32(math.Pi / 5)

	var p vector.Path
	p.Arc(cx, cy, radius, a, a+2*math.Pi, vector.CounterClockwise)

	got := p.Bounds()
	inner := image.Rect(cx-radius+1, cy-radius+1, cx+radius-1, cy+radius-1)
	outer := image.Rect(cx-radius-1, cy-radius-1, cx+radius+1, cy+radius+1)
	if !inner.In(got) || !got.In(outer) {
		t.Errorf("bounds: got: %v, want: a rectangle between %v and %v", got, inner, outer)
	}
}

func TestArcFullCircleCounterClockwiseSubtractedTurn(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A counterclockwise full turn built by subtracting 2π must also be a full circle.
	// Hajime Hoshi reproduced this on macOS arm64: adding the turn back to the rounded
	// lower endpoint does not recover the start angle, so the check must also be able
	// to reconstruct the lower endpoint from the higher one.
	a := float32(math.Pi / 5)

	var p vector.Path
	p.Arc(cx, cy, radius, a, a-2*math.Pi, vector.CounterClockwise)

	got := p.Bounds()
	inner := image.Rect(cx-radius+1, cy-radius+1, cx+radius-1, cy+radius-1)
	outer := image.Rect(cx-radius-1, cy-radius-1, cx+radius+1, cy+radius+1)
	if !inner.In(got) || !got.In(outer) {
		t.Errorf("bounds: got: %v, want: a rectangle between %v and %v", got, inner, outer)
	}
}

func TestArcFullCircleUntypedConstants340Degrees(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// A full turn starting at 340° must be a full circle even when both angles are untyped
	// constants. Go rounds the start and end angles independently to float32 at the call, so
	// neither rounded endpoint can be reconstructed from the other by adding or subtracting
	// a turn, and an exact endpoint check misses this pair. Reproduced by Hajime Hoshi on
	// PR #4097: Arc(100, 100, 50, start, start+2*math.Pi, Clockwise) with
	// start = 340 * math.Pi / 180 gave Bounds (146,82)-(147,83) instead of a full circle.
	const start = 340 * math.Pi / 180

	var p vector.Path
	p.Arc(cx, cy, radius, start, start+2*math.Pi, vector.Clockwise)

	got := p.Bounds()
	inner := image.Rect(cx-radius+1, cy-radius+1, cx+radius-1, cy+radius-1)
	outer := image.Rect(cx-radius-1, cy-radius-1, cx+radius+1, cy+radius+1)
	if !inner.In(got) || !got.In(outer) {
		t.Errorf("bounds: got: %v, want: a rectangle between %v and %v", got, inner, outer)
	}
}

func TestArcFullCircleFusedMultiplyAdd(t *testing.T) {
	const (
		cx     = 100
		cy     = 100
		radius = 50
	)

	// Three turns from 6° must be a full circle even when the caller's
	// start + float32(turns)*2*math.Pi is fused into a single multiply-add, as Go
	// does on macOS arm64: the product is never rounded to float32, so the endpoint
	// lands one float32 step above the unfused one and the sweep interval contains
	// neither the exact turn nor the float32 turn, only 3 * float64(float32(2π)).
	// Reproduced by Hajime Hoshi on PR #4097: this gave Bounds (149,105)-(150,106)
	// instead of a full circle. Constructing the endpoint in float64 reproduces the
	// fused result on every platform.
	start := float32(6) * math.Pi / 180
	end := float32(float64(start) + 3*float64(float32(2*math.Pi)))

	for _, dir := range []vector.Direction{vector.Clockwise, vector.CounterClockwise} {
		s, e := start, end
		if dir == vector.CounterClockwise {
			s, e = e, s
		}

		var p vector.Path
		p.Arc(cx, cy, radius, s, e, dir)

		got := p.Bounds()
		inner := image.Rect(cx-radius+1, cy-radius+1, cx+radius-1, cy+radius-1)
		outer := image.Rect(cx-radius-1, cy-radius-1, cx+radius+1, cy+radius+1)
		if !inner.In(got) || !got.In(outer) {
			t.Errorf("dir: %d: bounds: got: %v, want: a rectangle between %v and %v", dir, got, inner, outer)
		}
	}
}

// Issue #3330
func TestFillPathSubImage(t *testing.T) {
	dst := ebiten.NewImage(16, 16)

	dst2 := dst.SubImage(image.Rect(0, 0, 8, 8)).(*ebiten.Image)
	var p vector.Path
	p.MoveTo(0, 0)
	p.LineTo(8, 0)
	p.LineTo(8, 8)
	p.LineTo(0, 8)
	p.Close()
	op := &vector.DrawPathOptions{}
	op.ColorScale.ScaleWithColor(color.White)
	op.AntiAlias = true
	vector.FillPath(dst2, &p, nil, op)
	if got, want := dst.At(5, 5), (color.RGBA{0xff, 0xff, 0xff, 0xff}); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
	if got, want := dst2.At(5, 5), (color.RGBA{0xff, 0xff, 0xff, 0xff}); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}

	dst3 := dst2.SubImage(image.Rect(4, 4, 8, 8)).(*ebiten.Image)
	var p2 vector.Path
	p2.MoveTo(4, 4)
	p2.LineTo(8, 4)
	p2.LineTo(8, 8)
	p2.LineTo(4, 8)
	p2.Close()
	op.ColorScale.Reset()
	op.ColorScale.ScaleWithColor(color.Black)
	vector.FillPath(dst3, &p2, nil, op)
	if got, want := dst.At(5, 5), (color.RGBA{0x00, 0x00, 0x00, 0xff}); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
	if got, want := dst2.At(5, 5), (color.RGBA{0x00, 0x00, 0x00, 0xff}); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
	if got, want := dst3.At(5, 5), (color.RGBA{0x00, 0x00, 0x00, 0xff}); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
}

func TestRaceConditionWithSubImage(t *testing.T) {
	const w, h = 16, 16
	src := ebiten.NewImage(w, h)

	var wg sync.WaitGroup
	for i := range h {
		for j := range w {
			wg.Go(func() {
				subImg := src.SubImage(image.Rect(i, j, i+1, j+1)).(*ebiten.Image)
				var p vector.Path
				p.MoveTo(0, 0)
				p.LineTo(w, 0)
				p.LineTo(w, h)
				p.LineTo(0, h)
				p.Close()
				op := &vector.DrawPathOptions{}
				op.ColorScale.ScaleWithColor(color.White)
				op.AntiAlias = true
				vector.FillPath(subImg, &p, nil, op)
				dst := ebiten.NewImage(w, h)
				dst.DrawImage(subImg, nil)
			})
		}
	}
	wg.Wait()
}

// Issue #3355
func TestFillPathSubImageAndImage(t *testing.T) {
	dst := ebiten.NewImage(200, 200)
	defer dst.Deallocate()
	for i := range 100 {
		var path vector.Path
		path.LineTo(0, 0)
		path.LineTo(0, 100)
		path.LineTo(100, 100)
		path.LineTo(100, 0)
		path.LineTo(0, 0)
		path.Close()
		drawOp := &vector.DrawPathOptions{}
		drawOp.ColorScale.ScaleWithColor(color.RGBA{255, 0, 0, 255})
		subDst := dst.SubImage(image.Rect(0, 0, 100, 100)).(*ebiten.Image)
		vector.FillPath(subDst, &path, nil, drawOp)
		drawOp.ColorScale.Reset()
		drawOp.ColorScale.ScaleWithColor(color.RGBA{0, 255, 0, 255})
		vector.FillPath(dst, &path, nil, drawOp)

		if got, want := dst.At(50, 50), (color.RGBA{0, 255, 0, 255}); got != want {
			t.Errorf("%d: got: %v, want: %v", i, got, want)
		}
	}
}

// Issue #3366
func TestFillPathFillRule(t *testing.T) {
	testCases := []struct {
		name     string
		fillRule vector.FillRule
		expected color.RGBA
	}{
		{
			name:     "evenOdd",
			fillRule: vector.FillRuleEvenOdd,
			expected: color.RGBA{0, 0, 0, 0},
		},
		{
			name:     "nonZero",
			fillRule: vector.FillRuleNonZero,
			expected: color.RGBA{0xff, 0xff, 0xff, 0xff},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			dst := ebiten.NewImage(16, 16)
			defer dst.Deallocate()

			var p vector.Path
			p.MoveTo(0, 0)
			p.LineTo(16, 0)
			p.LineTo(16, 16)
			p.LineTo(0, 16)
			p.Close()
			p.MoveTo(4, 4)
			p.LineTo(12, 4)
			p.LineTo(12, 12)
			p.LineTo(4, 12)
			p.Close()
			fillOp := &vector.FillOptions{}
			fillOp.FillRule = tc.fillRule
			vector.FillPath(dst, &p, fillOp, nil)

			if got, want := dst.At(8, 8), tc.expected; got != want {
				t.Errorf("got: %v, want: %v", got, want)
			}
		})
	}
}

func TestFillPathManyCrossings(t *testing.T) {
	const teeth = 100
	const width, height = 8*teeth - 4, 48

	var comb vector.Path
	comb.MoveTo(0, 0)
	comb.LineTo(0, height)
	comb.LineTo(width, height)
	comb.LineTo(width, 0)
	for k := teeth - 1; k >= 1; k-- {
		comb.LineTo(float32(8*k), 0)
		comb.LineTo(float32(8*k), 40)
		comb.LineTo(float32(8*k-4), 40)
		comb.LineTo(float32(8*k-4), 0)
	}
	comb.Close()

	var rect vector.Path
	rect.MoveTo(0, 0)
	rect.LineTo(width, 0)
	rect.LineTo(width, height)
	rect.LineTo(0, height)
	rect.Close()

	paintImage := ebiten.NewImage(width, height)
	defer paintImage.Deallocate()
	paintImage.Fill(color.White)

	for _, kind := range []string{"fill", "clip", "paint"} {
		for _, fillRule := range []vector.FillRule{vector.FillRuleNonZero, vector.FillRuleEvenOdd} {
			for _, antialias := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/rule=%d/antialias=%t", kind, fillRule, antialias), func(t *testing.T) {
					dst := ebiten.NewImage(width, height)
					defer dst.Deallocate()

					drawOp := &vector.DrawPathOptions{
						AntiAlias: antialias,
					}
					switch kind {
					case "fill":
						vector.FillPath(dst, &comb, &vector.FillOptions{
							FillRule: fillRule,
						}, drawOp)
					case "clip":
						drawOp.Clip = &vector.PathClip{
							Path:     &comb,
							FillRule: fillRule,
						}
						vector.FillPath(dst, &rect, nil, drawOp)
					case "paint":
						drawOp.Paint = &vector.ImagePaint{
							Image: paintImage,
						}
						vector.FillPath(dst, &comb, &vector.FillOptions{
							FillRule: fillRule,
						}, drawOp)
					}

					var mismatches int
					check := func(x, y int, want color.RGBA) {
						got := dst.At(x, y)
						if got == want {
							return
						}
						if mismatches == 0 {
							t.Errorf("dst.At(%d, %d): got: %v, want: %v", x, y, got, want)
						}
						mismatches++
					}
					for k := range teeth {
						for _, x := range []int{8*k + 1, 8*k + 2} {
							for y := 1; y < height-1; y++ {
								check(x, y, color.RGBA{0xff, 0xff, 0xff, 0xff})
							}
						}
						if k == teeth-1 {
							continue
						}
						for _, x := range []int{8*k + 5, 8*k + 6} {
							for y := 1; y < 39; y++ {
								check(x, y, color.RGBA{})
							}
						}
					}
					if mismatches > 0 {
						t.Errorf("%d pixels mismatched", mismatches)
					}
				})
			}
		}
	}
}

func TestStrokePathManyCrossings(t *testing.T) {
	const segments = 40

	var p vector.Path
	p.MoveTo(4, 48)
	for i := 1; i <= segments; i++ {
		y := float32(88)
		if i%2 == 0 {
			y = 8
		}
		p.LineTo(float32(8*i), y)
	}

	for _, antialias := range []bool{false, true} {
		t.Run(fmt.Sprintf("antialias=%t", antialias), func(t *testing.T) {
			dst := ebiten.NewImage(8*segments+8, 96)
			defer dst.Deallocate()

			vector.StrokePath(dst, &p, &vector.StrokeOptions{
				Width: 4,
			}, &vector.DrawPathOptions{
				AntiAlias: antialias,
			})

			for i := 1; i < segments; i++ {
				for _, x := range []int{8*i + 3, 8*i + 4} {
					if got, want := dst.At(x, 48), (color.RGBA{0xff, 0xff, 0xff, 0xff}); got != want {
						t.Errorf("dst.At(%d, 48): got: %v, want: %v", x, got, want)
					}
				}
				for _, x := range []int{8*i + 7, 8*i + 8} {
					if got, want := dst.At(x, 48), (color.RGBA{}); got != want {
						t.Errorf("dst.At(%d, 48): got: %v, want: %v", x, got, want)
					}
				}
			}
		})
	}
}

func TestBounds(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))

	testCases := []struct {
		name string
		path func(p *vector.Path)
		want image.Rectangle
	}{
		{
			name: "empty",
			path: func(p *vector.Path) {},
			want: image.Rectangle{},
		},
		{
			name: "moveTo only",
			path: func(p *vector.Path) {
				p.MoveTo(100, 50)
			},
			want: image.Rectangle{},
		},
		{
			name: "horizontal line",
			path: func(p *vector.Path) {
				p.MoveTo(100, 50)
				p.LineTo(200, 50)
			},
			want: image.Rect(100, 50, 200, 50),
		},
		{
			name: "vertical line",
			path: func(p *vector.Path) {
				p.MoveTo(50, 10)
				p.LineTo(50, 100)
			},
			want: image.Rect(50, 10, 50, 100),
		},
		{
			name: "diagonal line",
			path: func(p *vector.Path) {
				p.MoveTo(10.5, 20.5)
				p.LineTo(30.5, 40.5)
			},
			want: image.Rect(10, 20, 31, 41),
		},
		{
			name: "two horizontal lines",
			path: func(p *vector.Path) {
				p.MoveTo(100, 50)
				p.LineTo(200, 50)
				p.MoveTo(120, 80)
				p.LineTo(220, 80)
			},
			want: image.Rect(100, 50, 220, 80),
		},
		{
			name: "rectangle",
			path: func(p *vector.Path) {
				p.MoveTo(10, 20)
				p.LineTo(30, 20)
				p.LineTo(30, 40)
				p.LineTo(10, 40)
				p.Close()
			},
			want: image.Rect(10, 20, 30, 40),
		},
		{
			name: "nearly collinear arc",
			path: func(p *vector.Path) {
				p.MoveTo(676.47327, 1502.2303)
				p.ArcTo(257.7812, 1856.779, 1046.7478, 1188.3281, 100)
			},
			want: image.Rect(676, 1188, 1047, 1503),
		},
		{
			name: "infinite line",
			path: func(p *vector.Path) {
				p.MoveTo(0, 0)
				p.LineTo(inf, inf)
			},
			want: image.Rectangle{},
		},
		{
			name: "non-finite control point",
			path: func(p *vector.Path) {
				p.MoveTo(0, 0)
				p.QuadTo(nan, nan, 10, 10)
			},
			want: image.Rectangle{},
		},
		{
			name: "non-finite sub-path with a finite sub-path",
			path: func(p *vector.Path) {
				p.MoveTo(0, 0)
				p.LineTo(nan, nan)
				p.MoveTo(100, 100)
				p.LineTo(110, 110)
			},
			want: image.Rect(100, 100, 110, 110),
		},
		{
			name: "moveTo replacing a non-finite position",
			path: func(p *vector.Path) {
				p.MoveTo(nan, nan)
				p.MoveTo(0, 0)
				p.LineTo(10, 10)
			},
			want: image.Rect(0, 0, 10, 10),
		},
		{
			name: "addPath with a non-finite path",
			path: func(p *vector.Path) {
				var src vector.Path
				src.MoveTo(0, 0)
				src.LineTo(nan, nan)
				p.AddPath(&src, nil)
			},
			want: image.Rectangle{},
		},
		{
			name: "addPath with a non-finite geoM",
			path: func(p *vector.Path) {
				var src vector.Path
				src.MoveTo(0, 0)
				src.LineTo(10, 10)
				op := &vector.AddPathOptions{}
				op.GeoM.SetElement(0, 0, math.NaN())
				p.AddPath(&src, op)
			},
			want: image.Rectangle{},
		},
		{
			name: "addStroke with a non-finite geoM",
			path: func(p *vector.Path) {
				var src vector.Path
				src.MoveTo(0, 0)
				src.LineTo(10, 0)
				op := &vector.AddStrokeOptions{}
				op.StrokeOptions.Width = 2
				op.GeoM.SetElement(0, 0, math.NaN())
				p.AddStroke(&src, op)
			},
			want: image.Rectangle{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var p vector.Path
			tc.path(&p)
			if got, want := p.Bounds(), tc.want; got != want {
				t.Errorf("got: %v, want: %v", got, want)
			}
		})
	}
}

func TestBoundsConcurrency(t *testing.T) {
	var p vector.Path
	p.MoveTo(10, 20)
	p.LineTo(30, 40)
	p.QuadTo(50, 60, 70, 80)
	p.Close()

	// Bounds must not modify the path so that one path can be shared by multiple goroutines.
	const goroutineCount = 8
	got := make([]image.Rectangle, goroutineCount)
	var wg sync.WaitGroup
	for i := range goroutineCount {
		wg.Go(func() {
			got[i] = p.Bounds()
		})
	}
	wg.Wait()

	for i, b := range got {
		if want := image.Rect(10, 20, 70, 80); b != want {
			t.Errorf("%d: got: %v, want: %v", i, b, want)
		}
	}
}

func TestStrokeMiterJoinNearlyCollinear(t *testing.T) {
	var p vector.Path
	p.MoveTo(676.47327, 1502.2303)
	p.LineTo(257.7812, 1856.779)
	p.LineTo(1046.7478, 1188.3281)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.LineJoin = vector.LineJoinMiter
	op.StrokeOptions.MiterLimit = 4
	op.StrokeOptions.Width = 1

	var sp vector.Path
	sp.AddStroke(&p, op)

	got := sp.Bounds()
	if got, want := got, image.Rect(257, 1187, 1048, 1858); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
}

func TestStrokeRoundJoin(t *testing.T) {
	testCases := []struct {
		name      string
		end       image.Point
		covered   image.Point
		uncovered image.Point
	}{
		{
			name:      "left turn",
			end:       image.Pt(100, 20),
			covered:   image.Pt(118, 144),
			uncovered: image.Pt(139, 139),
		},
		{
			name:      "right turn",
			end:       image.Pt(100, 180),
			covered:   image.Pt(118, 55),
			uncovered: image.Pt(139, 60),
		},
		{
			name:      "u-turn",
			end:       image.Pt(20, 100),
			covered:   image.Pt(147, 99),
			uncovered: image.Pt(153, 99),
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var p vector.Path
			p.MoveTo(20, 100)
			p.LineTo(100, 100)
			p.LineTo(float32(tc.end.X), float32(tc.end.Y))

			dst := ebiten.NewImage(200, 200)
			defer dst.Deallocate()
			op := &vector.StrokeOptions{}
			op.Width = 100
			op.LineJoin = vector.LineJoinRound
			vector.StrokePath(dst, &p, op, nil)

			if got, want := dst.At(tc.covered.X, tc.covered.Y), (color.RGBA{0xff, 0xff, 0xff, 0xff}); got != want {
				t.Errorf("%v: got: %v, want: %v", tc.covered, got, want)
			}
			if got, want := dst.At(tc.uncovered.X, tc.uncovered.Y), (color.RGBA{}); got != want {
				t.Errorf("%v: got: %v, want: %v", tc.uncovered, got, want)
			}
		})
	}
}

func TestStrokeRoundCap(t *testing.T) {
	var p vector.Path
	p.MoveTo(100, 100)
	p.LineTo(200, 100)

	dst := ebiten.NewImage(300, 200)
	defer dst.Deallocate()
	op := &vector.StrokeOptions{}
	op.Width = 100
	op.LineCap = vector.LineCapRound
	vector.StrokePath(dst, &p, op, nil)

	covered := []image.Point{
		image.Pt(52, 99),
		image.Pt(66, 67),
		image.Pt(66, 132),
		image.Pt(247, 99),
		image.Pt(233, 67),
		image.Pt(233, 132),
	}
	for _, pt := range covered {
		if got, want := dst.At(pt.X, pt.Y), (color.RGBA{0xff, 0xff, 0xff, 0xff}); got != want {
			t.Errorf("%v: got: %v, want: %v", pt, got, want)
		}
	}
	uncovered := []image.Point{
		image.Pt(46, 99),
		image.Pt(59, 60),
		image.Pt(59, 139),
		image.Pt(253, 99),
		image.Pt(240, 60),
		image.Pt(240, 139),
	}
	for _, pt := range uncovered {
		if got, want := dst.At(pt.X, pt.Y), (color.RGBA{}); got != want {
			t.Errorf("%v: got: %v, want: %v", pt, got, want)
		}
	}
}

func TestCubicSinglePoint(t *testing.T) {
	for _, state := range []string{"empty", "open", "closed"} {
		t.Run(state, func(t *testing.T) {
			var p vector.Path
			if state != "empty" {
				p.MoveTo(1.1, 2.2)
			}
			if state == "closed" {
				p.Close()
			}
			p.CubicTo(1.1, 2.2, 1.1, 2.2, 1.1, 2.2)
			if b := p.Bounds(); !b.Empty() {
				t.Errorf("Bounds of a single point: got %v, want empty", b)
			}
			p.LineTo(5, 6)
			if got, want := p.Bounds(), image.Rect(1, 2, 5, 6); got != want {
				t.Errorf("Bounds after LineTo: got %v, want %v", got, want)
			}
		})
	}
}

func TestArcCollapsedCubic(t *testing.T) {
	for _, dir := range []vector.Direction{vector.Clockwise, vector.CounterClockwise} {
		var p vector.Path
		start := float32(0.5)
		end := math.Nextafter32(start, 1)
		if dir == vector.CounterClockwise {
			start, end = end, start
		}
		// The nonzero sweep produces coincident cubic points at float64 precision.
		p.Arc(0.1, 2.2, 1e-10, start, end, dir)
		if b := p.Bounds(); !b.Empty() {
			t.Errorf("Direction %d: Bounds of a collapsed arc: got %v, want empty", dir, b)
		}
		p.LineTo(1, 3)
		if got, want := p.Bounds(), image.Rect(0, 2, 1, 3); got != want {
			t.Errorf("Direction %d: Bounds after LineTo: got %v, want %v", dir, got, want)
		}
	}
}

func TestQuadCuspIsKept(t *testing.T) {
	var p vector.Path
	p.MoveTo(0, 0)
	p.QuadTo(10, 10, 0, 0)

	// The cusp reaches (5, 5) at t=0.5.
	if got, want := p.Bounds(), image.Rect(0, 0, 5, 5); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}

	var d vector.Path
	d.MoveTo(5, 5)
	d.QuadTo(5, 5, 5, 5)
	if b := d.Bounds(); !b.Empty() {
		t.Errorf("Bounds of a single point: got %v, want empty", b)
	}
}

func TestStrokeQuadCusp(t *testing.T) {
	var p vector.Path
	p.MoveTo(0, 0)
	p.LineTo(100, 0)
	p.QuadTo(100, 50, 100, 0)
	p.LineTo(200, 0)

	// The cusp reaches (100, 25) at its midpoint, so it is equivalent to this out-and-back path.
	var l vector.Path
	l.MoveTo(0, 0)
	l.LineTo(100, 0)
	l.LineTo(100, 25)
	l.LineTo(100, 0)
	l.LineTo(200, 0)

	for _, lineJoin := range []vector.LineJoin{vector.LineJoinMiter, vector.LineJoinBevel, vector.LineJoinRound} {
		op := &vector.AddStrokeOptions{}
		op.StrokeOptions.Width = 10
		op.StrokeOptions.LineJoin = lineJoin

		var sp vector.Path
		sp.AddStroke(&p, op)
		var lp vector.Path
		lp.AddStroke(&l, op)

		// The stroked cusp must agree with the stroked out-and-back path exactly, including the joint at the tip.
		if got, want := vector.PathOperationsString(&sp), vector.PathOperationsString(&lp); got != want {
			t.Errorf("LineJoin %d: got:\n%v\nwant:\n%v", lineJoin, got, want)
		}
	}

	// The bounds of the cusp must be kept.
	if got, want := p.Bounds(), image.Rect(0, 0, 200, 25); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
}

func TestStrokeTinyQuadCusp(t *testing.T) {
	// The cusp's extremum is halfway between adjacent float32 input coordinates.
	var p vector.Path
	p.MoveTo(1e7, 0)
	p.QuadTo(1e7+1, 0, 1e7, 0)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.Width = 4
	op.GeoM.Translate(-1e7, 0)
	op.GeoM.Scale(2, 1)

	var sp vector.Path
	sp.AddStroke(&p, op)
	if got, want := vector.SubPathCount(&sp), 1; got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
	if got, want := sp.Bounds(), image.Rect(0, -2, 1, 2); got != want {
		t.Errorf("got: %v, want: %v", got, want)
	}
}

func TestStrokeHugeQuadCusp(t *testing.T) {
	// The midpoint of this cusp must not overflow to infinity in float32.
	var p vector.Path
	p.MoveTo(3.0e38, 1)
	p.QuadTo(3.4e38, 1, 3.0e38, 1)
	before := vector.PathOperationsString(&p)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.Width = 4

	var sp vector.Path
	sp.AddStroke(&p, op)

	// AddStroke must not modify the source path.
	if got, want := vector.PathOperationsString(&p), before; got != want {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}

	// The cusp is equivalent to this out-and-back path, whose midpoint (3.2e38, 1) doesn't overflow to infinity.
	var l vector.Path
	l.MoveTo(3.0e38, 1)
	l.LineTo(3.2e38, 1)
	l.LineTo(3.0e38, 1)

	var lp vector.Path
	lp.AddStroke(&l, op)

	// The stroked cusp must agree with the stroked out-and-back path exactly.
	if got, want := vector.PathOperationsString(&sp), vector.PathOperationsString(&lp); got != want {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}
}

func TestAddStrokeAfterMoveTo(t *testing.T) {
	testCases := []struct {
		name string
		dst  func(p *vector.Path)
	}{
		{
			name: "moveTo",
			dst: func(p *vector.Path) {
				p.MoveTo(5, 5)
			},
		},
		{
			name: "moveTo and close",
			dst: func(p *vector.Path) {
				p.MoveTo(5, 5)
				p.Close()
			},
		},
	}

	var src vector.Path
	src.MoveTo(0, 0)
	src.LineTo(100, 0)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.Width = 4
	op.GeoM.Translate(100, 100)

	var stroked vector.Path
	stroked.AddStroke(&src, op)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var dst vector.Path
			tc.dst(&dst)
			dst.AddStroke(&src, op)
			if got, want := vector.PathOperationsString(&dst), vector.PathOperationsString(&stroked); got != want {
				t.Errorf("got:\n%v\nwant:\n%v", got, want)
			}
		})
	}
}

func TestAddStrokeNothingAfterMoveTo(t *testing.T) {
	var src vector.Path
	src.MoveTo(0, 0)
	src.LineTo(0, 0)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.Width = 4

	var dst vector.Path
	dst.MoveTo(5, 5)
	dst.Close()
	dst.AddStroke(&src, op)
	if got, want := vector.PathOperationsString(&dst), "MoveTo(5, 5)\nClose()\n"; got != want {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}

	dst.LineTo(10, 10)
	if got, want := vector.PathOperationsString(&dst), "MoveTo(5, 5)\nClose()\nMoveTo(5, 5)\nLineTo(10, 10)\n"; got != want {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}
}

func TestAddStrokeSelfAfterMoveTo(t *testing.T) {
	var line1 vector.Path
	line1.MoveTo(0, 0)
	line1.LineTo(100, 0)

	var line2 vector.Path
	line2.MoveTo(0, 50)
	line2.LineTo(100, 50)

	var empty vector.Path
	empty.MoveTo(300, 300)

	var src vector.Path
	src.AddPath(&empty, nil)
	src.AddPath(&line1, nil)
	src.AddPath(&empty, nil)
	src.AddPath(&line2, nil)

	op := &vector.AddStrokeOptions{}
	op.StrokeOptions.Width = 4

	var stroked vector.Path
	stroked.AddStroke(&src, op)

	var p vector.Path
	p.AddPath(&src, nil)
	p.MoveTo(200, 200)
	p.AddStroke(&p, op)
	if got, want := vector.PathOperationsString(&p), vector.PathOperationsString(&src)+vector.PathOperationsString(&stroked); got != want {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}
}

func TestAddStrokeAllocs(t *testing.T) {
	testCases := []struct {
		name  string
		build func(p *vector.Path)
	}{
		{
			name: "no cusp",
			build: func(p *vector.Path) {
				p.MoveTo(0, 0)
				p.LineTo(100, 0)
				p.QuadTo(100, 50, 50, 50)
				p.LineTo(0, 0)
				p.Close()
			},
		},
		{
			name: "one cusp",
			build: func(p *vector.Path) {
				p.MoveTo(0, 0)
				p.LineTo(100, 0)
				p.QuadTo(100, 50, 100, 0)
				p.LineTo(200, 0)
			},
		},
		{
			name: "cusps in multiple sub-paths",
			build: func(p *vector.Path) {
				for i := range 3 {
					x := float32(i) * 100
					p.MoveTo(x, 0)
					p.QuadTo(x+50, 50, x, 0)
					p.LineTo(x+30, 30)
					p.QuadTo(x+60, 60, x+30, 30)
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			op := &vector.AddStrokeOptions{}
			op.StrokeOptions.Width = 4

			var src vector.Path
			var dst vector.Path
			// Stroking must not allocate for a path that is reset and rebuilt repeatedly.
			if got := testing.AllocsPerRun(10, func() {
				src.Reset()
				tc.build(&src)
				dst.Reset()
				dst.AddStroke(&src, op)
			}); got != 0 {
				t.Errorf("allocations: got: %v, want: 0", got)
			}
		})
	}
}

func TestAddStrokeInvalidWidth(t *testing.T) {
	var src vector.Path
	src.MoveTo(4, 4)
	src.LineTo(28, 28)
	for _, width := range []float32{0, -2, float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		var dst vector.Path
		dst.MoveTo(1, 2)
		dst.LineTo(3, 4)
		before := vector.PathOperationsString(&dst)
		checkStrokeWidthPanic(t, width, func() {
			dst.AddStroke(&src, &vector.AddStrokeOptions{
				StrokeOptions: vector.StrokeOptions{
					Width: width,
				},
			})
		})
		if got := vector.PathOperationsString(&dst); got != before {
			t.Errorf("width %v changed the path", width)
		}
		// Continuing the path checks that rejection preserved its current position.
		dst.LineTo(5, 6)
		var want vector.Path
		want.MoveTo(1, 2)
		want.LineTo(3, 4)
		want.LineTo(5, 6)
		if vector.PathOperationsString(&dst) != vector.PathOperationsString(&want) {
			t.Errorf("width %v changed subsequent path operations", width)
		}
	}
}

func TestPathNonFiniteArguments(t *testing.T) {
	operations := []struct {
		name string
		args []float32
		call func(*vector.Path, []float32)
	}{
		{
			name: "MoveTo",
			args: []float32{12, 18},
			call: func(p *vector.Path, a []float32) { p.MoveTo(a[0], a[1]) },
		},
		{
			name: "LineTo",
			args: []float32{12, 18},
			call: func(p *vector.Path, a []float32) { p.LineTo(a[0], a[1]) },
		},
		{
			name: "QuadTo",
			args: []float32{12, 18, 24, 8},
			call: func(p *vector.Path, a []float32) { p.QuadTo(a[0], a[1], a[2], a[3]) },
		},
		{
			name: "CubicTo",
			args: []float32{12, 18, 24, 8, 28, 20},
			call: func(p *vector.Path, a []float32) { p.CubicTo(a[0], a[1], a[2], a[3], a[4], a[5]) },
		},
	}
	for _, operation := range operations {
		for _, state := range []string{"empty", "move", "open", "closed"} {
			t.Run(operation.name+"/"+state, func(t *testing.T) {
				var got, want vector.Path
				for _, p := range []*vector.Path{&got, &want} {
					if state != "empty" {
						p.MoveTo(2, 3)
					}
					if state == "open" || state == "closed" {
						p.LineTo(20, 4)
						p.LineTo(18, 16)
					}
					if state == "closed" {
						p.Close()
					}
				}
				// Populate the legacy cache before ignored operations.
				got.AppendVerticesAndIndicesForFilling(nil, nil)
				for _, value := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
					for i := range operation.args {
						args := append([]float32(nil), operation.args...)
						args[i] = value
						operation.call(&got, args)
					}
				}
				// Continuation exposes changes to the current position and closure.
				for _, p := range []*vector.Path{&got, &want} {
					p.LineTo(25, 25)
					p.LineTo(4, 28)
				}
				gotVertices, gotIndices := got.AppendVerticesAndIndicesForFilling(nil, nil)
				wantVertices, wantIndices := want.AppendVerticesAndIndicesForFilling(nil, nil)
				if !reflect.DeepEqual(gotVertices, wantVertices) || !reflect.DeepEqual(gotIndices, wantIndices) {
					t.Error("ignored geometry changed the continued path")
				}
				if got, want := got.Bounds(), want.Bounds(); got != want {
					t.Errorf("Bounds: got %v, want %v", got, want)
				}
			})
		}
	}
}

func TestPathNonFiniteTransform(t *testing.T) {
	for _, stroke := range []bool{false, true} {
		for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			var got, want vector.Path
			for _, p := range []*vector.Path{&got, &want} {
				p.MoveTo(2, 3)
				p.LineTo(20, 4)
			}
			if stroke {
				var matrix ebiten.GeoM
				matrix.SetElement(0, 0, value)
				checkStrokeWidthPanic(t, -1, func() {
					got.AddStroke(&got, &vector.AddStrokeOptions{
						StrokeOptions: vector.StrokeOptions{
							Width: -1,
						},
						GeoM: matrix,
					})
				})
			}
			for i := range 2 {
				for j := range 3 {
					var matrix ebiten.GeoM
					matrix.SetElement(i, j, value)
					if stroke {
						got.AddStroke(&got, &vector.AddStrokeOptions{
							StrokeOptions: vector.StrokeOptions{
								Width: 2,
							},
							GeoM: matrix,
						})
					} else {
						got.AddPath(&got, &vector.AddPathOptions{
							GeoM: matrix,
						})
					}
				}
			}
			for _, p := range []*vector.Path{&got, &want} {
				p.LineTo(25, 25)
				p.Close()
			}
			gotVertices, gotIndices := got.AppendVerticesAndIndicesForFilling(nil, nil)
			wantVertices, wantIndices := want.AppendVerticesAndIndicesForFilling(nil, nil)
			if !reflect.DeepEqual(gotVertices, wantVertices) || !reflect.DeepEqual(gotIndices, wantIndices) {
				t.Errorf("stroke=%v, transform=%v: ignored transform changed the continued path", stroke, value)
			}
		}
	}
}
