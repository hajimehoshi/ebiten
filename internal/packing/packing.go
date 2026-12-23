// Copyright 2018 The Ebiten Authors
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

// Package packing offers a packing algorithm in 2D space.
package packing

import (
	"errors"
	"fmt"
	"image"
)

type Page struct {
	root     *Node
	width    int
	height   int
	maxSize  int
	overhang int
}

func isPositivePowerOf2(x int) bool {
	if x <= 0 {
		return false
	}
	return x&(x-1) == 0
}

// NewPage returns a new Page.
//
// A node can stick out of the page by overhang pixels at the right and the bottom edges.
func NewPage(initWidth, initHeight int, maxSize int, overhang int) *Page {
	if !isPositivePowerOf2(initWidth) {
		panic(fmt.Sprintf("packing: initWidth must be a positive power of 2 but %d", initWidth))
	}
	if !isPositivePowerOf2(initHeight) {
		panic(fmt.Sprintf("packing: initHeight must be a positive power of 2 but %d", initHeight))
	}
	if !isPositivePowerOf2(maxSize) {
		panic(fmt.Sprintf("packing: maxSize must be a positive power of 2 but %d", maxSize))
	}
	if overhang < 0 {
		panic(fmt.Sprintf("packing: overhang must not be negative but %d", overhang))
	}
	return &Page{
		width:    initWidth,
		height:   initHeight,
		maxSize:  maxSize,
		overhang: overhang,
	}
}

// allocatableSize returns the size of the region where nodes can be allocated.
func (p *Page) allocatableSize() (int, int) {
	return p.width + p.overhang, p.height + p.overhang
}

func (p *Page) IsEmpty() bool {
	if p.root == nil {
		return true
	}
	return !p.root.used && p.root.child0 == nil && p.root.child1 == nil
}

type Node struct {
	region image.Rectangle
	used   bool

	// maxFree bounds the sizes of the unused leaves in the subtree rooted at this node.
	maxFree freeSize

	parent *Node
	child0 *Node
	child1 *Node
}

// freeSize is the largest width, the largest height, and the largest shorter side of a set of unused leaves.
// Each value can come from a different leaf.
type freeSize struct {
	width     int
	height    int
	shortSide int
}

func freeSizeOf(region image.Rectangle) freeSize {
	return freeSize{
		width:     region.Dx(),
		height:    region.Dy(),
		shortSide: min(region.Dx(), region.Dy()),
	}
}

func (f freeSize) union(other freeSize) freeSize {
	return freeSize{
		width:     max(f.width, other.width),
		height:    max(f.height, other.height),
		shortSide: max(f.shortSide, other.shortSide),
	}
}

// mightContain reports whether one of the leaves might contain the given size.
// A false result means that none of them can.
func (f freeSize) mightContain(width, height int) bool {
	return f.width >= width && f.height >= height && f.shortSide >= min(width, height)
}

func newFreeLeaf(region image.Rectangle, parent *Node) *Node {
	return &Node{
		region:  region,
		maxFree: freeSizeOf(region),
		parent:  parent,
	}
}

// updateMaxFree updates n.maxFree from n's children, or from n itself if n is a leaf.
func (n *Node) updateMaxFree() {
	switch {
	case n.child0 != nil && n.child1 != nil:
		n.maxFree = n.child0.maxFree.union(n.child1.maxFree)
	case n.used:
		n.maxFree = freeSize{}
	default:
		n.maxFree = freeSizeOf(n.region)
	}
}

// updateMaxFreeToRoot updates maxFree of n and its ancestors.
func (n *Node) updateMaxFreeToRoot() {
	for ; n != nil; n = n.parent {
		n.updateMaxFree()
	}
}

// updateMaxFreeInSubtree updates maxFree of all the nodes in the subtree rooted at n.
func (n *Node) updateMaxFreeInSubtree() {
	if n.child0 != nil {
		n.child0.updateMaxFreeInSubtree()
	}
	if n.child1 != nil {
		n.child1.updateMaxFreeInSubtree()
	}
	n.updateMaxFree()
}

func (n *Node) canFree() bool {
	if n.used {
		return false
	}
	if n.child0 == nil && n.child1 == nil {
		return true
	}
	return n.child0.canFree() && n.child1.canFree()
}

func (n *Node) Region() image.Rectangle {
	return n.region
}

// square returns a float value indicating how much the given rectangle is close to a square.
// If the given rectangle is square, this returns 1 (maximum value).
// Otherwise, this returns a value in [0, 1).
func square(width, height int) float64 {
	if width == 0 && height == 0 {
		return 0
	}
	if width <= height {
		return float64(width) / float64(height)
	}
	return float64(height) / float64(width)
}

