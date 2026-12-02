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

package remote_test

import (
	"image"
	"runtime"
	"testing"
	"weak"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/remote"
	"github.com/hajimehoshi/ebiten/v2/internal/vmprotocol"
)

type pixelsRecordingHost struct {
	remote.Host

	pixelArrays []weak.Pointer[byte]
}

func (h *pixelsRecordingHost) SendGraphicsCommands(cmds []vmprotocol.GraphicsCommand) error {
	for _, c := range cmds {
		if c.Kind == vmprotocol.GraphicsCommandKindWritePixels {
			h.pixelArrays = append(h.pixelArrays, weak.Make(&c.Pixels[0][0]))
		}
	}
	return nil
}

func TestFlushReleasesPeakPixelsBuffer(t *testing.T) {
	host := &pixelsRecordingHost{}
	g := remote.NewGraphics()
	g.SetHost(host)
	img, err := g.NewImage(1024, 1024)
	if err != nil {
		t.Fatal(err)
	}

	writePixelsAndFlush := func(size int) {
		t.Helper()
		if err := img.WritePixels([]graphicsdriver.PixelsArgs{
			{
				Pixels: make([]byte, 4*size*size),
				Region: image.Rect(0, 0, size, size),
			},
		}); err != nil {
			t.Fatal(err)
		}
		if err := g.Flush(); err != nil {
			t.Fatal(err)
		}
	}

	writePixelsAndFlush(1024)
	for range 200 {
		writePixelsAndFlush(16)
	}

	runtime.GC()
	if host.pixelArrays[0].Value() != nil {
		t.Error("the peak pixels buffer is still reachable")
	}
	runtime.KeepAlive(g)

	steadyArrays := map[weak.Pointer[byte]]struct{}{}
	for _, p := range host.pixelArrays[1:] {
		steadyArrays[p] = struct{}{}
	}
	if got, want := len(steadyArrays), 2; got > want {
		t.Errorf("steady uploads used %d pixels buffers, want at most %d (the peak buffer until its release, then one smaller buffer)", got, want)
	}
}
