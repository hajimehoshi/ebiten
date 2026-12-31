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
	"testing"
	"testing/synctest"
)

func TestShaderCompileFullQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan *shaderCompileJob, 1)
		first := scheduleShaderCompile(queue, func() { t.Error("unexpected compilation") })
		calls := 0
		draw := scheduleShaderCompile(queue, func() { calls++ })
		discard := scheduleShaderCompile(queue, func() { t.Error("compiled discarded shader") })
		synctest.Wait()
		if calls != 0 || <-queue != first {
			t.Fatal("overflow compiled early or displaced a queued job")
		}
		discard.cancelAndWait()
		draw.run()
		draw.run()
		if calls != 1 {
			t.Errorf("compile calls = %d, want 1", calls)
		}
	})
}

func TestShaderCompilePending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan *shaderCompileJob, 2)
		calls := 0
		draw := scheduleShaderCompile(queue, func() { calls++ })
		discard := scheduleShaderCompile(queue, func() { t.Error("compiled canceled shader") })
		discard.cancelAndWait()
		draw.run()
		if calls != 1 {
			t.Fatal("first draw did not take over pending compilation")
		}
		// Workers reaching the stale entries must skip both.
		(<-queue).tryRun()
		(<-queue).tryRun()
		if calls != 1 {
			t.Errorf("compile calls = %d, want 1", calls)
		}
	})
}

func TestShaderCompileRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan *shaderCompileJob, 1)
		started := make(chan struct{})
		finish := make(chan struct{})
		var result int
		job := scheduleShaderCompile(queue, func() {
			close(started)
			<-finish
			result = 42
		})
		go (<-queue).tryRun()
		<-started

		draw := make(chan int, 1)
		dispose := make(chan int, 1)
		go func() {
			job.run()
			draw <- result
		}()
		go func() {
			job.cancelAndWait()
			dispose <- result
		}()
		synctest.Wait()
		if len(draw) != 0 || len(dispose) != 0 {
			t.Error("draw or disposal returned during compilation")
		}
		close(finish)
		if <-draw != 42 || <-dispose != 42 {
			t.Error("draw and disposal must both observe the completed result")
		}
	})
}
