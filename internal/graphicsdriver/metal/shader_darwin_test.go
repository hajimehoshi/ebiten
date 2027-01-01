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
	"errors"
	"testing"
	"testing/synctest"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal/mtl"
)

func TestShaderDisposeDuringCompilation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := metal.NewShaderCompileQueue(1)
		started := make(chan struct{})
		finish := make(chan struct{})
		want := errors.New("compile failed")
		s := metal.NewShaderWithCompileFunc(queue, func() error {
			close(started)
			<-finish
			return want
		})
		<-started
		go s.Dispose()
		synctest.Wait()
		if !metal.IsShaderRegistered(s) {
			t.Error("shader removed before compilation finished")
		}
		close(finish)
		synctest.Wait()
		if metal.IsShaderRegistered(s) || metal.ShaderInitializationError(s) != want {
			t.Error("disposal did not collect the running compilation")
		}
		s.Dispose()
		if _, err := metal.ShaderRenderPipelineState(s, mtl.Device{}, graphicsdriver.BlendCopy, false); err == nil || err == want {
			t.Errorf("pipeline creation after disposal returned %v", err)
		}
	})
}

func TestShaderDisposeBeforeCompilation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := metal.NewShaderCompileQueue(0)
		s := metal.NewShaderWithCompileFunc(queue, func() error {
			t.Error("compiled disposed shader")
			return nil
		})
		s.Dispose()
		metal.SetShaderCompileQueueMaxWorkers(queue, 1)
		synctest.Wait()
		if metal.IsShaderRegistered(s) {
			t.Error("disposed shader is still registered")
		}
	})
}
