// Copyright 2027 The Ebitengine Authors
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
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/metal"
)

func TestShaderCompileManyShaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const count = 100
		queue := metal.NewShaderCompileQueue(2)
		finish := make(chan struct{})
		var started, compiled atomic.Int32
		for range count {
			metal.ScheduleShaderCompile(queue, func() {
				started.Add(1)
				<-finish
				compiled.Add(1)
			})
		}
		synctest.Wait()
		if got := started.Load(); got != 2 {
			t.Errorf("running compilations = %d, want 2", got)
		}
		close(finish)
		synctest.Wait()
		if got := compiled.Load(); got != count {
			t.Errorf("compiled shaders = %d, want %d", got, count)
		}

		// The workers have exited. A new job must start one again.
		metal.ScheduleShaderCompile(queue, func() { compiled.Add(1) })
		synctest.Wait()
		if got := compiled.Load(); got != count+1 {
			t.Errorf("compiled shaders = %d, want %d", got, count+1)
		}
	})
}

func TestShaderCompilePending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := metal.NewShaderCompileQueue(0)
		calls := 0
		draw := metal.ScheduleShaderCompile(queue, func() { calls++ })
		discard := metal.ScheduleShaderCompile(queue, func() { t.Error("compiled canceled shader") })
		synctest.Wait()
		if calls != 0 {
			t.Fatal("compiled without a worker or a draw")
		}
		metal.CancelShaderCompileJobAndWait(discard)
		metal.RunShaderCompileJob(draw)
		metal.RunShaderCompileJob(draw)
		if calls != 1 {
			t.Fatalf("compile calls = %d, want 1", calls)
		}
		// Workers reaching the stale entries must skip both.
		metal.SetShaderCompileQueueMaxWorkers(queue, 1)
		synctest.Wait()
		if calls != 1 {
			t.Errorf("compile calls = %d, want 1", calls)
		}
	})
}

func TestShaderCompileRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := metal.NewShaderCompileQueue(1)
		started := make(chan struct{})
		finish := make(chan struct{})
		var result int
		job := metal.ScheduleShaderCompile(queue, func() {
			close(started)
			<-finish
			result = 42
		})
		<-started

		draw := make(chan int, 1)
		dispose := make(chan int, 1)
		go func() {
			metal.RunShaderCompileJob(job)
			draw <- result
		}()
		go func() {
			metal.CancelShaderCompileJobAndWait(job)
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
