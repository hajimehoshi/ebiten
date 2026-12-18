// Copyright 2020 The Ebiten Authors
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
	"fmt"
	"runtime"
	"sync"

	"github.com/hajimehoshi/ebiten/v2/internal/cocoa"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/mtl"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir/msl"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderprecomp"
)

type shaderRpsKey struct {
	blend  graphicsdriver.Blend
	screen bool
}

type shaderInitResult struct {
	lib mtl.Library
	vs  mtl.Function
	fs  mtl.Function
	err error
}

type Shader struct {
	id       graphicsdriver.ShaderID
	graphics *Graphics

	ir *shaderir.Program

	initCh  chan shaderInitResult
	initErr error
	lib     mtl.Library
	fs      mtl.Function
	vs      mtl.Function
	rpss    map[shaderRpsKey]mtl.RenderPipelineState
}

// A full queue applies backpressure to shader creation during large batches.
var shaderCompileQueue = sync.OnceValue(func() chan func() {
	jobs := make(chan func(), 16)
	for range 2 {
		go func() {
			for job := range jobs {
				job()
			}
		}()
	}
	return jobs
})

func newShader(id graphicsdriver.ShaderID, graphics *Graphics, device mtl.Device, program *shaderir.Program) (*Shader, error) {
	ch := make(chan shaderInitResult, 1)
	s := &Shader{
		id:       id,
		graphics: graphics,
		ir:       program,
		initCh:   ch,
		rpss:     map[shaderRpsKey]mtl.RenderPipelineState{},
	}
	shaderCompileQueue() <- func() {
		ch <- compileShader(device, program)
	}
	return s, nil
}

func (s *Shader) ID() graphicsdriver.ShaderID {
	return s.id
}

func (s *Shader) awaitInitialization() error {
	if s.initCh == nil {
		return s.initErr
	}
	res := <-s.initCh
	s.initCh = nil
	s.lib = res.lib
	s.vs = res.vs
	s.fs = res.fs
	s.initErr = res.err
	return s.initErr
}

func (s *Shader) Dispose() {
	_ = s.awaitInitialization()
	for key, rps := range s.rpss {
		rps.Release()
		delete(s.rpss, key)
	}
	if s.vs != (mtl.Function{}) {
		s.vs.Release()
		s.vs = mtl.Function{}
	}
	if s.fs != (mtl.Function{}) {
		s.fs.Release()
		s.fs = mtl.Function{}
	}
	if s.lib != (mtl.Library{}) {
		s.lib.Release()
		s.lib = mtl.Library{}
	}
	s.graphics.removeShader(s)
}

func compileShader(device mtl.Device, ir *shaderir.Program) (res shaderInitResult) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := cocoa.NSAutoreleasePool_new()
	defer pool.Release()

	var src string
	var lib mtl.Library
	if libBin, ok := shaderprecomp.MetalLibrary(ir.SourceID, metalLibraryPlatform()); ok {
		var err error
		lib, err = device.NewLibraryWithData(libBin)
		if err != nil {
			return shaderInitResult{err: err}
		}
	} else {
		src = msl.Compile(ir)
		var err error
		lib, err = device.NewLibraryWithSource(src, mtl.CompileOptions{})
		if err != nil {
			return shaderInitResult{err: fmt.Errorf("metal: device.NewLibraryWithSource failed: %w, source: %s", err, src)}
		}
	}
	defer func() {
		if res.err != nil {
			lib.Release()
		}
	}()

	vs, err := lib.NewFunctionWithName(msl.VertexName)
	if err != nil {
		if src != "" {
			return shaderInitResult{err: fmt.Errorf("metal: lib.NewFunctionWithName for vertex failed: %w, source: %s", err, src)}
		}
		return shaderInitResult{err: fmt.Errorf("metal: lib.NewFunctionWithName for vertex failed: %w", err)}
	}
	defer func() {
		if res.err != nil {
			vs.Release()
		}
	}()

	fs, err := lib.NewFunctionWithName(msl.FragmentName)
	if err != nil {
		if src != "" {
			return shaderInitResult{err: fmt.Errorf("metal: lib.NewFunctionWithName for fragment failed: %w, source: %s", err, src)}
		}
		return shaderInitResult{err: fmt.Errorf("metal: lib.NewFunctionWithName for fragment failed: %w", err)}
	}

	return shaderInitResult{
		lib: lib,
		vs:  vs,
		fs:  fs,
	}
}

func (s *Shader) RenderPipelineState(view *view, blend graphicsdriver.Blend, screen bool) (mtl.RenderPipelineState, error) {
	if err := s.awaitInitialization(); err != nil {
		return mtl.RenderPipelineState{}, err
	}

	key := shaderRpsKey{
		blend:  blend,
		screen: screen,
	}
	if rps, ok := s.rpss[key]; ok {
		return rps, nil
	}

	rpld := mtl.RenderPipelineDescriptor{
		VertexFunction:   s.vs,
		FragmentFunction: s.fs,
	}

	// TODO: For the precise pixel format, whether the render target is the screen or not must be considered.
	pix := mtl.PixelFormatRGBA8UNorm
	if screen {
		pix = view.colorPixelFormat()
	}
	rpld.ColorAttachments[0].PixelFormat = pix
	rpld.ColorAttachments[0].BlendingEnabled = true

	rpld.ColorAttachments[0].DestinationAlphaBlendFactor = blendFactorToMetalBlendFactor(blend.BlendFactorDestinationAlpha)
	rpld.ColorAttachments[0].DestinationRGBBlendFactor = blendFactorToMetalBlendFactor(blend.BlendFactorDestinationRGB)
	rpld.ColorAttachments[0].SourceAlphaBlendFactor = blendFactorToMetalBlendFactor(blend.BlendFactorSourceAlpha)
	rpld.ColorAttachments[0].SourceRGBBlendFactor = blendFactorToMetalBlendFactor(blend.BlendFactorSourceRGB)
	rpld.ColorAttachments[0].AlphaBlendOperation = blendOperationToMetalBlendOperation(blend.BlendOperationAlpha)
	rpld.ColorAttachments[0].RGBBlendOperation = blendOperationToMetalBlendOperation(blend.BlendOperationRGB)
	rpld.ColorAttachments[0].WriteMask = mtl.ColorWriteMaskAll

	rps, err := view.getMTLDevice().NewRenderPipelineStateWithDescriptor(rpld)
	if err != nil {
		return mtl.RenderPipelineState{}, fmt.Errorf("metal: device.NewRenderPipelineStateWithDescriptor failed: %w", err)
	}

	s.rpss[key] = rps
	return rps, nil
}
