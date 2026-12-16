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

package packing

import "testing"

func TestAllocWithMaxGrowth(t *testing.T) {
	p := NewPage(64, 64, 256, 0)
	first := p.Alloc(64, 64)
	if p.AllocWithMaxGrowth(32, 32, 4095) != nil {
		t.Fatal("growth exceeded limit")
	}
	if w, h := p.Size(); w != 64 || h != 64 {
		t.Fatalf("rejected growth changed size: %dx%d", w, h)
	}
	second := p.AllocWithMaxGrowth(32, 32, 4096)
	if second == nil {
		t.Fatal("growth within limit failed")
	}
	if w, h := p.Size(); w*h != 8192 {
		t.Fatalf("unexpected size: %dx%d", w, h)
	}
	p.Free(first)
	p.Free(second)
	if !p.IsEmpty() {
		t.Fatal("page not empty")
	}
}

func TestAllocWithMaxGrowthRollback(t *testing.T) {
	p := NewPage(4, 4, 16, 0)
	a := p.Alloc(4, 4)
	// Failed extensions must leave the original tree intact.
	if p.AllocWithMaxGrowth(8, 8, 48) != nil {
		t.Fatal("allocation exceeded growth limit")
	}
	if p.AllocWithMaxGrowth(8, 8, 112) == nil {
		t.Fatal("allocation after rollback failed")
	}
	p.Free(a)
	if p.AllocWithMaxGrowth(4, 4, 0) == nil {
		t.Fatal("original region lost after rollback")
	}
}

// syntheticPages models atlas placement for a fixed sequence with a 64x64
// minimum page and no padding. copied counts logical pixels in old pages.
func syntheticPages(memoryAware bool) (area, copied, pages int) {
	return syntheticPageSequence(memoryAware, [][2]int{{64, 64}, {32, 32}, {32, 32}, {32, 32}, {32, 32}, {64, 64}})
}

func syntheticPageSequence(memoryAware bool, sizes [][2]int) (area, copied, pages int) {
	var ps []*Page
	for _, size := range sizes {
		placed := false
		limits := []int64{-1}
		if memoryAware {
			limits = []int64{0, 64*64 - 1}
		}
		for _, limit := range limits {
			for _, p := range ps {
				w, h := p.Size()
				if p.AllocWithMaxGrowth(size[0], size[1], limit) != nil {
					nw, nh := p.Size()
					if nw != w || nh != h {
						copied += w * h
					}
					placed = true
					break
				}
			}
			if placed {
				break
			}
		}
		if !placed {
			p := NewPage(64, 64, 256, 0)
			if p.Alloc(size[0], size[1]) == nil {
				panic("allocation failed")
			}
			ps = append(ps, p)
		}
	}
	for _, p := range ps {
		w, h := p.Size()
		area += w * h
	}
	return area, copied, len(ps)
}

func TestSyntheticPageGrowth(t *testing.T) {
	for _, c := range []struct {
		aware               bool
		area, copied, pages int
	}{{false, 16384, 12288, 1}, {true, 12288, 0, 3}} {
		area, copied, pages := syntheticPages(c.aware)
		if area != c.area || copied != c.copied || pages != c.pages {
			t.Errorf("aware=%v: area=%d copied=%d pages=%d", c.aware, area, copied, pages)
		}
	}
}

func BenchmarkSyntheticPageGrowth(b *testing.B) {
	for _, c := range []struct {
		name  string
		aware bool
	}{{"first-fit", false}, {"bounded-growth", true}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				syntheticPages(c.aware)
			}
		})
	}
}

// Full-size images stress the extra scans and page count of bounded growth.
func BenchmarkSyntheticFullPages(b *testing.B) {
	sizes := make([][2]int, 64)
	for i := range sizes {
		sizes[i] = [2]int{64, 64}
	}
	for _, c := range []struct {
		name  string
		aware bool
	}{{"first-fit", false}, {"bounded-growth", true}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				syntheticPageSequence(c.aware, sizes)
			}
		})
	}
}
