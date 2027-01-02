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

// NewCustomCursorShape creates a custom cursor shape from images.
//
// baseWidth and baseHeight specify the cursor's size in device-independent pixels.
// The hotspot (hotspotX, hotspotY) is relative to the cursor's upper-left corner
// in the same units.
//
// images can be in any order and need not include an image of the base size.
// The image most suitable for the display scale is used, scaled as needed.
//
// NewCustomCursorShape copies images, so the caller can modify or dispose of them
// after the call.
//
// NewCustomCursorShape panics if images is empty, any image is nil or empty,
// baseWidth or baseHeight is not positive, or the hotspot is outside the cursor.
func NewCustomCursorShape(images []image.Image, baseWidth, baseHeight, hotspotX, hotspotY int) *CustomCursorShape {
	if len(images) == 0 {
		panic("ebiten: cursor images are empty")
	}

	if baseWidth <= 0 || baseHeight <= 0 {
		panic("ebiten: cursor base size must be positive")
	}

	base := image.Rect(0, 0, baseWidth, baseHeight)

	hotspot := image.Pt(hotspotX, hotspotY)
	if !hotspot.In(base) {
		panic("ebiten: cursor hotspot is outside the base rectangle")
	}

	for _, img := range images {
		if img == nil {
			panic("ebiten: cursor image is nil")
		}

		b := img.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			panic("ebiten: cursor image is empty")
		}
	}

	copied := make([]image.Image, len(images))
	for i, img := range images {
		copied[i] = copyCursorImage(img)
	}

	return &CustomCursorShape{shape: ui.NewCustomCursorShape(copied, base.Size(), hotspot)}
}

func copyCursorImage(img image.Image) image.Image {
	if img, ok := img.(*Image); ok {
		// Copy on the GPU so this also works before RunGame starts, when
		// reading pixels from an Image is not possible.
		return NewImageFromImage(img)
	}

	b := img.Bounds()
	copied := image.NewNRGBA(image.Rectangle{Max: b.Size()})
	draw.Draw(copied, copied.Bounds(), img, b.Min, draw.Src)

	return copied
}

// SetCustomCursorShape overrides the standard cursor shape without changing
// the cursor mode.
// Passing nil restores the latest shape set by [SetCursorShape].
//
// Changes take effect during a frame, after Update and before Draw.
// If multiple changes are pending, only the last one is applied.
//
// If custom cursors are unsupported or the scaled cursor exceeds the
// platform's size limit, the standard cursor shape is used.
// The same applies if the platform rejects the cursor image for another reason.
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