func alloc(n *Node, width, height int) *Node {
	if n.region.Dx() < width || n.region.Dy() < height {
		return nil
	}
	if n.used {
		return nil
	}
	// No unused leaf in this subtree can contain the requested size.
	if !n.maxFree.mightContain(width, height) {
		return nil
	}
	if n.child0 == nil && n.child1 == nil {
		if n.region.Dx() == width && n.region.Dy() == height {
			n.used = true
			n.updateMaxFree()
			return n
		}
		if square(n.region.Dx()-width, n.region.Dy()) >= square(n.region.Dx(), n.region.Dy()-height) {
			// Split vertically
			n.child0 = newFreeLeaf(image.Rect(n.region.Min.X, n.region.Min.Y, n.region.Min.X+width, n.region.Max.Y), n)
			n.child1 = newFreeLeaf(image.Rect(n.region.Min.X+width, n.region.Min.Y, n.region.Max.X, n.region.Max.Y), n)
		} else {
			// Split horizontally
			n.child0 = newFreeLeaf(image.Rect(n.region.Min.X, n.region.Min.Y, n.region.Max.X, n.region.Min.Y+height), n)
			n.child1 = newFreeLeaf(image.Rect(n.region.Min.X, n.region.Min.Y+height, n.region.Max.X, n.region.Max.Y), n)
		}
		// Note: it now MUST fit, due to above preconditions (repeated here).
		if n.child0.region.Dx() < width || n.child0.region.Dy() < height {
			panic(fmt.Sprintf("packing: the newly created child node (%d, %d) unexpectedly does not contain the requested size (%d, %d)", n.child0.region.Dx(), n.child0.region.Dy(), width, height))
		}
		// Thus, alloc can't return nil, but it may do another split along the other dimension
		// to get a node with the exact size (width, height).
		node := alloc(n.child0, width, height)
		if node == nil {
			panic(fmt.Sprintf("packing: could not allocate the requested size (%d, %d) in the newly created child node (%d, %d)", width, height, n.child0.region.Dx(), n.child0.region.Dy()))
		}
		n.updateMaxFree()
		return node
	}
	if n.child0 == nil || n.child1 == nil {
		panic("packing: both children must not be nil at alloc")
	}
	if node := alloc(n.child0, width, height); node != nil {
		n.updateMaxFree()
		return node
	}
	if node := alloc(n.child1, width, height); node != nil {
		n.updateMaxFree()
		return node
	}
	return nil
}

func (p *Page) Size() (int, int) {
	return p.width, p.height
}

func (p *Page) Alloc(width, height int) *Node {
	return p.AllocWithMaxGrowth(width, height, -1)
}

// AllocWithMaxGrowth limits the increase in page area; a negative limit allows unlimited growth.
func (p *Page) AllocWithMaxGrowth(width, height int, maxGrowth int64) *Node {
	if width <= 0 || height <= 0 {
		panic("packing: width and height must be > 0")
	}

	if p.root == nil {
		w, h := p.allocatableSize()
		p.root = newFreeLeaf(image.Rect(0, 0, w, h), nil)
	}
	return p.extendAndAlloc(width, height, maxGrowth)
}

func (p *Page) Free(node *Node) {
	if node.child0 != nil || node.child1 != nil {
		panic("packing: cannot free the node including children")
	}
	node.used = false
	if node.parent == nil {
		node.updateMaxFree()
		return
	}
	if node.parent.child0 == nil || node.parent.child1 == nil {
		panic("packing: both children must not be nil at Free: double free happened?")
	}
	if node.parent.child0.canFree() && node.parent.child1.canFree() {
		node.parent.child0 = nil
		node.parent.child1 = nil
		p.Free(node.parent)
		return
	}
	node.updateMaxFreeToRoot()
}

var (
	skipAll      = errors.New("skip all")
	skipChildren = errors.New("skip children")
)

func walk(n *Node, f func(n *Node) error) error {
	if err := f(n); err != nil {
		if errors.Is(err, skipChildren) {
			return nil
		}
		return err
	}
	if n.child0 != nil {
		if err := walk(n.child0, f); err != nil {
			return err
		}
	}
	if n.child1 != nil {
		if err := walk(n.child1, f); err != nil {
			return err
		}
	}
	return nil
}

