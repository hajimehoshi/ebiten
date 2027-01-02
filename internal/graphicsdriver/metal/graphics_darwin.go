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

package metal

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"runtime"
	"slices"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/hajimehoshi/ebiten/v2/internal/cocoa"
	"github.com/hajimehoshi/ebiten/v2/internal/color"
	"github.com/hajimehoshi/ebiten/v2/internal/graphics"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/ca"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/mtl"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/readbackcache"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
)

var sel_supportsFamily = objc.RegisterName("supportsFamily:")

const (
	// residencyKeepAliveInterval is the maximum interval between render passes while the GPU is otherwise idle.
	residencyKeepAliveInterval = 500 * time.Millisecond

	// residencyKeepAliveDuration is how long the resources are kept resident after the last draw.
	residencyKeepAliveDuration = 3 * time.Minute

	// maxRenderPassesPerCommandBuffer is the maximum number of render passes in one command buffer.
	// A command buffer holds the memory for its render passes until it is completed.
	// The value is large enough that the command buffers of usual frames are not split.
	maxRenderPassesPerCommandBuffer = 256
)

// errUnknownCommandBufferError indicates that a command buffer failed without any details.
var errUnknownCommandBufferError = errors.New("metal: unknown command buffer error")

type Graphics struct {
	view view

	colorSpace color.ColorSpace

	cq  mtl.CommandQueue
	cb  mtl.CommandBuffer
	rce mtl.RenderCommandEncoder

	// renderPassCount is the number of render passes encoded into cb.
	renderPassCount int

	screenDrawable ca.MetalDrawable

	// frame is the current frame number.
	// frame is incremented when the screen is presented.
	frame int64

	// frameToCB maps a frame number to command buffers used in the frame.
	// frameToCB keeps command buffers not to be released until the command buffers are completed.
	frameToCB map[int64][]mtl.CommandBuffer

	// lastFrameError is the error of the last released frame's command buffers, or nil.
	lastFrameError error

	buffers       map[int64][]mtl.Buffer
	unusedBuffers map[mtl.Buffer]struct{}

	// readbackBuffers are idle shared buffers for pixel read-backs available for reuse.
	// Only completed read-backs enter this cache; pending read-backs own their buffers.
	// The cache is accessed on the render thread.
	readbackBuffers readbackcache.Cache[int, mtl.Buffer]

	lastDst *Image

	vb mtl.Buffer
	ib mtl.Buffer

	images      map[graphicsdriver.ImageID]*Image
	nextImageID graphicsdriver.ImageID

	shaders      map[graphicsdriver.ShaderID]*Shader
	nextShaderID graphicsdriver.ShaderID

	transparent  bool
	maxImageSize int
	tmpBuffers   []mtl.Buffer
	tmpUniforms  []uint32

	// residencySet holds the textures and the buffers to keep resident in GPU memory.
	// residencySet is zero if residency sets are not available.
	residencySet mtl.ResidencySet

	// residencySetDirty reports whether residencySet has uncommitted changes.
	residencySetDirty bool

	// lastRenderPassTime is the last time when a render pass was encoded.
	lastRenderPassTime time.Time

	// lastDrawTime is the last time when a render pass was encoded for drawing,
	// excluding the render passes encoded at keepResidentIfIdle.
	lastDrawTime time.Time

	// keepAliveTexture is the render target of the render passes encoded at keepResidentIfIdle.
	keepAliveTexture mtl.Texture

	pool cocoa.NSAutoreleasePool
}

var (
	systemDefaultDevice    mtl.Device
	systemDefaultDeviceErr error
)

func init() {
	// mtl.CreateSystemDefaultDevice must be called on the main thread (#2147).
	d, err := mtl.CreateSystemDefaultDevice()
	if err != nil {
		systemDefaultDeviceErr = err
		return
	}
	systemDefaultDevice = d
}

// NewGraphics creates an implementation of graphicsdriver.Graphics for Metal.
// The returned graphics value is nil iff the error is not nil.
func NewGraphics(colorSpace color.ColorSpace) (graphicsdriver.Graphics, error) {
	// On old mac devices like iMac 2011, Metal is not supported (#779).
	// TODO: Is there a better way to check whether Metal is available or not?
	// It seems OK to call MTLCreateSystemDefaultDevice multiple times, so this should be fine.
	if systemDefaultDeviceErr != nil {
		return nil, fmt.Errorf("metal: mtl.CreateSystemDefaultDevice failed: %w", systemDefaultDeviceErr)
	}

	g := &Graphics{
		colorSpace: colorSpace,
	}

	if runtime.GOOS != "ios" {
		// Initializing a Metal device and a layer must be done in the main thread on macOS.
		// Note that this assumes NewGraphics is called on the main thread on desktops.
		if err := g.view.initialize(systemDefaultDevice, colorSpace); err != nil {
			g.view.release()
			return nil, err
		}
	}
	return g, nil
}

func (g *Graphics) ColorSpace() color.ColorSpace {
	return g.colorSpace
}

