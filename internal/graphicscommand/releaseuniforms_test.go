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

func TestUniformStorageIsReleasedAfterABurst(t *testing.T) {
	var q graphicscommand.CommandQueueForTesting
	var driver frameDriver
	frame := func(words int) {
		q.AllocUniformsForTesting(words)
		if err := q.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			t.Fatal(err)
		}
	}
	frame(1 << 18)
	before := q.UniformCapacityForTesting()
	for range 20 {
		frame(64)
	}
	after := q.UniformCapacityForTesting()
	t.Logf("uniform words: %d after the burst, %d after 20 light frames", before, after)
	if after >= before/8 {
		t.Errorf("uniform capacity = %d, want less than %d", after, before/8)
	}
}

// A frame that makes the buffer grow is a busy one, even though only the words
// allocated since the growth are in the new storage.
func TestUniformStorageIsKeptWhenItGrows(t *testing.T) {
	var q graphicscommand.CommandQueueForTesting
	var driver frameDriver
	frame := func(allocations, words int) {
		for range allocations {
			q.AllocUniformsForTesting(words)
		}
		if err := q.FlushForTesting(&driver, graphicsdriver.FlushModePresent); err != nil {
			t.Fatal(err)
		}
	}
	frame(1, 1<<15)
	for range 15 {
		frame(1, 46)
	}
	// 713 blocks of 46 words overflow 32,768 words, leaving one block in the
	// new storage.
	frame(713, 46)
	if got, want := q.UniformCapacityForTesting(), 1<<16; got != want {
		t.Errorf("uniform capacity after growing = %d, want %d", got, want)
	}
}
