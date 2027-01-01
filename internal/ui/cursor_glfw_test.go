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
	"image"
	"image/color"
	"runtime"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/glfw"
)

type cursorWakeupBackend struct {
	uiBackend
	wakeups int
	update  func()
}

func (b *cursorWakeupBackend) ScheduleFrame() {
	b.wakeups++
}

func (b *cursorWakeupBackend) updateWindowImagesIfNeeded(float64) error {
	b.update()
	return nil
}

func TestCustomCursorCoalescesWakeups(t *testing.T) {
	t.Parallel()

	u := &UserInterface{}
	b := &cursorWakeupBackend{}
	u.setRunningBackend(b)

	first, last := &CustomCursorShape{}, &CustomCursorShape{}
	u.SetCustomCursorShape(first)
	u.SetCustomCursorShape(nil)
	u.SetCustomCursorShape(last)

	if b.wakeups != 1 {
		t.Fatalf("got %d wakeups for one burst; want 1", b.wakeups)
	}

	var applied *CustomCursorShape

	b.update = func() {
		applied = u.customCursorShape.Load()
		u.SetCustomCursorShape(first)
	}

	if err := u.updateWindowImagesIfNeeded(1); err != nil {
		t.Fatal(err)
	}

	if applied != last {
		t.Fatal("did not apply the last cursor in the burst")
	}

	if b.wakeups != 2 {
		t.Fatalf("got %d wakeups after changing the cursor during application; want 2", b.wakeups)
	}

	if err := u.updateWindowImagesIfNeeded(1); err != nil {
		t.Fatal(err)
	}

	if applied != first {
		t.Fatal("lost the cursor requested during application")
	}
}

func TestSelectCursorImage(t *testing.T) {
	t.Parallel()

	images := []image.Image{
		image.NewNRGBA(image.Rect(0, 0, 64, 64)),
		image.NewNRGBA(image.Rect(0, 0, 16, 16)),
		image.NewNRGBA(image.Rect(0, 0, 32, 32)),
		image.NewNRGBA(image.Rect(0, 0, 48, 48)),
		image.NewNRGBA(image.Rect(0, 0, 48, 24)),
		image.NewNRGBA(image.Rect(0, 0, 24, 48)),
	}
	shape := NewCustomCursorShape(images, image.Pt(32, 32), image.Point{}, func(img image.Image) image.Image { return img })

	tests := []struct {
		name   string
		target image.Point
		want   int
	}{
		{name: "exact", target: image.Pt(32, 32), want: 2},
		{name: "downsample", target: image.Pt(24, 24), want: 2},
		{name: "cover both dimensions", target: image.Pt(40, 40), want: 3},
		{name: "wide", target: image.Pt(40, 24), want: 4},
		{name: "tall", target: image.Pt(24, 40), want: 5},
		{name: "largest", target: image.Pt(64, 64), want: 0},
		{name: "fallback", target: image.Pt(65, 65), want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shape.images[shape.selectImage(tt.target)]
			if want := images[tt.want]; got != want {
				t.Errorf("source size for %v = %v; want %v", tt.target, got.Bounds().Size(), want.Bounds().Size())
			}
		})
	}
}

func TestCustomCursorWindowScaleChange(t *testing.T) {
	t.Parallel()

	u := &glfwBackend{UserInterface: &UserInterface{}, customCursorSupported: true}
	u.SetCustomCursorShape(&CustomCursorShape{images: []image.Image{image.White}, baseSize: image.Pt(16, 16), hotspot: image.Pt(4, 4)})

	if c := u.prepareCustomCursor(1); c == nil || c.img.Bounds().Size() != image.Pt(16, 16) || c.hotspot != image.Pt(4, 4) {
		t.Fatal("expected a 16×16 cursor with hotspot (4, 4) at 1×")
	}

	// The monitor's cached scale stays at 1 even after WM_DPICHANGED.
	u.windowContentScale.Store(new(float32(1.5)))

	if c := u.prepareCustomCursor(1); c == nil || c.img.Bounds().Size() != image.Pt(24, 24) || c.hotspot != image.Pt(6, 6) {
		t.Fatal("expected a 24×24 cursor with hotspot (6, 6) at 1.5×")
	}

	if u.prepareCustomCursor(1) != nil {
		t.Fatal("unchanged shape and scale should not recreate the native cursor")
	}
}

func TestCustomCursorRestoresLatestStandardShape(t *testing.T) {
	old := glfwSystemCursors

	t.Cleanup(func() { glfwSystemCursors = old })

	text, custom := &glfw.Cursor{}, &glfw.Cursor{}
	glfwSystemCursors = map[CursorShape]*glfw.Cursor{CursorShapeText: text}

	u := &glfwBackend{UserInterface: &UserInterface{}, customCursor: custom}
	u.SetCursorShape(CursorShapeText)

	if u.currentCursor() != custom {
		t.Fatal("changing the standard shape replaced the custom cursor")
	}

	u.customCursor = nil
	if u.currentCursor() != text {
		t.Fatal("clearing the override did not restore the latest standard shape")
	}
}

func TestCursorReselectsOriginalImageOnScaleChange(t *testing.T) {
	t.Parallel()

	low := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	high := image.NewRGBA(image.Rect(10, 20, 74, 84))
	red := color.NRGBA{R: 255, A: 255}
	blue := color.NRGBA{B: 255, A: 255}

	low.SetNRGBA(0, 0, red)
	high.Set(10, 20, blue)
	shape := NewCustomCursorShape([]image.Image{high, low}, image.Pt(32, 32), image.Pt(4, 4), func(img image.Image) image.Image { return img })

	for _, tt := range []struct {
		scale float64
		want  color.NRGBA
	}{
		{1, red},
		{2, blue},
		{1, red},
	} {
		img, _ := shape.imageForScale(tt.scale)
		if got := img.NRGBAAt(0, 0); got != tt.want {
			t.Errorf("at %v×, first pixel = %v; want %v", tt.scale, got, tt.want)
		}

		if got := img.NRGBAAt(1, 0); got != (color.NRGBA{}) {
			t.Errorf("at %v×, adjacent pixel = %v; want transparent", tt.scale, got)
		}
	}
}

