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

package atlas

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicscommand"
	"github.com/hajimehoshi/ebiten/v2/internal/packing"
)

func testBackend(t *testing.T, w, h int, typ backendType) *backend {
	t.Helper()
	b := &backend{width: w, height: h, typ: typ, page: packing.NewPage(w, h, 2048, 0), backendImage: graphicscommand.NewImage(w, h, false, "")}
	t.Cleanup(func() { b.backendImage.Dispose() })
	return b
}

func TestFindBackendPrefersExistingSpace(t *testing.T) {
	for _, aware := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "memory-aware"}[aware], func(t *testing.T) {
			first := testBackend(t, 256, 256, backendTypeSource)
			if first.page.Alloc(256, 256) == nil {
				t.Fatal("fill first page")
			}
			second := testBackend(t, 1024, 1024, backendTypeSource)
			if second.page.Alloc(511, 511) == nil {
				t.Fatal("populate second page")
			}
			// First can grow within the budget, but second has room without growth.
			got, n := findBackend([]*backend{first, second}, backendTypeSource, 511, 511, 1024*1024, aware)
			if n == nil {
				t.Fatal("allocation failed")
			}
			want := first
			if aware {
				want = second
			}
			if got != want {
				t.Fatalf("got backend %p, want %p", got, want)
			}
			w, h := first.page.Size()
			if aware && (w != 256 || h != 256) {
				t.Fatalf("first page grew to %dx%d", w, h)
			}
			if !aware && w == 256 && h == 256 {
				t.Fatal("default did not grow first page")
			}
		})
	}
}

func TestFindBackendGrowthLimitAndEligibility(t *testing.T) {
	b := testBackend(t, 256, 256, backendTypeDestination)
	if b.page.Alloc(256, 256) == nil {
		t.Fatal("fill page")
	}
	if got, _ := findBackend([]*backend{b}, backendTypeDestination, 256, 256, 256*256, true); got != nil {
		t.Fatal("grew on an area tie")
	}
	if w, h := b.page.Size(); w != 256 || h != 256 {
		t.Fatalf("rejected growth changed page: %dx%d", w, h)
	}
	b.sourceInThisFrame = true
	if got, _ := findBackend([]*backend{b}, backendTypeDestination, 256, 256, 256*256+1, true); got != nil {
		t.Fatal("used an ineligible source backend")
	}
	b.sourceInThisFrame = false
	if got, _ := findBackend([]*backend{b}, backendTypeSource, 256, 256, 256*256+1, true); got != nil {
		t.Fatal("used backend of a different type")
	}
	if got, _ := findBackend([]*backend{b}, backendTypeDestination, 256, 256, 256*256+1, true); got != b {
		t.Fatal("failed to grow within budget")
	}
}
