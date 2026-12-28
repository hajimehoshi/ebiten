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

// Package remote provides a graphicsdriver.Graphics implementation that forwards the command stream
// to a Host instead of rasterizing it.
//
// It is the graphics device of a virtualization guest: the guest runs unmodified against this driver,
// never touching a GPU. Recorded commands (vmprotocol.GraphicsCommand) are flushed to the Host, which
// renders them on real hardware and serves pixel read-back requests.
package remote

import (
	"fmt"
	"image"
	"slices"
	"sync"

	"github.com/hajimehoshi/ebiten/v2/internal/color"
	"github.com/hajimehoshi/ebiten/v2/internal/graphics"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
	"github.com/hajimehoshi/ebiten/v2/internal/vmprotocol"
)

var (
	_ graphicsdriver.Graphics = (*Graphics)(nil)
	_ graphicsdriver.Image    = (*Image)(nil)
	_ graphicsdriver.Shader   = (*Shader)(nil)
)

// Host receives a guest's recorded graphics output.
type Host interface {
	// SendGraphicsCommands forwards a flushed batch of graphics commands for the host to render.
	// cmds and the data it references are reused after the call returns and must not be retained.
	SendGraphicsCommands(cmds []vmprotocol.GraphicsCommand) error

	// ReadPixelsAsync starts a read-back of the image at the current command position.
	ReadPixelsAsync(id graphicsdriver.ImageID, args []graphicsdriver.PixelsArgs) (graphicsdriver.PixelReadback, error)

	// MaxImageSize reports the host graphics driver's maximum image size.
	MaxImageSize() (int, error)

	// ColorSpace reports the host graphics driver's color space.
	ColorSpace() (color.ColorSpace, error)
}

// Graphics records the command stream emitted by the guest and forwards it to a Host. It is not safe
// for concurrent use: the guest drives it from a single goroutine.
type Graphics struct {
	commands batchBuffer[vmprotocol.GraphicsCommand]

	// The recorded commands' payload slices are subslices of these reusable buffers, so a command is
	// valid only until the next Flush resets them.
	verticesBuf   batchBuffer[float32]
	indicesBuf    batchBuffer[uint32]
	uniformsBuf   batchBuffer[uint32]
	dstRegionsBuf batchBuffer[graphicsdriver.DstRegion]
	regionsBuf    batchBuffer[image.Rectangle]
	pixelsBuf     batchBuffer[byte]
	pixelsListBuf batchBuffer[[]byte]

	nextImageID  graphicsdriver.ImageID
	nextShaderID graphicsdriver.ShaderID

	host Host

	// maxImageSize caches the host's maximum image size, queried from the host exactly once via
	// maxImageSizeOnce. It never changes for a session.
	maxImageSize     int
	maxImageSizeOnce sync.Once

	// colorSpace caches the host's color space, queried from the host exactly once via
	// colorSpaceOnce. It never changes for a session.
	colorSpace     color.ColorSpace
	colorSpaceOnce sync.Once
}

// NewGraphics returns a remote graphics driver.
func NewGraphics() *Graphics {
	return &Graphics{}
}

// SetHost installs the destination for recorded commands and read-back requests. It must be set
// before the guest is driven.
func (g *Graphics) SetHost(h Host) {
	g.host = h
}

func (g *Graphics) record(c vmprotocol.GraphicsCommand) {
	g.commands.append(c)
}

// maxUnderusedFlushCount is the number of consecutive flushes using less than half of a [batchBuffer]'s
// backing array after which the array is shrunk.
const maxUnderusedFlushCount = 60

// batchBuffer holds elements referenced by the commands recorded between two flushes. Its backing array
// is reused by later batches until [maxUnderusedFlushCount] consecutive batches have used less than half
// of it.
type batchBuffer[E any] struct {
	elems []E

	// underusedFlushCount is the number of consecutive flushes whose batch used less than half of the
	// backing array.
	underusedFlushCount int

	// underusedPeakLen is the largest length that those batches reached.
	underusedPeakLen int
}

// append appends a copy of src and returns the appended portion, which stays valid until the next
// reset.
func (b *batchBuffer[E]) append(src ...E) []E {
	start := len(b.elems)
	b.elems = append(b.elems, src...)
	return b.elems[start:len(b.elems):len(b.elems)]
}

