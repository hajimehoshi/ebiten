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

package metal_test

import (
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/mtl"
	"github.com/hajimehoshi/ebiten/v2/internal/legacyshader"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderprecomp"
)

func arrayType(main shaderir.BasicType, length int) shaderir.Type {
	return shaderir.Type{Main: shaderir.Array, Sub: []shaderir.Type{{Main: main}}, Length: length}
}

func sequence(n int) []uint32 {
	v := make([]uint32, n)
	for i := range v {
		v[i] = uint32(i + 1)
	}
	return v
}

func TestAppendUniformVariablesShaderSwitch(t *testing.T) {
	layouts := []struct {
		types       []shaderir.Type
		input, want []uint32
	}{
		{
			types: []shaderir.Type{arrayType(shaderir.Mat4, 16)},
			input: sequence(256),
			want:  sequence(256),
		},
		{
			types: []shaderir.Type{{Main: shaderir.Bool}, arrayType(shaderir.Bool, 4)},
			input: []uint32{0, 0, 0, 0, 0},
			want:  []uint32{0, 0},
		},
		{
			types: nil,
			input: nil,
			want:  nil,
		},
		{
			types: []shaderir.Type{{Main: shaderir.Float}, {Main: shaderir.Mat3}},
			input: []uint32{9, 1, 2, 3, 4, 5, 6, 7, 8, 9},
			want:  []uint32{9, 0, 0, 0, 1, 2, 3, 0, 4, 5, 6, 0, 7, 8, 9, 0},
		},
	}
	var dst []uint32
	for range 3 {
		for _, layout := range layouts {
			dst = metal.AppendUniformVariables(dst[:0], layout.types, layout.input)
			if !slices.Equal(dst, layout.want) {
				t.Errorf("packed = %#x, want %#x", dst, layout.want)
			}
		}
	}
}

func TestAppendUniformVariablesStructSize(t *testing.T) {
	layouts := []struct {
		types       []shaderir.Type
		input, want []uint32
	}{
		{
			types: []shaderir.Type{{Main: shaderir.Mat4}, {Main: shaderir.Mat2}, {Main: shaderir.Float}},
			input: sequence(21),
			want:  append(sequence(21), 0, 0, 0),
		},
		{
			types: []shaderir.Type{{Main: shaderir.Mat4}, arrayType(shaderir.Float, 2)},
			input: sequence(18),
			want:  append(sequence(18), 0, 0),
		},
		{
			types: []shaderir.Type{{Main: shaderir.Vec3}, {Main: shaderir.Float}},
			input: []uint32{1, 2, 3, 4},
			want:  []uint32{1, 2, 3, 0, 4, 0, 0, 0},
		},
		{
			types: []shaderir.Type{{Main: shaderir.Float}, {Main: shaderir.Vec2}, {Main: shaderir.Float}},
			input: []uint32{1, 2, 3, 4},
			want:  []uint32{1, 0, 2, 3, 4, 0},
		},
		{
			types: []shaderir.Type{{Main: shaderir.Float}, {Main: shaderir.Int}, {Main: shaderir.Float}},
			input: []uint32{1, 2, 3},
			want:  []uint32{1, 2, 3},
		},
		{
			types: []shaderir.Type{{Main: shaderir.Bool}, {Main: shaderir.Bool}},
			input: []uint32{1, 1},
			want:  []uint32{0x101},
		},
	}
	for _, layout := range layouts {
		if got := metal.AppendUniformVariables(nil, layout.types, layout.input); !slices.Equal(got, layout.want) {
			t.Errorf("AppendUniformVariables(nil, %v, %#x) = %#x, want %#x", layout.types, layout.input, got, layout.want)
		}
	}
}

func TestTakeUnusedBuffer(t *testing.T) {
	device, err := mtl.CreateSystemDefaultDevice()
	if err != nil {
		t.Skipf("Metal device unavailable: %v", err)
	}
	buffers := make(map[mtl.Buffer]struct{})
	for _, length := range []uintptr{256, 1024, 4096} {
		buffer, err := device.NewBufferWithLength(length, mtl.ResourceStorageModeShared)
		if err != nil {
			t.Fatal(err)
		}
		defer buffer.Release()
		buffers[buffer] = struct{}{}
	}
	for _, want := range []uintptr{1024, 4096, 0} {
		buffer := metal.TakeUnusedBuffer(buffers, 512)
		var got uintptr
		if buffer != (mtl.Buffer{}) {
			got = buffer.Length()
		}
		if got != want {
			t.Errorf("selected length = %d, want %d", got, want)
		}
	}
}

