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

func TestMergedDrawsShareUniforms(t *testing.T) {
	var manager graphicscommand.CommandQueueManagerForTesting
	var driver drawDriver
	draw := newDrawer(t, &manager, 3)
	draw()
	one := manager.PendingUniformsForTesting()
	for range 999 {
		draw()
	}
	// The buffer may hold less than one block after growing, as blocks handed
	// out earlier stay in the old storage.
	if got := manager.PendingUniformsForTesting(); got > one {
		t.Errorf("uniform words after 1000 merged draws = %d, want at most %d", got, one)
	}
	if err := manager.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
		t.Fatal(err)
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
