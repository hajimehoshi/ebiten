// Copyright 2026 The Ebitengine Authors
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

//go:build !android && !ios && !js && !nintendosdk && !playstation5

package ui

import (
	"cmp"
	"errors"
	"image"
	"math"
	"slices"

	"golang.org/x/image/draw"

	"github.com/hajimehoshi/ebiten/v2/internal/glfw"
	"github.com/hajimehoshi/ebiten/v2/internal/thread"
)

type CustomCursorShape struct {
	images   []image.Image
	baseSize image.Point
	hotspot  image.Point
}

func NewCustomCursorShape(images []image.Image, baseSize, hotspot image.Point, snapshot func(image.Image) image.Image) *CustomCursorShape {
	snapshots := make([]image.Image, len(images))
	for i, img := range images {
		snapshots[i] = snapshot(img)
	}

	slices.SortStableFunc(snapshots, func(a, b image.Image) int {
		x, y := a.Bounds().Size(), b.Bounds().Size()
		return cmp.Or(cmp.Compare(int64(x.X)*int64(x.Y), int64(y.X)*int64(y.Y)), cmp.Compare(x.X, y.X))
	})

	return &CustomCursorShape{images: snapshots, baseSize: baseSize, hotspot: hotspot}
}

func (s *CustomCursorShape) selectImage(target image.Point) int {
	for i, img := range s.images {
		size := img.Bounds().Size()
		if size.X >= target.X && size.Y >= target.Y {
			return i
		}
	}

	return len(s.images) - 1
}

// imageForScale must be called on the game thread to read *ebiten.Image pixels.
// It returns nil if the scaled dimensions exceed the platform's cursor limit.
func (s *CustomCursorShape) imageForScale(scale float64) (*image.NRGBA, image.Point) {
	scaled := func(n int) float64 { return math.Round(float64(n) * scale) }

	w, h := scaled(s.baseSize.X), scaled(s.baseSize.Y)
	if w > glfw.MaxCursorSize || h > glfw.MaxCursorSize {
		return nil, image.Point{}
	}

	size := image.Pt(max(1, int(w)), max(1, int(h)))
	// Rounding can put the hotspot just outside a downscaled image.
	hotspot := image.Pt(min(size.X-1, int(scaled(s.hotspot.X))), min(size.Y-1, int(scaled(s.hotspot.Y))))

	i := s.selectImage(size)
	if src, ok := s.images[i].(*image.Uniform); ok {
		dst := image.NewNRGBA(image.Rectangle{Max: size})
		draw.Draw(dst, dst.Bounds(), src, image.Point{}, draw.Src)

		return dst, hotspot
	}

	img, ok := s.images[i].(*image.NRGBA)
	if !ok {
		// Cache the original pixels, not the previous monitor's scaled bitmap.
		src := s.images[i]
		b := src.Bounds()
		// Read an *ebiten.Image in bulk instead of calling At for each pixel.
		// ReadPixels returns premultiplied RGBA, not the NRGBA GLFW needs.
		if reader, ok := src.(interface{ ReadPixels([]byte) }); ok {
			rgba := image.NewRGBA(b)
			reader.ReadPixels(rgba.Pix)
			src = rgba
		}

		img = image.NewNRGBA(image.Rectangle{Max: b.Size()})
		draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
		s.images[i] = img
	}

	srcSize := img.Bounds().Size()
	if srcSize == size {
		return img, hotspot
	}

	scaler := draw.NearestNeighbor
	if size.X < srcSize.X || size.Y < srcSize.Y {
		// Nearest-neighbor downsampling can skip thin strokes entirely.
		scaler = draw.BiLinear
	}

	dst := image.NewNRGBA(image.Rectangle{Max: size})
	scaler.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)

	return dst, hotspot
}

func (u *UserInterface) discardCustomCursor() {
	if shape := u.customCursorShape.Load(); shape != nil {
		shape.images = nil
	}
}

type cursorUpdate struct {
	u       *glfwBackend
	img     *image.NRGBA
	hotspot image.Point
	scale   float64
}

// prepareCustomCursor runs on the game thread. A nil update means no change,
// while an update with a nil image restores the standard cursor.
func (u *glfwBackend) prepareCustomCursor(scale float64) *cursorUpdate {
	if !u.customCursorSupported {
		u.discardCustomCursor()
		return nil
	}

	// On Windows, WM_DPICHANGED can change the window scale without updating
	// the cached monitor scale.
	if s := u.windowContentScale.Load(); s != nil {
		scale = float64(*s)
	}

	shape := u.customCursorShape.Load()
	if shape == u.lastCustomCursorShape && (shape == nil || scale == u.lastCustomCursorScale) {
		return nil
	}

	u.lastCustomCursorShape, u.lastCustomCursorScale = shape, scale

	update := &cursorUpdate{u: u, scale: scale}
	if shape != nil {
		update.img, update.hotspot = shape.imageForScale(scale)
	}

	return update
}

// apply replaces the window's only custom cursor on the main thread.
func (c *cursorUpdate) apply() error {
	u := c.u
	if u.isTerminated() {
		return nil
	}

	var next *glfw.Cursor

	if c.img != nil {
		var err error

		next, err = glfw.CreateCursor(c.img, c.hotspot.X, c.hotspot.Y, c.scale)
		if err != nil && !errors.Is(err, glfw.ErrFormatUnavailable) {
			return err
		}
	}

	old := u.customCursor

	u.customCursor = next
	if err := u.window.SetCursor(u.currentCursor()); err != nil {
		return err
	}

	if old != nil {
		return old.Destroy()
	}

	return nil
}

// currentCursor must be called from the main thread.
func (u *glfwBackend) currentCursor() *glfw.Cursor {
	if u.customCursor != nil {
		return u.customCursor
	}

	return glfwSystemCursors[u.getCursorShape()]
}

func (u *glfwBackend) applyCursorShape() {
	thread.CallWithArg(u.mainThread, func(u *glfwBackend) {
		if u.isTerminated() || u.customCursor != nil {
			return
		}

		if err := u.window.SetCursor(u.currentCursor()); err != nil {
			u.setError(err)
		}
	}, u)
}