func (g *Graphics) Begin() error {
	// NSAutoreleasePool is required to release drawable correctly (#847).
	// https://developer.apple.com/library/archive/documentation/3DDrawing/Conceptual/MTLBestPracticesGuide/Drawables.html
	g.pool = cocoa.NSAutoreleasePool_new()
	g.view.updatePresentationState()
	return nil
}

func (g *Graphics) End(mode graphicsdriver.FlushMode) error {
	g.flushCommandBufferIfNeeded(mode == graphicsdriver.FlushModePresent)
	if err := g.keepResidentIfIdle(); err != nil {
		return err
	}
	// The residency set retains its resources until their removals are committed.
	g.commitResidencySetIfNeeded()
	g.pool.Release()
	g.pool.ID = 0
	if mode != graphicsdriver.FlushModeIntermediate {
		g.frame++
		g.view.endFrame()
	}
	// Reclaim the resources for the past frames here, as a drawable is not always obtained in a frame.
	g.gcBuffers()
	return nil
}

func (g *Graphics) SetWindow(window uintptr) {
	// Note that [NSApp mainWindow] returns nil when the window is borderless.
	// Then the window is needed to be given explicitly.
	g.view.setWindow(window)
}

// SetMainThreadRunner sets a function that runs the given function on the main thread synchronously.
//
// The runner must be able to run a function even while the main thread is blocked until the
// current frame ends, like during window resizing.
func (g *Graphics) SetMainThreadRunner(f func(func())) {
	g.view.runOnMainThread = f
}

// SetUIView sets the UIView the game is rendered into.
//
// SetUIView is concurrent safe.
func (g *Graphics) SetUIView(uiview uintptr) {
	g.view.setUIView(uiview)
}

func pow2(x uintptr) uintptr {
	if x > (math.MaxUint+1)/2 {
		return math.MaxUint
	}

	var p2 uintptr = 1
	for p2 < x {
		p2 *= 2
	}
	return p2
}

// isCommandBufferFinished reports whether the command buffer has finished executing, whether
// successfully or with an error.
func isCommandBufferFinished(status mtl.CommandBufferStatus) bool {
	switch status {
	case mtl.CommandBufferStatusCompleted, mtl.CommandBufferStatusError:
		return true
	}
	return false
}

// areCommandBuffersFinished reports whether all the committed command buffers have finished executing,
// whether successfully or with an error.
func (g *Graphics) areCommandBuffersFinished() bool {
	for _, cbs := range g.frameToCB {
		for _, cb := range cbs {
			if cb != g.cb && !isCommandBufferFinished(cb.Status()) {
				return false
			}
		}
	}
	return true
}

// waitForCommandBuffers waits for all the committed command buffers to finish executing.
func (g *Graphics) waitForCommandBuffers() {
	for _, cbs := range g.frameToCB {
		for _, cb := range cbs {
			if cb != g.cb {
				cb.WaitUntilCompleted()
			}
		}
	}
}

func (g *Graphics) gcBuffers() {
loop:
	for frame, cbs := range g.frameToCB {
		if frame == g.frame {
			continue
		}

		// Check if all command buffers for the frame have finished. A command buffer that ended
		// in an error never becomes Completed, and its frame must still be released.
		for _, cb := range cbs {
			if !isCommandBufferFinished(cb.Status()) {
				continue loop
			}
		}
		g.logFrameError(cbs)
		for _, cb := range cbs {
			cb.Release()
		}
		delete(g.frameToCB, frame)

		for _, b := range g.buffers[frame] {
			if g.unusedBuffers == nil {
				g.unusedBuffers = map[mtl.Buffer]struct{}{}
			}
			g.unusedBuffers[b] = struct{}{}
		}
		delete(g.buffers, frame)
	}

	const maxUnusedBuffers = 10
	if len(g.unusedBuffers) > maxUnusedBuffers {
		bufs := make([]mtl.Buffer, 0, len(g.unusedBuffers))
		for b := range g.unusedBuffers {
			bufs = append(bufs, b)
		}
		slices.SortFunc(bufs, func(a, b mtl.Buffer) int {
			return cmp.Compare(b.Length(), a.Length())
		})
		for _, b := range bufs[maxUnusedBuffers:] {
			delete(g.unusedBuffers, b)
			g.removeResidentResource(b)
			b.Release()
		}
	}
}

// logFrameError logs the first error of cbs, the finished command buffers of a frame, unless the last
// released frame had the same error.
func (g *Graphics) logFrameError(cbs []mtl.CommandBuffer) {
	var err error
	for _, cb := range cbs {
		if cb.Status() != mtl.CommandBufferStatusError {
			continue
		}
		err = cb.Error()
		if err == nil {
			err = errUnknownCommandBufferError
		}
		break
	}
	if err != nil && err != g.lastFrameError {
		slog.Error("metal: a command buffer failed", "error", err)
	}
	g.lastFrameError = err
}

