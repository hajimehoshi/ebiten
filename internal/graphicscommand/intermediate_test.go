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
	"github.com/hajimehoshi/ebiten/v2/internal/thread"
)

// Intermediate flushes are asynchronous, so the storage in use would depend on
// how far the render thread had got. The no-op thread runs them in place. It is
// installed after newDrawer, which needs the real one.
func frameWithReadbacks(tb testing.TB, manager *graphicscommand.CommandQueueManagerForTesting, driver *drawDriver, draw func()) {
	for range 16 {
		draw()
		if err := manager.FlushForTesting(driver, graphicsdriver.FlushModeIntermediate); err != nil {
			tb.Fatal(err)
		}
	}
	if err := manager.FlushForTesting(driver, graphicsdriver.FlushModePresent); err != nil {
		tb.Fatal(err)
	}
}

// A frame that flushes part-way through, as ReadPixels does, must not hold a
// separate copy of the geometry storage for every flush.
func TestIntermediateFlushesShareGeometryStorage(t *testing.T) {
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	const vertexCount = 30000
	draw := newDrawer(t, &manager, vertexCount)
	defer graphicscommand.SetRenderThreadForTesting(thread.NewNoopThread())()
	for range 4 {
		frameWithReadbacks(t, &manager, &driver, draw)
	}
	_, indices := manager.RetainedGeometryForTesting()
	if limit := 4 * vertexCount; indices > limit {
		t.Errorf("retained index words = %d, want at most %d", indices, limit)
	}
}

func BenchmarkFrameWithReadbacks(b *testing.B) {
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	draw := newDrawer(b, &manager, 30000)
	defer graphicscommand.SetRenderThreadForTesting(thread.NewNoopThread())()
	b.ReportAllocs()
	for b.Loop() {
		frameWithReadbacks(b, &manager, &driver, draw)
	}
	vertices, indices := manager.RetainedGeometryForTesting()
	b.ReportMetric(float64(4*(vertices+indices)), "retained-B")
}
