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
	"image/color"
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
// baseWidth and baseHeight specify the cursor's logical size in
// device-independent pixels.
// The hotspot (hotspotX, hotspotY) is relative to the base rectangle's
// upper-left corner in the same units.
//
// The images can be in any order and need not include an image at the base size.
// Ebitengine selects the smallest image that covers the cursor's target width
// and height in display pixels, or the largest image if none is large enough.
// It scales the selected image as needed and repeats the selection when the
// display scale changes.
//
// NewCustomCursorShape panics if images is empty, any image is nil or empty,
// baseWidth or baseHeight is not positive, or the hotspot is outside the base
// rectangle.
//
// On desktops, NewCustomCursorShape copies all images before returning.
// On other platforms, it validates the arguments without reading pixels.
// The caller can then modify or dispose of the source images, even if the
// shape has not been applied.
//
// For example, a single 64×64 image with a base size of 32×32 and hotspot
// (4, 4) is downsampled to 32×32 on a 1× display.
// On a 2× display, Ebitengine uses the original pixels with hotspot (8, 8).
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

	return &CustomCursorShape{shape: ui.NewCustomCursorShape(images, base.Size(), hotspot, snapshotCursorImage)}
}

func snapshotCursorImage(img image.Image) image.Image {
	switch src := img.(type) {
	case *Image:
		// Copy on the GPU so this also works before RunGame starts, when
		// reading pixels from an Image is not possible.
		return NewImageFromImage(src)
	case *image.Uniform:
		// Snapshot the color without allocating the uniform's unbounded rectangle.
		return image.NewUniform(color.NRGBAModel.Convert(src.C))
	default:
		b := img.Bounds()
		snapshot := image.NewNRGBA(image.Rectangle{Max: b.Size()})
		draw.Draw(snapshot, snapshot.Bounds(), img, b.Min, draw.Src)

		return snapshot
	}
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