func (g *Graphics) ensureCommandBuffer() error {
	if g.cb != (mtl.CommandBuffer{}) {
		return nil
	}
	cb, err := g.cq.CommandBuffer()
	if err != nil {
		return fmt.Errorf("metal: cq.CommandBuffer failed: %w", err)
	}
	g.cb = cb
	if g.frameToCB == nil {
		g.frameToCB = map[int64][]mtl.CommandBuffer{}
	}
	g.frameToCB[g.frame] = append(g.frameToCB[g.frame], g.cb)
	g.cb.Retain()
	return nil
}

func (g *Graphics) availableBuffer(length uintptr) (mtl.Buffer, error) {
	if err := g.ensureCommandBuffer(); err != nil {
		return mtl.Buffer{}, err
	}

	newBuf := takeUnusedBuffer(g.unusedBuffers, length)

	if newBuf == (mtl.Buffer{}) {
		b, err := g.view.getMTLDevice().NewBufferWithLength(pow2(length), resourceStorageMode)
		if err != nil {
			return mtl.Buffer{}, fmt.Errorf("metal: device.NewBufferWithLength failed: %w", err)
		}
		g.addResidentResource(b)
		newBuf = b
	}

	if g.buffers == nil {
		g.buffers = map[int64][]mtl.Buffer{}
	}
	g.buffers[g.frame] = append(g.buffers[g.frame], newBuf)
	return newBuf, nil
}

func takeUnusedBuffer(buffers map[mtl.Buffer]struct{}, length uintptr) mtl.Buffer {
	var selected mtl.Buffer
	var selectedLength uintptr
	for buffer := range buffers {
		bufferLength := buffer.Length()
		if bufferLength < length {
			continue
		}
		if selected == (mtl.Buffer{}) || bufferLength < selectedLength {
			selected = buffer
			selectedLength = bufferLength
		}
	}
	if selected != (mtl.Buffer{}) {
		delete(buffers, selected)
	}
	return selected
}

func (g *Graphics) SetVertices(vertices []float32, indices []uint32) error {
	vbSize := unsafe.Sizeof(vertices[0]) * uintptr(len(vertices))
	ibSize := unsafe.Sizeof(indices[0]) * uintptr(len(indices))

	vb, err := g.availableBuffer(vbSize)
	if err != nil {
		return err
	}
	g.vb = vb
	mtl.CopyToBufferAt(g.vb, vertices, 0)

	ib, err := g.availableBuffer(ibSize)
	if err != nil {
		return err
	}
	g.ib = ib
	mtl.CopyToBufferAt(g.ib, indices, 0)

	return nil
}

func (g *Graphics) flushCommandBufferIfNeeded(present bool) {
	if g.cb == (mtl.CommandBuffer{}) {
		if g.rce != (mtl.RenderCommandEncoder{}) {
			panic("metal: render command encoder must be empty if command buffer is empty")
		}
		return
	}

	g.flushRenderCommandEncoderIfNeeded()

	var presented bool
	var drawableToPresentWithTransaction ca.MetalDrawable
	if present && g.screenDrawable != (ca.MetalDrawable{}) {
		if g.view.shouldPresentWithTransaction() {
			// The drawable must be presented after the command buffer is committed and scheduled.
			drawableToPresentWithTransaction = g.screenDrawable
		} else {
			g.view.presentDrawable(g.cb, g.screenDrawable)
		}
		presented = true
	}

	g.cb.Commit()

	if drawableToPresentWithTransaction != (ca.MetalDrawable{}) {
		g.view.presentDrawableWithTransaction(g.cb, drawableToPresentWithTransaction)
	}

	for _, b := range g.tmpBuffers {
		b.Release()
	}
	g.tmpBuffers = g.tmpBuffers[:0]

	g.cb = mtl.CommandBuffer{}
	g.renderPassCount = 0

	if presented {
		g.screenDrawable.Release()
		g.screenDrawable = ca.MetalDrawable{}
		g.view.finishDrawableUsage()
	}
}

func (g *Graphics) checkSize(width, height int) {
	if width < 1 {
		panic(fmt.Sprintf("metal: width (%d) must be equal or more than %d", width, 1))
	}
	if height < 1 {
		panic(fmt.Sprintf("metal: height (%d) must be equal or more than %d", height, 1))
	}
	m := g.MaxImageSize()
	if width > m {
		panic(fmt.Sprintf("metal: width (%d) must be less than or equal to %d", width, m))
	}
	if height > m {
		panic(fmt.Sprintf("metal: height (%d) must be less than or equal to %d", height, m))
	}
}

func (g *Graphics) genNextImageID() graphicsdriver.ImageID {
	g.nextImageID++
	return g.nextImageID
}

func (g *Graphics) genNextShaderID() graphicsdriver.ShaderID {
	g.nextShaderID++
	return g.nextShaderID
}

