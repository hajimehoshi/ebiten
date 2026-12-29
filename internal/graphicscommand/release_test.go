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
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicscommand"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
)

// The storage grown by one heavy frame must not be kept for the rest of the run.
func TestGeometryStorageIsReleasedAfterABurst(t *testing.T) {
	graphicscommand.SetVsyncEnabled(true)
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	heavy := newDrawer(t, &manager, 60000)
	light := newDrawer(t, &manager, 3)
	frame := func(draw func(), n int) {
		for range n {
			draw()
		}
		if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			t.Fatal(err)
		}
	}
	frame(heavy, 20)
	vertices, indices := manager.RetainedGeometryForTesting()
	for range 120 {
		frame(light, 1)
	}
	afterVertices, afterIndices := manager.RetainedGeometryForTesting()
	t.Logf("retained vertex words: %d after the burst, %d after 120 light frames", vertices, afterVertices)
	t.Logf("retained index words: %d after the burst, %d after 120 light frames", indices, afterIndices)
	if afterVertices > vertices/16 {
		t.Errorf("retained vertex words = %d, want at most %d", afterVertices, vertices/16)
	}
	if afterIndices > indices/16 {
		t.Errorf("retained index words = %d, want at most %d", afterIndices, indices/16)
	}
}

// Storage that is used every few frames must be kept, however it moves between
// the queues. Starting with a heavy frame makes the vertex buffer move back and
// forth between two of them.
func TestGeometryStorageUsedPeriodicallyIsKept(t *testing.T) {
	graphicscommand.SetVsyncEnabled(true)
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	heavy := newDrawer(t, &manager, 60000)
	light := newDrawer(t, &manager, 3)
	var want int
	for i := 1; i <= 256; i++ {
		if i%8 == 1 {
			for range 4 {
				heavy()
			}
		} else {
			light()
		}
		if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			t.Fatal(err)
		}
		vertices, _ := manager.RetainedGeometryForTesting()
		if i == 1 {
			want = vertices
		}
		if vertices < want {
			t.Fatalf("frame %d: retained vertex words = %d, want at least %d", i, vertices, want)
		}
	}
}

// A heavy frame every few frames must not reallocate the storage each time.
func BenchmarkPeriodicHeavyFrame(b *testing.B) {
	graphicscommand.SetVsyncEnabled(true)
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	heavy := newDrawer(b, &manager, 60000)
	light := newDrawer(b, &manager, 3)
	b.ReportAllocs()
	var i int
	for b.Loop() {
		i++
		if i%8 == 1 {
			for range 4 {
				heavy()
			}
		} else {
			light()
		}
		if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			b.Fatal(err)
		}
	}
}
