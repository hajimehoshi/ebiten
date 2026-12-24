// Copyright 2019 The Ebiten Authors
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

package ebiten

import (
	"image"
	"image/draw"

	"github.com/hajimehoshi/ebiten/v2/internal/ui"
)

// CursorModeType represents a render and coordinate mode of a mouse cursor.
type CursorModeType int

// CursorModeTypes
const (
	CursorModeVisible  CursorModeType = CursorModeType(ui.CursorModeVisible)
	CursorModeHidden   CursorModeType = CursorModeType(ui.CursorModeHidden)
	CursorModeCaptured CursorModeType = CursorModeType(ui.CursorModeCaptured)
)

// CursorShapeType represents a shape of a mouse cursor.
type CursorShapeType int

// CursorShapeTypes
const (
	CursorShapeDefault    CursorShapeType = CursorShapeType(ui.CursorShapeDefault)
	CursorShapeText       CursorShapeType = CursorShapeType(ui.CursorShapeText)
	CursorShapeCrosshair  CursorShapeType = CursorShapeType(ui.CursorShapeCrosshair)
	CursorShapePointer    CursorShapeType = CursorShapeType(ui.CursorShapePointer)
	CursorShapeEWResize   CursorShapeType = CursorShapeType(ui.CursorShapeEWResize)
	CursorShapeNSResize   CursorShapeType = CursorShapeType(ui.CursorShapeNSResize)
	CursorShapeNESWResize CursorShapeType = CursorShapeType(ui.CursorShapeNESWResize)
	CursorShapeNWSEResize CursorShapeType = CursorShapeType(ui.CursorShapeNWSEResize)
	CursorShapeMove       CursorShapeType = CursorShapeType(ui.CursorShapeMove)
	CursorShapeNotAllowed CursorShapeType = CursorShapeType(ui.CursorShapeNotAllowed)
)

// CursorShape returns the standard cursor shape, even when a custom cursor
// shape is active.
//
// CursorShape returns CursorShapeDefault on mobiles, Nintendo Switch, and PlayStation 5.
//
// CursorShape is concurrent-safe.
func CursorShape() CursorShapeType {
	return CursorShapeType(ui.Get().CursorShape())
}

// SetCursorShape sets the standard cursor shape.
//
// While a custom cursor shape is active, the standard shape is remembered
// but not displayed until [SetCustomCursorShape] is called with nil.
//
// If the platform doesn't implement the given shape, the default cursor shape is used.
// This has no effect on mobiles, Nintendo Switch, and PlayStation 5.
//
// SetCursorShape is concurrent-safe.
func SetCursorShape(shape CursorShapeType) {
	ui.Get().SetCursorShape(ui.CursorShape(shape))
}

// CustomCursorShape is a reusable native cursor created by [NewCustomCursorShape].
type CustomCursorShape struct {
	shape *ui.CustomCursorShape
}

// NewCustomCursorShape creates a custom cursor shape from img.
// Each pixel of img represents one device-independent pixel.
// The hotspot (x, y) is the mouse position in device-independent pixels
// relative to the image's upper-left corner.
// NewCustomCursorShape panics if img is nil or the hotspot is outside img.
//
// NewCustomCursorShape copies img before returning.
// The caller can then modify or dispose of img, even if the shape has not
// been applied yet.
//
// The cursor size and hotspot follow the display scale factor.
// For example, on a 2× display, a 16×16 image with hotspot (4, 4) occupies
// 32×32 display pixels with hotspot (8, 8).
func NewCustomCursorShape(img image.Image, x, y int) *CustomCursorShape {
	if img == nil {
		panic("ebiten: cursor image is nil")
	}

	b := img.Bounds()
	bounds := image.Rectangle{Max: b.Size()}

	hotspot := image.Pt(x, y)
	if !hotspot.In(bounds) {
		panic("ebiten: cursor hotspot is outside the image")
	}

	if src, ok := img.(*Image); ok {
		// Copy on the GPU so this also works before RunGame starts, when
		// reading pixels from an Image is not possible.
		img = NewImageFromImage(src)
	} else {
		snapshot := image.NewNRGBA(bounds)
		draw.Draw(snapshot, bounds, img, b.Min, draw.Src)
		img = snapshot
	}

	return &CustomCursorShape{shape: ui.NewCustomCursorShape(img, hotspot)}
}

// SetCustomCursorShape overrides the standard cursor shape without changing
// the cursor mode.
// Passing nil restores the latest shape set by [SetCursorShape].
//
// If custom cursors are unsupported, the standard cursor shape is used.
// SetCustomCursorShape does nothing on non-desktop platforms.
//
// SetCustomCursorShape is concurrent-safe.
func SetCustomCursorShape(shape *CustomCursorShape) {
	if shape == nil {
		ui.Get().SetCustomCursorShape(nil)
		return
	}

	ui.Get().SetCustomCursorShape(shape.shape)
}