func (p *Page) extendAndAlloc(width, height int, maxGrowth int64) *Node {
	if n := alloc(p.root, width, height); n != nil {
		return n
	}

	if p.width >= p.maxSize && p.height >= p.maxSize {
		return nil
	}

	// (1, 0), (0, 1), (2, 0), (1, 1), (0, 2), (3, 0), (2, 1), (1, 2), (0, 3), ...
	for i := 1; ; i++ {
		for j := 0; j <= i; j++ {
			newWidth := p.width
			for range i - j {
				newWidth *= 2
			}
			newHeight := p.height
			for range j {
				newHeight *= 2
			}

			if newWidth > p.maxSize || newHeight > p.maxSize {
				if newWidth > p.maxSize && newHeight > p.maxSize {
					panic(fmt.Sprintf("packing: too big extension: allocating size: (%d, %d), current size: (%d, %d), new size: (%d, %d), (i, j): (%d, %d), max size: %d", width, height, p.width, p.height, newWidth, newHeight, i, j, p.maxSize))
				}
				continue
			}

			if maxGrowth >= 0 && int64(newWidth)*int64(newHeight)-int64(p.width)*int64(p.height) > maxGrowth {
				return nil
			}

			rollback := p.extend(newWidth, newHeight)
			if n := alloc(p.root, width, height); n != nil {
				return n
			}
			rollback()

			// If the allocation failed even with a maximized page, give up the allocation.
			if newWidth >= p.maxSize && newHeight >= p.maxSize {
				return nil
			}
		}
	}
}

func (p *Page) extend(newWidth int, newHeight int) func() {
	allocatableWidth, allocatableHeight := p.allocatableSize()
	newAllocatableWidth, newAllocatableHeight := newWidth+p.overhang, newHeight+p.overhang

	var edgeNodes []*Node
	var edgeAllocated bool
	if p.root != nil {
		_ = walk(p.root, func(n *Node) error {
			if n.region.Max.X < allocatableWidth && n.region.Max.Y < allocatableHeight {
				return nil
			}
			if n.used {
				edgeAllocated = true
				return skipAll
			}
			edgeNodes = append(edgeNodes, n)
			return nil
		})
	}

	var rollback func()

	if edgeAllocated {
		// As there is at least one allocated on the edge.
		// Extend the page by simply adding a region.

		origRoot := p.root
		origRootCloned := *p.root

		// Extend the page in the vertical direction.
		if newHeight-p.height > 0 {
			upper := p.root
			lower := newFreeLeaf(image.Rect(0, allocatableHeight, allocatableWidth, newAllocatableHeight), nil)
			p.root = &Node{
				region: image.Rect(0, 0, allocatableWidth, newAllocatableHeight),
				child0: upper,
				child1: lower,
			}
			upper.parent = p.root
			lower.parent = p.root
			p.root.updateMaxFree()
		}

		// Extend the page in the horizontal direction.
		if newWidth-p.width > 0 {
			left := p.root
			right := newFreeLeaf(image.Rect(allocatableWidth, 0, newAllocatableWidth, newAllocatableHeight), nil)
			p.root = &Node{
				region: image.Rect(0, 0, newAllocatableWidth, newAllocatableHeight),
				child0: left,
				child1: right,
			}
			left.parent = p.root
			right.parent = p.root
			p.root.updateMaxFree()
		}

		origWidth, origHeight := p.width, p.height
		rollback = func() {
			p.width = origWidth
			p.height = origHeight
			// The node address must not be changed, so use the original root node's pointer (#2584).
			// As the root node might be modified, restore the content by the cloned content.
			p.root = origRoot
			*p.root = origRootCloned
		}
	} else {
		// Extend the page by extending edge nodes.

		origWidth, origHeight := p.width, p.height
		origMaxXs := map[*Node]int{}
		origMaxYs := map[*Node]int{}

		for _, n := range edgeNodes {
			if n.region.Max.X == allocatableWidth {
				origMaxXs[n] = n.region.Max.X
				n.region.Max.X = newAllocatableWidth
			}
			if n.region.Max.Y == allocatableHeight {
				origMaxYs[n] = n.region.Max.Y
				n.region.Max.Y = newAllocatableHeight
			}
		}
		if p.root != nil {
			p.root.updateMaxFreeInSubtree()
		}

		rollback = func() {
			p.width = origWidth
			p.height = origHeight
			for n, x := range origMaxXs {
				n.region.Max.X = x
			}
			for n, y := range origMaxYs {
				n.region.Max.Y = y
			}
			if p.root != nil {
				p.root.updateMaxFreeInSubtree()
			}
		}
	}

	p.width = newWidth
	p.height = newHeight

	return rollback
}

func (p *Page) AllocatedRegion() image.Rectangle {
	var r image.Rectangle
	if p.root == nil {
		return r
	}
	_ = walk(p.root, func(n *Node) error {
		if n.region.In(r) {
			return skipChildren
		}
		if n.used {
			r = r.Union(n.region)
			return skipChildren
		}
		return nil
	})
	// A node at the right or the bottom edge can stick out of the page.
	return r.Intersect(image.Rect(0, 0, p.width, p.height))
}