// extend lengthens the buffer by n elements and returns them for the caller to overwrite. They stay
// valid until the next reset.
func (b *batchBuffer[E]) extend(n int) []E {
	start := len(b.elems)
	b.elems = slices.Grow(b.elems, n)[:start+n]
	return b.elems[start : start+n : start+n]
}

// reset empties the buffer for the next batch, zeroing its elements so that the data they reference is
// released.
func (b *batchBuffer[E]) reset() {
	n := len(b.elems)
	b.elems = slices.Delete(b.elems, 0, n)
	if 2*n >= cap(b.elems) {
		b.underusedFlushCount = 0
		b.underusedPeakLen = 0
		return
	}
	b.underusedFlushCount++
	b.underusedPeakLen = max(b.underusedPeakLen, n)
	if b.underusedFlushCount < maxUnderusedFlushCount {
		return
	}
	// Size the new array for the largest recent batch so that a steady batch size is not reallocated.
	b.elems = make([]E, 0, b.underusedPeakLen)
	b.underusedFlushCount = 0
	b.underusedPeakLen = 0
}

// Flush forwards the commands recorded since the last flush to the host and clears them. With no
// host attached, the recorded commands are discarded.
func (g *Graphics) Flush() error {
	var err error
	if g.host != nil && len(g.commands.elems) > 0 {
		err = g.host.SendGraphicsCommands(g.commands.elems)
	}
	g.commands.reset()
	g.verticesBuf.reset()
	g.indicesBuf.reset()
	g.uniformsBuf.reset()
	g.dstRegionsBuf.reset()
	g.regionsBuf.reset()
	g.pixelsBuf.reset()
	g.pixelsListBuf.reset()
	return err
}

func (g *Graphics) Initialize() error {
	g.record(vmprotocol.GraphicsCommand{
		Kind: vmprotocol.GraphicsCommandKindInitialize,
	})
	return nil
}

// ColorSpace returns the host graphics driver's color space: the guest's pixels are rendered by the
// host's driver, so its color space is the one in effect. It panics if no host is attached.
func (g *Graphics) ColorSpace() color.ColorSpace {
	// A call happens only while the guest is driven, by which point a host is attached.
	if g.host == nil {
		panic("remote: ColorSpace was called before a host was attached")
	}
	g.colorSpaceOnce.Do(func() {
		c, err := g.host.ColorSpace()
		if err != nil {
			panic(fmt.Sprintf("remote: querying the host's color space failed: %v", err))
		}
		g.colorSpace = c
	})
	return g.colorSpace
}

func (g *Graphics) Begin() error {
	g.record(vmprotocol.GraphicsCommand{
		Kind: vmprotocol.GraphicsCommandKindBegin,
	})
	return nil
}

func (g *Graphics) End(mode graphicsdriver.FlushMode) error {
	g.record(vmprotocol.GraphicsCommand{
		Kind:    vmprotocol.GraphicsCommandKindEnd,
		Present: mode == graphicsdriver.FlushModePresent,
	})
	return nil
}

func (g *Graphics) SetTransparent(transparent bool) {
	g.record(vmprotocol.GraphicsCommand{
		Kind:        vmprotocol.GraphicsCommandKindSetTransparent,
		Transparent: transparent,
	})
}

func (g *Graphics) SetVertices(vertices []float32, indices []uint32) error {
	g.record(vmprotocol.GraphicsCommand{
		Kind:     vmprotocol.GraphicsCommandKindSetVertices,
		Vertices: g.verticesBuf.append(vertices...),
		Indices:  g.indicesBuf.append(indices...),
	})
	return nil
}

func (g *Graphics) NewImage(width, height int) (graphicsdriver.Image, error) {
	g.nextImageID++
	id := g.nextImageID
	g.record(vmprotocol.GraphicsCommand{
		Kind:    vmprotocol.GraphicsCommandKindNewImage,
		ImageID: id,
		Width:   width,
		Height:  height,
	})
	return &Image{id: id, graphics: g}, nil
}

func (g *Graphics) NewScreenFramebufferImage(width, height int) (graphicsdriver.Image, error) {
	g.nextImageID++
	id := g.nextImageID
	g.record(vmprotocol.GraphicsCommand{
		Kind:    vmprotocol.GraphicsCommandKindNewScreenFramebufferImage,
		ImageID: id,
		Width:   width,
		Height:  height,
		Screen:  true,
	})
	return &Image{id: id, graphics: g}, nil
}

