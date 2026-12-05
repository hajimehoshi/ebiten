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

//go:build !playstation5

package opengl

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/opengl/gl"
)

// bufferCallRecorder is a gl.Context that records the calls allocating or filling buffer storage.
// The other calls made by setVertices do nothing, and any other call panics.
type bufferCallRecorder struct {
	gl.Context

	lastBuffer uint32
	calls      []string
}

func bufferTargetName(target uint32) string {
	switch target {
	case gl.ARRAY_BUFFER:
		return "array"
	case gl.ELEMENT_ARRAY_BUFFER:
		return "element"
	}
	return fmt.Sprintf("%#x", target)
}

func (r *bufferCallRecorder) BufferInit(target uint32, size int, usage uint32) {
	r.calls = append(r.calls, fmt.Sprintf("init %s %d", bufferTargetName(target), size))
}

func (r *bufferCallRecorder) BufferSubData(target uint32, offset int, data []byte) {
	r.calls = append(r.calls, fmt.Sprintf("subdata %s %d", bufferTargetName(target), len(data)))
}

func (r *bufferCallRecorder) CreateBuffer() uint32 {
	r.lastBuffer++
	return r.lastBuffer
}

func (r *bufferCallRecorder) CreateVertexArray() uint32 {
	return 1
}

func (r *bufferCallRecorder) BindBuffer(target uint32, buffer uint32) {}

func (r *bufferCallRecorder) BindVertexArray(array uint32) {}

func (r *bufferCallRecorder) DeleteBuffer(buffer uint32) {}

func (r *bufferCallRecorder) EnableVertexAttribArray(index uint32) {}

func (r *bufferCallRecorder) VertexAttribPointer(index uint32, size int32, xtype uint32, normalized bool, stride int32, offset int) {
}

// Issue #4111
func TestSetVerticesOrphansBuffers(t *testing.T) {
	r := &bufferCallRecorder{}
	c := &context{ctx: r}
	var s openGLState

	// A large upload makes the buffers large.
	s.setVertices(c, make([]float32, 4096), make([]uint32, 1024))
	if got, want := s.arrayBufferSizeInBytes, 16384; got != want {
		t.Fatalf("array buffer size: got: %d, want: %d", got, want)
	}
	if got, want := s.elementArrayBufferSizeInBytes, 4096; got != want {
		t.Fatalf("element array buffer size: got: %d, want: %d", got, want)
	}

	// A small upload after that must not be written into storage that might still be in use.
	r.calls = nil
	s.setVertices(c, make([]float32, 8), make([]uint32, 6))

	want := []string{
		"init array 16384",
		"init element 4096",
		"subdata array 32",
		"subdata element 24",
	}
	if runtime.GOOS == "js" {
		want = want[2:]
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls: got: %q, want: %q", r.calls, want)
	}
}
