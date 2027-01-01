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

package metal

import (
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/mtl"
)

var AppendUniformVariables = appendUniformVariables

var TakeUnusedBuffer = takeUnusedBuffer

var NewShader = newShader

func AwaitShaderInitialization(s *Shader) error {
	return s.awaitInitialization()
}

func ShaderRenderPipelineState(s *Shader, device mtl.Device, blend graphicsdriver.Blend, screen bool) (mtl.RenderPipelineState, error) {
	return s.RenderPipelineState(&view{device: device}, blend, screen)
}

type (
	ShaderCompileQueue = shaderCompileQueue
	ShaderCompileJob   = shaderCompileJob
)

func NewShaderCompileQueue(maxWorkers int) *ShaderCompileQueue {
	return &shaderCompileQueue{maxWorkers: maxWorkers}
}

// SetShaderCompileQueueMaxWorkers changes the worker limit and starts workers for the pending jobs.
func SetShaderCompileQueueMaxWorkers(q *ShaderCompileQueue, maxWorkers int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.maxWorkers = maxWorkers
	q.startWorkers()
}

func ScheduleShaderCompile(q *ShaderCompileQueue, compile func()) *ShaderCompileJob {
	return q.schedule(compile)
}

func RunShaderCompileJob(j *ShaderCompileJob) {
	j.run()
}

func CancelShaderCompileJobAndWait(j *ShaderCompileJob) {
	j.cancelAndWait()
}

// NewShaderWithCompileFunc creates a registered shader that uses compile instead of a Metal device.
func NewShaderWithCompileFunc(q *ShaderCompileQueue, compile func() error) *Shader {
	g := &Graphics{}
	s := &Shader{id: 1, graphics: g}
	g.addShader(s)
	s.job = q.schedule(func() {
		s.shaderInitResult = shaderInitResult{err: compile()}
	})
	return s
}

func IsShaderRegistered(s *Shader) bool {
	return s.graphics.shaders[s.id] == s
}

// ShaderInitializationError returns the stored error without waiting for the compilation.
func ShaderInitializationError(s *Shader) error {
	return s.err
}