func (g *Graphics) SetVsyncEnabled(enabled bool) {
	g.record(vmprotocol.GraphicsCommand{
		Kind:         vmprotocol.GraphicsCommandKindSetVsyncEnabled,
		VsyncEnabled: enabled,
	})
}

func (g *Graphics) NeedsClearingScreen() bool {
	// The host mirrors the guest's screen as a persistent image rather than a swapchain framebuffer that
	// is recycled every frame, so it must be cleared explicitly or each frame's draw accumulates.
	return true
}

// MaxImageSize returns the host graphics driver's maximum image size. It panics if no host is
// attached.
func (g *Graphics) MaxImageSize() int {
	// The first call happens during the guest's first frame, by which point a host is attached.
	if g.host == nil {
		panic("remote: MaxImageSize was called before a host was attached")
	}
	g.maxImageSizeOnce.Do(func() {
		n, err := g.host.MaxImageSize()
		if err != nil {
			panic(fmt.Sprintf("remote: querying the host's maximum image size failed: %v", err))
		}
		g.maxImageSize = n
	})
	return g.maxImageSize
}

func (g *Graphics) NewShader(program *shaderir.Program) (graphicsdriver.Shader, error) {
	g.nextShaderID++
	id := g.nextShaderID
	// The host cannot use the compiled program directly, so forward the Kage source it was built
	// from (retained on the program at compile time) for the host to recompile.
	g.record(vmprotocol.GraphicsCommand{
		Kind:         vmprotocol.GraphicsCommandKindNewShader,
		ShaderID:     id,
		ShaderSource: program.FragmentSource,
	})
	return &Shader{id: id, graphics: g}, nil
}

func (g *Graphics) DrawTriangles(dst graphicsdriver.ImageID, srcs [graphics.ShaderSrcImageCount]graphicsdriver.ImageID, shader graphicsdriver.ShaderID, dstRegions []graphicsdriver.DstRegion, indexOffset int, blend graphicsdriver.Blend, uniforms []uint32) error {
	g.record(vmprotocol.GraphicsCommand{
		Kind:        vmprotocol.GraphicsCommandKindDrawTriangles,
		Dst:         dst,
		Srcs:        srcs,
		ShaderID:    shader,
		DstRegions:  g.dstRegionsBuf.append(dstRegions...),
		IndexOffset: indexOffset,
		Blend:       blend,
		Uniforms:    g.uniformsBuf.append(uniforms...),
	})
	return nil
}

// Image is a render target that holds no pixels of its own.
type Image struct {
	id       graphicsdriver.ImageID
	graphics *Graphics
}

func (i *Image) ID() graphicsdriver.ImageID {
	return i.id
}

func (i *Image) Dispose() {
	i.graphics.record(vmprotocol.GraphicsCommand{
		Kind:    vmprotocol.GraphicsCommandKindDisposeImage,
		ImageID: i.id,
	})
}

func (i *Image) ReadPixelsAsync(args []graphicsdriver.PixelsArgs) (graphicsdriver.PixelReadback, error) {
	g := i.graphics
	if g.host == nil {
		return completedReadback{}, nil
	}
	if err := g.Flush(); err != nil {
		return nil, err
	}
	return g.host.ReadPixelsAsync(i.id, args)
}

type completedReadback struct{}

func (completedReadback) Poll() (bool, error) {
	return true, nil
}

func (completedReadback) Wait() error {
	return nil
}

func (completedReadback) Dispose() {
}

func (i *Image) WritePixels(args []graphicsdriver.PixelsArgs) error {
	g := i.graphics
	regions := g.regionsBuf.extend(len(args))
	pixels := g.pixelsListBuf.extend(len(args))
	for j, a := range args {
		regions[j] = a.Region
		pixels[j] = g.pixelsBuf.append(a.Pixels...)
	}
	g.record(vmprotocol.GraphicsCommand{
		Kind:    vmprotocol.GraphicsCommandKindWritePixels,
		ImageID: i.id,
		Regions: regions,
		Pixels:  pixels,
	})
	return nil
}

// Shader is a shader handle with no program of its own.
type Shader struct {
	id       graphicsdriver.ShaderID
	graphics *Graphics
}

func (s *Shader) ID() graphicsdriver.ShaderID {
	return s.id
}

func (s *Shader) Dispose() {
	s.graphics.record(vmprotocol.GraphicsCommand{
		Kind:     vmprotocol.GraphicsCommandKindDisposeShader,
		ShaderID: s.id,
	})
}
