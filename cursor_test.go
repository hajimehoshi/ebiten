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

package ebiten_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestNewCustomCursorShapeAcceptsLargerImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))

	shape := ebiten.NewCustomCursorShape([]image.Image{img}, 32, 32, 4, 4)
	if shape == nil {
		t.Fatal("NewCustomCursorShape returned nil")
	}
}

func TestNewCustomCursorShapeAcceptsUniform(t *testing.T) {
	if ebiten.NewCustomCursorShape([]image.Image{image.NewUniform(color.White)}, 16, 16, 0, 0) == nil {
		t.Fatal("NewCustomCursorShape returned nil")
	}
}

func TestNewCustomCursorShapeUsesBaseRectangleForHotspot(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	if ebiten.NewCustomCursorShape([]image.Image{img}, 32, 16, 31, 15) == nil {
		t.Fatal("NewCustomCursorShape returned nil")
	}
}

func TestNewCustomCursorShapePanics(t *testing.T) {
	validImage := image.NewNRGBA(image.Rect(0, 0, 16, 16))

	tests := []struct {
		name       string
		images     []image.Image
		baseWidth  int
		baseHeight int
		hotspotX   int
		hotspotY   int
	}{
		{name: "empty images", images: nil, baseWidth: 16, baseHeight: 16},
		{name: "nil image", images: []image.Image{validImage, nil}, baseWidth: 16, baseHeight: 16},
		{name: "empty image", images: []image.Image{image.NewNRGBA(image.Rectangle{})}, baseWidth: 16, baseHeight: 16},
		{name: "zero base width", images: []image.Image{validImage}, baseWidth: 0, baseHeight: 16},
		{name: "negative base height", images: []image.Image{validImage}, baseWidth: 16, baseHeight: -1},
		{name: "hotspot outside", images: []image.Image{validImage}, baseWidth: 16, baseHeight: 16, hotspotX: 16},
		{name: "hotspot below base", images: []image.Image{validImage}, baseWidth: 16, baseHeight: 8, hotspotY: 8},
		{name: "negative hotspot", images: []image.Image{validImage}, baseWidth: 16, baseHeight: 16, hotspotX: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("NewCustomCursorShape did not panic")
				}
			}()

			ebiten.NewCustomCursorShape(tt.images, tt.baseWidth, tt.baseHeight, tt.hotspotX, tt.hotspotY)
		})
	}
}