func (g *Graphics) NewImage(width, height int) (graphicsdriver.Image, error) {
	g.checkSize(width, height)
	td := mtl.TextureDescriptor{
		TextureType: mtl.TextureType2D,
		PixelFormat: mtl.PixelFormatRGBA8UNorm,
		Width:       graphics.InternalImageSize(width),
		Height:      graphics.InternalImageSize(height),
		StorageMode: storageMode,
		Usage:       mtl.TextureUsageShaderRead | mtl.TextureUsageRenderTarget,
	}
	t, err := g.view.getMTLDevice().NewTextureWithDescriptor(td)
	if err != nil {
		return nil, fmt.Errorf("metal: device.NewTextureWithDescriptor failed: %w", err)
	}
	g.addResidentResource(t)
	i := &Image{
		id:       g.genNextImageID(),
		graphics: g,
		width:    width,
		height:   height,
		texture:  t,
	}
	g.addImage(i)
	return i, nil
}

func (g *Graphics) NewScreenFramebufferImage(width, height int) (graphicsdriver.Image, error) {
	g.view.setDrawableSize(width, height)
	i := &Image{
		id:       g.genNextImageID(),
		graphics: g,
		width:    width,
		height:   height,
		screen:   true,
	}
	g.addImage(i)
	return i, nil
}

func (g *Graphics) addImage(img *Image) {
	if g.images == nil {
		g.images = map[graphicsdriver.ImageID]*Image{}
	}
	if _, ok := g.images[img.id]; ok {
		panic(fmt.Sprintf("metal: image ID %d was already registered", img.id))
	}
	g.images[img.id] = img
}

func (g *Graphics) removeImage(img *Image) {
	delete(g.images, img.id)
}

func (g *Graphics) SetTransparent(transparent bool) {
	g.transparent = transparent
}

func blendFactorToMetalBlendFactor(c graphicsdriver.BlendFactor) mtl.BlendFactor {
	switch c {
	case graphicsdriver.BlendFactorZero:
		return mtl.BlendFactorZero
	case graphicsdriver.BlendFactorOne:
		return mtl.BlendFactorOne
	case graphicsdriver.BlendFactorSourceColor:
		return mtl.BlendFactorSourceColor
	case graphicsdriver.BlendFactorOneMinusSourceColor:
		return mtl.BlendFactorOneMinusSourceColor
	case graphicsdriver.BlendFactorSourceAlpha:
		return mtl.BlendFactorSourceAlpha
	case graphicsdriver.BlendFactorOneMinusSourceAlpha:
		return mtl.BlendFactorOneMinusSourceAlpha
	case graphicsdriver.BlendFactorDestinationColor:
		return mtl.BlendFactorDestinationColor
	case graphicsdriver.BlendFactorOneMinusDestinationColor:
		return mtl.BlendFactorOneMinusDestinationColor
	case graphicsdriver.BlendFactorDestinationAlpha:
		return mtl.BlendFactorDestinationAlpha
	case graphicsdriver.BlendFactorOneMinusDestinationAlpha:
		return mtl.BlendFactorOneMinusDestinationAlpha
	case graphicsdriver.BlendFactorSourceAlphaSaturated:
		return mtl.BlendFactorSourceAlphaSaturated
	default:
		panic(fmt.Sprintf("metal: invalid blend factor: %d", c))
	}
}

func blendOperationToMetalBlendOperation(o graphicsdriver.BlendOperation) mtl.BlendOperation {
	switch o {
	case graphicsdriver.BlendOperationAdd:
		return mtl.BlendOperationAdd
	case graphicsdriver.BlendOperationSubtract:
		return mtl.BlendOperationSubtract
	case graphicsdriver.BlendOperationReverseSubtract:
		return mtl.BlendOperationReverseSubtract
	case graphicsdriver.BlendOperationMin:
		return mtl.BlendOperationMin
	case graphicsdriver.BlendOperationMax:
		return mtl.BlendOperationMax
	default:
		panic(fmt.Sprintf("metal: invalid blend operation: %d", o))
	}
}

func (g *Graphics) Initialize() error {
	if runtime.GOOS == "ios" {
		// Initializing a Metal device and a layer must be done in the render thread on iOS.
		if err := g.view.initialize(systemDefaultDevice, g.colorSpace); err != nil {
			return err
		}
	}
	// The default value is false [1], but transparency doesn't work without calling this.
	// To avoid confusion, let's call this explicitly.
	// [1] https://developer.apple.com/documentation/quartzcore/calayer/isopaque?language=objc
	g.view.ml.SetOpaque(!g.transparent)

	cq, err := g.view.getMTLDevice().NewCommandQueue()
	if err != nil {
		return fmt.Errorf("metal: device.NewCommandQueue failed: %w", err)
	}
	g.cq = cq

	// The GPU driver makes resources non-resident when no command buffer has used them for about a second,
	// and making them resident again stalls the next command buffer that uses them.
	// A residency set attached to the command queue makes its resources used by every render pass in the queue.
	// The residency set is only an optimization. Continue without it if it cannot be created.
	rs, err := g.view.getMTLDevice().NewResidencySet()
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			slog.Debug("metal: device.NewResidencySet failed", "error", err)
		}
		return nil
	}
	g.cq.AddResidencySet(rs)
	g.residencySet = rs
	return nil
}

func (g *Graphics) addResidentResource(r mtl.Resource) {
	if g.residencySet == (mtl.ResidencySet{}) {
		return
	}
	g.residencySet.AddAllocation(r)
	g.residencySetDirty = true
}

