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

package graphicscommand_test

import (
	"context"
	"fmt"
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphics"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicscommand"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/thread"
	"github.com/hajimehoshi/ebiten/v2/internal/ui"
)

func BenchmarkPrependPreservedUniforms(b *testing.B) {
	var uniforms [graphics.PreservedUniformDwordCount]uint32
	dst := graphicscommand.NewImage(16, 16, false, "")
	src := graphicscommand.NewImage(16, 16, false, "")
	dr := image.Rect(0, 0, 16, 16)
	sr := image.Rect(0, 0, 16, 16)
	for i := 0; i < b.N; i++ {
		graphicscommand.PrependPreservedUniforms(uniforms[:], nearestFilterShader, dst, [graphics.ShaderSrcImageCount]*graphicscommand.Image{src}, dr, [graphics.ShaderSrcImageCount]image.Rectangle{sr})
	}
}

func BenchmarkFlushThread(b *testing.B) {
	defer graphicscommand.SetVsyncEnabled(true)
	for _, name := range []string{"NoopThread", "OSThread"} {
		b.Run(name, func(b *testing.B) {
			var renderThread thread.Thread = thread.NewNoopThread()
			if name == "OSThread" {
				renderThread = thread.NewOSThread()
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() {
					defer close(done)
					renderThread.LoopAndStop(ctx.Done())
				}()
				defer func() { cancel(); <-done }()
			}
			defer graphicscommand.SetRenderThreadForTesting(renderThread)()
			for _, vsync := range []bool{false, true} {
				name := "Async"
				if vsync {
					name = "Sync"
				}
				b.Run(name, func(b *testing.B) {
					graphicscommand.SetVsyncEnabled(vsync)
					var manager graphicscommand.CommandQueueManagerForTesting
					var driver asyncFlushDriver
					// Warm the queue pool and apply the initial vsync state.
					for range 3 {
						if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
							b.Fatal(err)
						}
					}
					thread.Call(renderThread, func() {})
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					thread.Call(renderThread, func() {})
				})
			}
		})
	}
}

func BenchmarkReadPixelsAsync(b *testing.B) {
	for _, size := range []image.Point{{X: 16, Y: 16}, {X: 1080, Y: 1920}} {
		b.Run(fmt.Sprintf("%dx%d", size.X, size.Y), func(b *testing.B) {
			img := graphicscommand.NewImage(size.X, size.Y, false, "")
			defer img.Dispose()
			args := []graphicsdriver.PixelsArgs{{
				Pixels: make([]byte, 4*size.X*size.Y),
				Region: image.Rect(0, 0, size.X, size.Y),
			}}
			readPixelsAsyncAndWait(b, img, args)
			b.SetBytes(int64(len(args[0].Pixels)))
			for b.Loop() {
				readPixelsAsyncAndWait(b, img, args)
			}
		})
	}
}

func readPixelsAsyncAndWait(b *testing.B, img *graphicscommand.Image, args []graphicsdriver.PixelsArgs) {
	b.Helper()
	result := readPixelsAsync(img, args)
	for {
		if err := graphicscommand.FlushCommands(ui.Get().GraphicsDriverForTesting(), graphicsdriver.FlushModeEndFrame); err != nil {
			b.Fatal(err)
		}
		if done, err := result.Poll(); done {
			if err != nil {
				b.Fatal(err)
			}
			return
		}
	}
}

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

func BenchmarkMergedDraws(b *testing.B) {
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	draw := newDrawer(b, &manager, 3)
	b.ReportAllocs()
	for b.Loop() {
		// Drop the pooled queues, so that each frame starts with empty buffers.
		manager = graphicscommand.CommandQueueManagerForTesting{}
		for range 1000 {
			draw()
		}
		if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			b.Fatal(err)
		}
	}
}