type cursorPixelReader struct {
	*image.RGBA
	reads int
}

func (r *cursorPixelReader) ReadPixels(pixels []byte) {
	r.reads++
	copy(pixels, r.Pix)
}

func TestCursorReadsPremultipliedPixelsOnce(t *testing.T) {
	t.Parallel()

	src := &cursorPixelReader{RGBA: image.NewRGBA(image.Rect(10, 20, 12, 21))}
	src.SetRGBA(11, 20, color.RGBA{R: 128, A: 128})
	shape := &CustomCursorShape{images: []image.Image{src}, baseSize: src.Bounds().Size()}

	for _, scale := range []int{1, 2} {
		img, _ := shape.imageForScale(float64(scale))
		if got, want := img.NRGBAAt(scale, 0), (color.NRGBA{R: 255, A: 128}); got != want {
			t.Errorf("at %d×, pixel = %v; want %v", scale, got, want)
		}
	}

	if src.reads != 1 {
		t.Errorf("got %d bulk reads; want 1", src.reads)
	}
}

func TestCursorUniformFallback(t *testing.T) {
	t.Parallel()

	red := color.NRGBA{R: 255, A: 255}
	low := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	shape := NewCustomCursorShape([]image.Image{image.NewUniform(red), low}, low.Bounds().Size(), image.Point{}, func(img image.Image) image.Image { return img })

	for _, scale := range []int{2, 1, 3} {
		img, _ := shape.imageForScale(float64(scale))
		if got, want := img.Bounds().Size(), low.Bounds().Size().Mul(scale); got != want {
			t.Fatalf("at %d×, size = %v; want %v", scale, got, want)
		}

		want := red
		if scale == 1 {
			want = color.NRGBA{}
		}

		if got := img.NRGBAAt(16*scale-1, 8*scale-1); got != want {
			t.Errorf("at %d×, last pixel = %v; want %v", scale, got, want)
		}
	}
}

func TestCursorDownsamplingPreservesThinCrosshair(t *testing.T) {
	t.Parallel()

	for _, center := range []int{32, 33} {
		src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		for i := range 64 {
			src.Set(center, i, color.White)
			src.Set(i, center, color.White)
		}

		shape := &CustomCursorShape{images: []image.Image{src}, baseSize: image.Pt(32, 32), hotspot: image.Pt(16, 16)}

		img, _ := shape.imageForScale(1)
		if img.NRGBAAt(16, 8).A == 0 || img.NRGBAAt(8, 16).A == 0 {
			t.Errorf("downsampling lost a crosshair stroke at source center %d", center)
		}
	}
}

func TestCursorExceedsXcursorSizeAtHigherScale(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("Xcursor is only used on X11")
	}

	for _, size := range []image.Point{image.Pt(16384, 1), image.Pt(1, 16384)} {
		shape := &CustomCursorShape{images: []image.Image{image.White}, baseSize: size}
		for _, scale := range []float64{1, 2, 1} {
			img, _ := shape.imageForScale(scale)
			if scale == 2 {
				if img != nil {
					t.Errorf("at 2×, got an oversized cursor for %v", size)
				}

				continue
			}

			if img == nil || img.Bounds().Size() != size {
				t.Errorf("at 1×, expected cursor size %v", size)
			}
		}
	}
}

func TestCursorImageForScale(t *testing.T) {
	t.Parallel()

	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))

	tests := []struct {
		name        string
		baseSize    image.Point
		hotspot     image.Point
		scale       float64
		wantSize    image.Point
		wantHotspot image.Point
	}{
		{
			name:        "downsample",
			baseSize:    image.Pt(32, 32),
			hotspot:     image.Pt(4, 4),
			scale:       1,
			wantSize:    image.Pt(32, 32),
			wantHotspot: image.Pt(4, 4),
		},
		{
			name:        "original high resolution",
			baseSize:    image.Pt(32, 32),
			hotspot:     image.Pt(4, 4),
			scale:       2,
			wantSize:    image.Pt(64, 64),
			wantHotspot: image.Pt(8, 8),
		},
		{
			name:        "upsample largest available image",
			baseSize:    image.Pt(32, 32),
			hotspot:     image.Pt(4, 4),
			scale:       3,
			wantSize:    image.Pt(96, 96),
			wantHotspot: image.Pt(12, 12),
		},
		{
			name:        "fractional scale",
			baseSize:    image.Pt(17, 12),
			hotspot:     image.Pt(3, 4),
			scale:       1.5,
			wantSize:    image.Pt(26, 18),
			wantHotspot: image.Pt(5, 6),
		},
		{
			name:        "clamp hotspot",
			baseSize:    image.Pt(16, 16),
			hotspot:     image.Pt(15, 15),
			scale:       0.5,
			wantSize:    image.Pt(8, 8),
			wantHotspot: image.Pt(7, 7),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shape := &CustomCursorShape{images: []image.Image{src}, baseSize: tt.baseSize, hotspot: tt.hotspot}

			got, hotspot := shape.imageForScale(tt.scale)
			if got.Bounds().Size() != tt.wantSize {
				t.Errorf("scaled size = %v; want %v", got.Bounds().Size(), tt.wantSize)
			}

			if hotspot != tt.wantHotspot {
				t.Errorf("scaled hotspot = %v; want %v", hotspot, tt.wantHotspot)
			}
		})
	}
}
