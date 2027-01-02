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

package ui_test

import (
	"image"
	"image/color"
	"image/draw"
	"runtime"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/ui"
)

func TestCursorImageSelection(t *testing.T) {
	t.Parallel()

	sizes := []image.Point{
		image.Pt(64, 64),
		image.Pt(16, 16),
		image.Pt(32, 32),
		image.Pt(48, 48),
		image.Pt(48, 24),
		image.Pt(24, 48),
	}
	colors := map[color.NRGBA]image.Point{}
	var images []image.Image
	for i, size := range sizes {
		clr := color.NRGBA{R: uint8(i + 1), A: 0xff}
		colors[clr] = size
		img := image.NewNRGBA(image.Rectangle{Max: size})
		draw.Draw(img, img.Bounds(), image.NewUniform(clr), image.Point{}, draw.Src)
		images = append(images, img)
	}

	tests := []struct {
		name   string
		target image.Point
		want   image.Point
	}{
		{
			name:   "exact",
			target: image.Pt(32, 32),
			want:   image.Pt(32, 32),
		},
		{
			name:   "cover both dimensions",
			target: image.Pt(40, 40),
			want:   image.Pt(48, 48),
		},
		{
			name:   "wide",
			target: image.Pt(40, 24),
			want:   image.Pt(48, 24),
		},
		{
			name:   "tall",
			target: image.Pt(24, 40),
			want:   image.Pt(24, 48),
		},
		{
			name:   "larger than any image",
			target: image.Pt(65, 65),
			want:   image.Pt(64, 64),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img, _ := ui.NewCustomCursorShape(images, tt.target, image.Point{}).ImageForScaleForTest(1)
			if got := colors[img.NRGBAAt(0, 0)]; got != tt.want {
				t.Errorf("source size for %v = %v; want %v", tt.target, got, tt.want)
			}
		})
	}
}

func TestCustomCursorWindowScaleChange(t *testing.T) {
	t.Parallel()

	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	u := ui.NewCustomCursorUpdater(ui.NewCustomCursorShape([]image.Image{src}, image.Pt(16, 16), image.Pt(4, 4)))

	img, hotspot, ok := u.Update(1)
	if !ok {
		t.Fatal("the first update did not request a native cursor")
	}
	if got, want := img.Bounds().Size(), image.Pt(16, 16); got != want {
		t.Errorf("size at 1× = %v; want %v", got, want)
	}
	if want := image.Pt(4, 4); hotspot != want {
		t.Errorf("hotspot at 1× = %v; want %v", hotspot, want)
	}

	u.SetWindowContentScale(1.5)

	img, hotspot, ok = u.Update(1)
	if !ok {
		t.Fatal("the window scale change did not request a native cursor")
	}
	if got, want := img.Bounds().Size(), image.Pt(24, 24); got != want {
		t.Errorf("size at 1.5× = %v; want %v", got, want)
	}
	if want := image.Pt(6, 6); hotspot != want {
		t.Errorf("hotspot at 1.5× = %v; want %v", hotspot, want)
	}

	if _, _, ok := u.Update(1); ok {
		t.Error("an unchanged shape and scale requested a native cursor")
	}
}

func TestCursorReselectsOriginalImageOnScaleChange(t *testing.T) {
	t.Parallel()

	red := color.NRGBA{R: 0xff, A: 0xff}
	blue := color.NRGBA{B: 0xff, A: 0xff}
	low := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	low.SetNRGBA(0, 0, red)
	high := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	high.SetNRGBA(0, 0, blue)
	shape := ui.NewCustomCursorShape([]image.Image{high, low}, image.Pt(32, 32), image.Pt(4, 4))

	for _, tt := range []struct {
		scale float64
		want  color.NRGBA
	}{
		{
			scale: 1,
			want:  red,
		},
		{
			scale: 2,
			want:  blue,
		},
		{
			scale: 1,
			want:  red,
		},
	} {
		img, _ := shape.ImageForScaleForTest(tt.scale)
		if got := img.NRGBAAt(0, 0); got != tt.want {
			t.Errorf("at %v×, first pixel = %v; want %v", tt.scale, got, tt.want)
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

	src := &cursorPixelReader{RGBA: image.NewRGBA(image.Rect(0, 0, 2, 1))}
	src.SetRGBA(1, 0, color.RGBA{R: 128, A: 128})
	shape := ui.NewCustomCursorShape([]image.Image{src}, src.Bounds().Size(), image.Point{})

	for _, scale := range []int{1, 2} {
		img, _ := shape.ImageForScaleForTest(float64(scale))
		if got, want := img.NRGBAAt(2*scale-1, 0), (color.NRGBA{R: 0xff, A: 128}); got != want {
			t.Errorf("at %d×, pixel = %v; want %v", scale, got, want)
		}
	}

	if src.reads != 1 {
		t.Errorf("got %d bulk reads; want 1", src.reads)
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

		img, _ := ui.NewCustomCursorShape([]image.Image{src}, image.Pt(32, 32), image.Pt(16, 16)).ImageForScaleForTest(1)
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

	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	for _, size := range []image.Point{image.Pt(16384, 1), image.Pt(1, 16384)} {
		shape := ui.NewCustomCursorShape([]image.Image{src}, size, image.Point{})
		if img, _ := shape.ImageForScaleForTest(1); img == nil {
			t.Errorf("at 1×, got no cursor for %v", size)
		}
		if img, _ := shape.ImageForScaleForTest(2); img != nil {
			t.Errorf("at 2×, got an oversized cursor for %v", size)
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
			shape := ui.NewCustomCursorShape([]image.Image{src}, tt.baseSize, tt.hotspot)

			got, hotspot := shape.ImageForScaleForTest(tt.scale)
			if got.Bounds().Size() != tt.wantSize {
				t.Errorf("scaled size = %v; want %v", got.Bounds().Size(), tt.wantSize)
			}

			if hotspot != tt.wantHotspot {
				t.Errorf("scaled hotspot = %v; want %v", hotspot, tt.wantHotspot)
			}
		})
	}
}