func compileTestShaderIR(t *testing.T, extraComment string) *shaderir.Program {
	t.Helper()
	src := fmt.Sprintf(`//kage:unit pixels
%s
package main

func Fragment(dstPos vec4, srcPos vec2, color vec4) vec4 {
	return color
}
`, extraComment)
	ir, _, err := legacyshader.CompileShader([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return ir
}

func TestNewShader(t *testing.T) {
	ir := compileTestShaderIR(t, "")
	device, err := mtl.CreateSystemDefaultDevice()
	if err != nil {
		t.Skipf("Metal device unavailable: %v", err)
	}

	s, err := metal.NewShader(1, &metal.Graphics{}, device, ir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Dispose()

	if err := metal.AwaitShaderInitialization(s); err != nil {
		t.Fatal(err)
	}
	vs, fs := metal.ShaderFunctions(s)
	if vs == (mtl.Function{}) || fs == (mtl.Function{}) {
		t.Fatalf("expected non-zero shader functions, got vs=%v, fs=%v", vs, fs)
	}

	// A second await must return the cached result without blocking.
	if err := metal.AwaitShaderInitialization(s); err != nil {
		t.Fatal(err)
	}

	rps1, err := metal.ShaderRenderPipelineState(s, device, graphicsdriver.BlendSourceOver, false)
	if err != nil {
		t.Fatal(err)
	}
	if rps1 == (mtl.RenderPipelineState{}) {
		t.Fatal("expected non-zero RenderPipelineState")
	}

	// A second RenderPipelineState with the same key must return the cached state without hanging.
	rps2, err := metal.ShaderRenderPipelineState(s, device, graphicsdriver.BlendSourceOver, false)
	if err != nil {
		t.Fatal(err)
	}
	if rps2 != rps1 {
		t.Errorf("second RenderPipelineState = %v, want cached %v", rps2, rps1)
	}

	// A different blend must yield a new pipeline state.
	rps3, err := metal.ShaderRenderPipelineState(s, device, graphicsdriver.BlendCopy, false)
	if err != nil {
		t.Fatal(err)
	}
	if rps3 == (mtl.RenderPipelineState{}) {
		t.Fatal("expected non-zero RenderPipelineState for BlendCopy")
	}
	if rps3 == rps1 {
		t.Errorf("RenderPipelineState for BlendCopy matched BlendSourceOver: %v", rps3)
	}
}

func TestNewShaderDisposeImmediately(t *testing.T) {
	device, err := mtl.CreateSystemDefaultDevice()
	if err != nil {
		t.Skipf("Metal device unavailable: %v", err)
	}

	ir := compileTestShaderIR(t, "")
	s, err := metal.NewShader(1, &metal.Graphics{}, device, ir)
	if err != nil {
		t.Fatal(err)
	}
	s.Dispose()
}

var invalidShaderCounter atomic.Int64

func TestNewShaderInitError(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("precompiled macOS Metal library test requires macOS (GOOS=%s)", runtime.GOOS)
	}
	n := invalidShaderCounter.Add(1)
	ir := compileTestShaderIR(t, fmt.Sprintf("// metal_test invalid precomp %d", n))

	device, err := mtl.CreateSystemDefaultDevice()
	if err != nil {
		t.Skipf("Metal device unavailable: %v", err)
	}

	shaderprecomp.RegisterMetalLibraryForMacOS(ir.SourceID, []byte("invalid metallib"))

	s, err := metal.NewShader(1, &metal.Graphics{}, device, ir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Dispose()

	err1 := metal.AwaitShaderInitialization(s)
	if err1 == nil {
		t.Fatal("expected initialization error for invalid precompiled Metal library, got nil")
	}

	// Subsequent awaits and RenderPipelineState calls must return the cached error without hanging.
	if err2 := metal.AwaitShaderInitialization(s); err2 != err1 {
		t.Errorf("second AwaitShaderInitialization error = %v, want %v", err2, err1)
	}
	if _, err3 := metal.ShaderRenderPipelineState(s, device, graphicsdriver.BlendSourceOver, false); err3 != err1 {
		t.Errorf("RenderPipelineState error = %v, want %v", err3, err1)
	}
}
