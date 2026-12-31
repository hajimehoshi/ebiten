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
	"errors"
	"testing"
	"testing/synctest"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
)

func TestShaderDisposeDuringCompilation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &Graphics{}
		s := &Shader{id: 1, graphics: g}
		g.addShader(s)
		queue := make(chan *shaderCompileJob, 1)
		started := make(chan struct{})
		finish := make(chan struct{})
		want := errors.New("compile failed")
		s.job = scheduleShaderCompile(queue, func() {
			close(started)
			<-finish
			s.shaderInitResult = shaderInitResult{err: want}
		})
		go (<-queue).tryRun()
		<-started
		go s.Dispose()
		synctest.Wait()
		if g.shaders[s.id] != s {
			t.Error("shader removed before compilation finished")
		}
		close(finish)
		synctest.Wait()
		if g.shaders[s.id] != nil || s.err != want {
			t.Error("disposal did not collect the running compilation")
		}
		s.Dispose()
		if _, err := s.RenderPipelineState(nil, graphicsdriver.BlendCopy, false); err == nil || err == want {
			t.Errorf("pipeline creation after disposal returned %v", err)
		}
	})
}

func TestShaderDisposeBeforeCompilation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &Graphics{}
		s := &Shader{id: 1, graphics: g}
		g.addShader(s)
		queue := make(chan *shaderCompileJob, 1)
		s.job = scheduleShaderCompile(queue, func() { t.Error("compiled disposed shader") })
		s.Dispose()
		(<-queue).tryRun()
		if g.shaders[s.id] != nil {
			t.Error("disposed shader is still registered")
		}
	})
}