func (g *Graphics) removeResidentResource(r mtl.Resource) {
	if g.residencySet == (mtl.ResidencySet{}) {
		return
	}
	g.residencySet.RemoveAllocation(r)
	g.residencySetDirty = true
}

// commitResidencySetIfNeeded applies the pending changes of the residency set.
func (g *Graphics) commitResidencySetIfNeeded() {
	if !g.residencySetDirty {
		return
	}
	g.residencySet.Commit()
	g.residencySetDirty = false
}

// keepResidentIfIdle commits an empty render pass if no render pass has been encoded for a while,
// so that the resources in the residency set stay resident.
func (g *Graphics) keepResidentIfIdle() error {
	if g.residencySet == (mtl.ResidencySet{}) {
		return nil
	}
	if time.Since(g.lastRenderPassTime) < residencyKeepAliveInterval {
		return nil
	}
	// Let the OS reclaim the memory when the resources are unlikely to be used soon.
	if time.Since(g.lastDrawTime) >= residencyKeepAliveDuration {
		return nil
	}
	if !g.view.isVisible() {
		return nil
	}

	if g.keepAliveTexture == (mtl.Texture{}) {
		t, err := g.view.getMTLDevice().NewTextureWithDescriptor(mtl.TextureDescriptor{
			TextureType: mtl.TextureType2D,
			PixelFormat: mtl.PixelFormatRGBA8UNorm,
			Width:       1,
			Height:      1,
			StorageMode: mtl.StorageModePrivate,
			Usage:       mtl.TextureUsageRenderTarget,
		})
		if err != nil {
			return fmt.Errorf("metal: device.NewTextureWithDescriptor failed: %w", err)
		}
		g.keepAliveTexture = t
	}

	// A command buffer without a render pass, like an empty one or one with only blit commands,
	// does not keep the resources resident.
	cb, err := g.cq.CommandBuffer()
	if err != nil {
		return fmt.Errorf("metal: cq.CommandBuffer failed: %w", err)
	}
	var rpd mtl.RenderPassDescriptor
	rpd.ColorAttachments[0].LoadAction = mtl.LoadActionClear
	rpd.ColorAttachments[0].StoreAction = mtl.StoreActionStore
	rpd.ColorAttachments[0].Texture = g.keepAliveTexture
	rce, err := cb.RenderCommandEncoderWithDescriptor(rpd)
	if err != nil {
		return fmt.Errorf("metal: cb.RenderCommandEncoderWithDescriptor failed: %w", err)
	}
	rce.EndEncoding()
	cb.Commit()
	g.lastRenderPassTime = time.Now()
	return nil
}

func (g *Graphics) flushRenderCommandEncoderIfNeeded() {
	if g.rce == (mtl.RenderCommandEncoder{}) {
		return
	}
	g.rce.EndEncoding()
	g.rce = mtl.RenderCommandEncoder{}
	g.lastDst = nil
}

