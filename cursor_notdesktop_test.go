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

//go:build android || ios || js || nintendosdk || playstation5

package ebiten_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

type boundsOnlyCursorImage struct {
	image.Image
}

func (boundsOnlyCursorImage) At(x, y int) color.Color {
	panic("unexpected cursor pixel read")
}

func TestNewCustomCursorShapeSkipsPixelsOnNonDesktop(t *testing.T) {
	img := boundsOnlyCursorImage{image.NewNRGBA(image.Rect(0, 0, 16, 16))}
	ebiten.NewCustomCursorShape([]image.Image{img}, 16, 16, 0, 0)
}
