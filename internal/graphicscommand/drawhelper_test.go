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

package graphicscommand_test

import (
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphics"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicscommand"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/ui"
)

// drawDriver accepts draws and does nothing with them.
type drawDriver struct{ frameDriver }

func (*drawDriver) SetVertices([]float32, []uint32) error { return nil }

func (*drawDriver) DrawTriangles(graphicsdriver.ImageID, [graphics.ShaderSrcImageCount]graphicsdriver.ImageID, graphicsdriver.ShaderID, []graphicsdriver.DstRegion, int, graphicsdriver.Blend, []uint32) error {
	return nil
}

// newDrawer returns a function that records one draw of the given number of
// vertices with the manager.
func newDrawer(tb testing.TB, manager *graphicscommand.CommandQueueManagerForTesting, vertexCount int) func() {
	// With vsync on, a presenting flush completes before it returns.
	graphicscommand.SetVsyncEnabled(true)
	dst := graphicscommand.NewImage(16, 16, false, "")
	src := graphicscommand.NewImage(16, 16, false, "")
	tb.Cleanup(func() {
		dst.Dispose()
		src.Dispose()
	})
	if err := graphicscommand.FlushCommands(ui.Get().GraphicsDriverForTesting(), graphicsdriver.FlushModeIntermediate); err != nil {
		tb.Fatal(err)
	}
	vertices := make([]float32, vertexCount*graphics.VertexFloatCount)
	indices := make([]uint32, vertexCount)
	for i := range indices {
		indices[i] = uint32(i)
	}
	return func() {
		graphicscommand.EnqueueDrawTrianglesForTesting(manager, dst, [graphics.ShaderSrcImageCount]*graphicscommand.Image{src}, vertices, indices, graphicsdriver.BlendSourceOver, image.Rect(0, 0, 16, 16), [graphics.ShaderSrcImageCount]image.Rectangle{image.Rect(0, 0, 16, 16)}, nearestFilterShader, nil)
	}
}