func (g *Graphics) draw(dst *Image, dstRegions []graphicsdriver.DstRegion, srcs [graphics.ShaderSrcImageCount]*Image, indexOffset int, shader *Shader, uniforms []uint32, blend graphicsdriver.Blend) error {
	// In order to create a separate command buffer for the screen, flush the current command buffer.
	// This is because a drawable is not released as long as the CommandBuffer referencing it is alive, so
	// it is more efficient to separate CommandBuffers that use the drawable from those that do not.
	if (g.lastDst != nil && g.lastDst.screen) != dst.screen {
		g.flushCommandBufferIfNeeded(false)
	}

	// A render command encoder is bound to the render pass's destination texture,
	// so switching the destination requires a new encoder.
	if g.lastDst != dst {
		g.flushRenderCommandEncoderIfNeeded()

		// Split the command buffer only when a render pass follows, so that the last command buffer of a frame,
		// which presents the drawable, always exists.
		if g.renderPassCount >= maxRenderPassesPerCommandBuffer {
			g.flushCommandBufferIfNeeded(false)
		}
	}
	g.lastDst = dst

	if g.rce == (mtl.RenderCommandEncoder{}) {
		var rpd mtl.RenderPassDescriptor
		// Even though the destination pixels are not used, mtl.LoadActionDontCare might cause glitches
		// (#1019). Using mtl.LoadActionLoad for images and mtl.LoadActionClear for the screen is safe.
		if dst.screen {
			rpd.ColorAttachments[0].LoadAction = mtl.LoadActionClear
		} else {
			rpd.ColorAttachments[0].LoadAction = mtl.LoadActionLoad
		}

		// The store action should always be 'store' even for the screen (#1700).
		rpd.ColorAttachments[0].StoreAction = mtl.StoreActionStore

		t := dst.mtlTexture()
		if t == (mtl.Texture{}) {
			return nil
		}
		rpd.ColorAttachments[0].Texture = t
		rpd.ColorAttachments[0].ClearColor = mtl.ClearColor{}

		if err := g.ensureCommandBuffer(); err != nil {
			return err
		}
		rce, err := g.cb.RenderCommandEncoderWithDescriptor(rpd)
		if err != nil {
			return fmt.Errorf("metal: cb.RenderCommandEncoderWithDescriptor failed: %w", err)
		}
		g.rce = rce
		g.renderPassCount++
		g.lastDrawTime = time.Now()
		g.lastRenderPassTime = g.lastDrawTime
	}

	w, h := dst.internalSize()
	g.rce.SetViewport(mtl.Viewport{
		OriginX: 0,
		OriginY: 0,
		Width:   float64(w),
		Height:  float64(h),
		ZNear:   -1,
		ZFar:    1,
	})
	g.rce.SetVertexBuffer(g.vb, 0, 0)

	if len(uniforms) > 0 {
		g.tmpUniforms = appendUniformVariables(g.tmpUniforms[:0], shader.ir.Uniforms, uniforms)
		uniforms := g.tmpUniforms
		// Both setBytes calls copy the data into Metal-managed storage before returning.
		// The scratch buffer can be reused after both calls, before GPU execution.
		// See the bytes parameter documentation: each method copies the data to an MTLBuffer.
		// https://developer.apple.com/documentation/metal/mtlrendercommandencoder/setvertexbytes(_:length:index:)
		// https://developer.apple.com/documentation/metal/mtlrendercommandencoder/setfragmentbytes(_:length:index:)
		head := unsafe.SliceData(uniforms)
		g.rce.SetVertexBytes(unsafe.Pointer(head), unsafe.Sizeof(uniforms[0])*uintptr(len(uniforms)), 1)
		g.rce.SetFragmentBytes(unsafe.Pointer(head), unsafe.Sizeof(uniforms[0])*uintptr(len(uniforms)), 0)
	}

	for i, src := range srcs {
		if src != nil {
			g.rce.SetFragmentTexture(src.texture, i)
		} else {
			g.rce.SetFragmentTexture(mtl.Texture{}, i)
		}
	}

	s, err := shader.RenderPipelineState(&g.view, blend, dst.screen)
	if err != nil {
		return err
	}
	rps := s

	for _, dstRegion := range dstRegions {
		g.rce.SetScissorRect(mtl.ScissorRect{
			X:      dstRegion.Region.Min.X,
			Y:      dstRegion.Region.Min.Y,
			Width:  dstRegion.Region.Dx(),
			Height: dstRegion.Region.Dy(),
		})

		g.rce.SetRenderPipelineState(rps)
		g.rce.DrawIndexedPrimitives(mtl.PrimitiveTypeTriangle, dstRegion.IndexCount, mtl.IndexTypeUInt32, g.ib, indexOffset*int(unsafe.Sizeof(uint32(0))))

		indexOffset += dstRegion.IndexCount
	}

	return nil
}

func (g *Graphics) DrawTriangles(dstID graphicsdriver.ImageID, srcIDs [graphics.ShaderSrcImageCount]graphicsdriver.ImageID, shaderID graphicsdriver.ShaderID, dstRegions []graphicsdriver.DstRegion, indexOffset int, blend graphicsdriver.Blend, uniforms []uint32) error {
	if shaderID == graphicsdriver.InvalidShaderID {
		return fmt.Errorf("metal: shader ID is invalid")
	}

	dst := g.images[dstID]

	if dst.screen {
		g.view.update()
	}

	var srcs [graphics.ShaderSrcImageCount]*Image
	for i, srcID := range srcIDs {
		srcs[i] = g.images[srcID]
	}

	if err := g.draw(dst, dstRegions, srcs, indexOffset, g.shaders[shaderID], uniforms, blend); err != nil {
		return err
	}

	return nil
}

func (g *Graphics) SetVsyncEnabled(enabled bool) {
	g.view.setDisplaySyncEnabled(enabled)
}

func (g *Graphics) NeedsClearingScreen() bool {
	return false
}

func (g *Graphics) MaxImageSize() int {
	if g.maxImageSize != 0 {
		return g.maxImageSize
	}

	d := g.view.getMTLDevice()

	// supportsFamily is available as of macOS 10.15+ and iOS 13.0+.
	// https://developer.apple.com/documentation/metal/mtldevice/3143473-supportsfamily
	if d.RespondsToSelector(sel_supportsFamily) {
		// https://developer.apple.com/metal/Metal-Feature-Set-Tables.pdf
		g.maxImageSize = 8192
		switch {
		case d.SupportsFamily(mtl.GPUFamilyApple3):
			g.maxImageSize = 16384
		case d.SupportsFamily(mtl.GPUFamilyMac2):
			g.maxImageSize = 16384
		}
		return g.maxImageSize
	}

	// supportsFeatureSet is deprecated but some old macOS/iOS versions support only this (#2553).
	switch {
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily5_v1):
		g.maxImageSize = 16384
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily4_v1):
		g.maxImageSize = 16384
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily3_v1):
		g.maxImageSize = 16384
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily2_v2):
		g.maxImageSize = 8192
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily2_v1):
		g.maxImageSize = 4096
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily1_v2):
		g.maxImageSize = 8192
	case d.SupportsFeatureSet(mtl.FeatureSet_iOS_GPUFamily1_v1):
		g.maxImageSize = 4096
	case d.SupportsFeatureSet(mtl.FeatureSet_tvOS_GPUFamily2_v1):
		g.maxImageSize = 16384
	case d.SupportsFeatureSet(mtl.FeatureSet_tvOS_GPUFamily1_v1):
		g.maxImageSize = 8192
	case d.SupportsFeatureSet(mtl.FeatureSet_macOS_GPUFamily1_v1):
		g.maxImageSize = 16384
	default:
		panic("metal: there is no supported feature set")
	}
	return g.maxImageSize
}

