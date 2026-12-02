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

func ShaderFunctions(s *Shader) (vs, fs mtl.Function) {
	return s.vs, s.fs
}

func ShaderRenderPipelineState(s *Shader, device mtl.Device, blend graphicsdriver.Blend, screen bool) (mtl.RenderPipelineState, error) {
	return s.RenderPipelineState(&view{device: device}, blend, screen)
}