func (g *Graphics) SupportsAsyncShaderCompilation() bool {
	return true
}

func (g *Graphics) NewShader(program *shaderir.Program) (graphicsdriver.Shader, error) {
	s := newShader(g.genNextShaderID(), g, g.view.getMTLDevice(), program)
	g.addShader(s)
	return s, nil
}

func (g *Graphics) addShader(shader *Shader) {
	if g.shaders == nil {
		g.shaders = map[graphicsdriver.ShaderID]*Shader{}
	}
	if _, ok := g.shaders[shader.id]; ok {
		panic(fmt.Sprintf("metal: shader ID %d was already registered", shader.id))
	}
	g.shaders[shader.id] = shader
}

func (g *Graphics) removeShader(shader *Shader) {
	delete(g.shaders, shader.id)
}

type Image struct {
	id       graphicsdriver.ImageID
	graphics *Graphics
	width    int
	height   int
	screen   bool
	texture  mtl.Texture
}

func (i *Image) ID() graphicsdriver.ImageID {
	return i.id
}

func (i *Image) internalSize() (int, int) {
	if i.screen {
		return i.width, i.height
	}
	return graphics.InternalImageSize(i.width), graphics.InternalImageSize(i.height)
}

func (i *Image) Dispose() {
	if i.texture != (mtl.Texture{}) {
		i.graphics.removeResidentResource(i.texture)
		i.texture.Release()
		i.texture = mtl.Texture{}
	}
	i.graphics.removeImage(i)
}

func (i *Image) WritePixels(args []graphicsdriver.PixelsArgs) error {
	g := i.graphics

	g.flushRenderCommandEncoderIfNeeded()

	// Use a temporary buffer to send pixels asynchronously, whichever the memory is shared (e.g., iOS) or
	// managed (e.g., macOS). Writing the pixels to the existing texture directly with replaceRegion: tries to
	// sync the pixel data between CPU and GPU, which is inefficient (#1418).
	// The buffer cannot be reused until sending the pixels finishes, then create new ones for each call.
	// The pixels of all the regions are packed in the buffer, so the buffer size is the total size of the regions.
	var size uintptr
	for _, a := range args {
		size += uintptr(4 * a.Region.Dx() * a.Region.Dy())
	}
	b, err := g.view.getMTLDevice().NewBufferWithLength(size, resourceStorageMode)
	if err != nil {
		return fmt.Errorf("metal: device.NewBufferWithLength failed: %w", err)
	}
	g.tmpBuffers = append(g.tmpBuffers, b)

	var offset uintptr
	for _, a := range args {
		n := 4 * a.Region.Dx() * a.Region.Dy()
		if len(a.Pixels) < n {
			return fmt.Errorf("metal: len(pixels) must be at least %d but %d at WritePixels", n, len(a.Pixels))
		}
		mtl.CopyToBufferAt(b, a.Pixels[:n], offset)
		offset += uintptr(n)
	}

	if err := g.ensureCommandBuffer(); err != nil {
		return err
	}
	bce, err := g.cb.BlitCommandEncoder()
	if err != nil {
		return fmt.Errorf("metal: cb.BlitCommandEncoder failed: %w", err)
	}
	offset = 0
	for _, a := range args {
		w, h := a.Region.Dx(), a.Region.Dy()
		ss := mtl.Size{Width: w, Height: h, Depth: 1}
		do := mtl.Origin{X: a.Region.Min.X, Y: a.Region.Min.Y, Z: 0}
		bce.CopyFromBuffer(b, offset, uintptr(4*w), uintptr(4*w*h), ss, i.texture, 0, 0, do)
		offset += uintptr(4 * w * h)
	}
	bce.EndEncoding()

	return nil
}

func (i *Image) mtlTexture() mtl.Texture {
	if i.screen {
		g := i.graphics
		if g.screenDrawable == (ca.MetalDrawable{}) {
			drawable := g.view.nextDrawable()
			if drawable == (ca.MetalDrawable{}) {
				return mtl.Texture{}
			}
			// Keep the drawable alive across flushes that drain the autorelease pool without presenting (#3704).
			drawable.Retain()
			g.screenDrawable = drawable
			// After nextDrawable, it is expected some command buffers are completed.
			g.gcBuffers()
		}
		if g.screenDrawable == (ca.MetalDrawable{}) {
			return mtl.Texture{}
		}
		return g.screenDrawable.Texture()
	}
	return i.texture
}

// appendUniformVariables appends uniform variables in Metal's memory layout to values.
func appendUniformVariables(values []uint32, uniformTypes []shaderir.Type, uniforms []uint32) []uint32 {
	// Each type's alignment is defined by the specification.
	// See https://developer.apple.com/metal/Metal-Shading-Language-Specification.pdf

	fillZerosToFitAlignment := func(values []uint32, align int) []uint32 {
		if len(values) == 0 {
			return values
		}
		n0 := len(values)
		n1 := ((len(values)-1)/align + 1) * align
		if n0 == n1 {
			return values
		}
		return append(values, make([]uint32, n1-n0)...)
	}

	var idx int
	var byteAlign int
	structAlign := 1
	for i, typ := range uniformTypes {
		n := typ.DwordCount()
		align := uniformAlignment(typ)
		structAlign = max(structAlign, align)
		values = fillZerosToFitAlignment(values, align)
		switch typ.Main {
		case shaderir.Bool:
			if byteAlign == 0 {
				values = append(values, uniforms[idx:idx+1]...)
			} else {
				values[len(values)-1] |= uniforms[idx] << (8 * byteAlign)
			}
		case shaderir.Float, shaderir.Int, shaderir.Vec2, shaderir.IVec2, shaderir.Vec4, shaderir.IVec4, shaderir.Mat2:
			values = append(values, uniforms[idx:idx+n]...)
		case shaderir.Vec3, shaderir.IVec3:
			values = append(values, uniforms[idx:idx+n]...)
			values = append(values, 0)
		case shaderir.Mat3:
			values = append(values, uniforms[idx:idx+3]...)
			values = append(values, 0)
			values = append(values, uniforms[idx+3:idx+6]...)
			values = append(values, 0)
			values = append(values, uniforms[idx+6:idx+9]...)
			values = append(values, 0)
		case shaderir.Mat4:
			if i == graphics.ProjectionMatrixUniformVariableIndex {
				// In Metal, the NDC's Y direction (upward) and the framebuffer's Y direction (downward) don't
				// match. Then, the Y direction must be inverted.
				// Invert the sign bits as float32 values.
				u := uniforms[idx : idx+16]
				values = append(values,
					u[0], u[1]^uint32(1<<31), u[2], u[3],
					u[4], u[5]^uint32(1<<31), u[6], u[7],
					u[8], u[9]^uint32(1<<31), u[10], u[11],
					u[12], u[13]^uint32(1<<31), u[14], u[15],
				)
			} else {
				values = append(values, uniforms[idx:idx+n]...)
			}
		case shaderir.Array:
			switch typ.Sub[0].Main {
			case shaderir.Bool:
				for i := range n {
					if (i+byteAlign)%4 == 0 {
						values = append(values, uniforms[idx+i])
					} else {
						values[len(values)-1] |= uniforms[idx+i] << (8 * ((i + byteAlign) % 4))
					}
				}
			case shaderir.Float, shaderir.Int, shaderir.Vec2, shaderir.IVec2, shaderir.Vec4, shaderir.IVec4, shaderir.Mat2, shaderir.Mat4:
				values = append(values, uniforms[idx:idx+n]...)
			case shaderir.Vec3, shaderir.IVec3:
				for j := range typ.Length {
					values = append(values, uniforms[idx+3*j:idx+3*(j+1)]...)
					values = append(values, 0)
				}
			case shaderir.Mat3:
				for j := range typ.Length {
					values = append(values, uniforms[idx+9*j:idx+9*j+3]...)
					values = append(values, 0)
					values = append(values, uniforms[idx+9*j+3:idx+9*j+6]...)
					values = append(values, 0)
					values = append(values, uniforms[idx+9*j+6:idx+9*j+9]...)
					values = append(values, 0)
				}
			default:
				panic(fmt.Sprintf("metal: not implemented type for uniform variables: %s", typ.String()))
			}
		default:
			panic(fmt.Sprintf("metal: not implemented type for uniform variables: %s", typ.String()))
		}

		idx += n

		if typ.Main == shaderir.Bool || (typ.Main == shaderir.Array && typ.Sub[0].Main == shaderir.Bool) {
			byteAlign += n
			byteAlign %= 4
		} else {
			byteAlign = 0
		}
	}

	// The struct's size is a multiple of its alignment, and Metal requires bytes for the whole struct.
	return fillZerosToFitAlignment(values, structAlign)
}

// uniformAlignment returns the alignment of a uniform variable of type t in Metal's memory layout, in dwords rounded up.
func uniformAlignment(t shaderir.Type) int {
	if t.Main == shaderir.Array {
		t = t.Sub[0]
	}
	switch t.Main {
	case shaderir.Vec2, shaderir.IVec2, shaderir.Mat2:
		return 2
	case shaderir.Vec3, shaderir.IVec3, shaderir.Vec4, shaderir.IVec4, shaderir.Mat3, shaderir.Mat4:
		return 4
	}
	return 1
}
