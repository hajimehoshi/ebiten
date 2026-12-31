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
	"sync"
	"sync/atomic"
)

var shaderCompileQueue = sync.OnceValue(func() chan *shaderCompileJob {
	jobs := make(chan *shaderCompileJob, 16)
	for range 2 {
		go func() {
			for job := range jobs {
				job.tryRun()
			}
		}()
	}
	return jobs
})

type shaderCompileJob struct {
	claimed atomic.Bool
	compile func()
	done    chan struct{}
}

func scheduleShaderCompile(queue chan<- *shaderCompileJob, compile func()) *shaderCompileJob {
	j := &shaderCompileJob{compile: compile, done: make(chan struct{})}
	select {
	case queue <- j:
	default:
		// A full queue leaves compilation to the first draw.
	}
	return j
}

// Only the winner of the claim can access compile. Closing done publishes
// the result to the render thread and allows disposal to release it.
func (j *shaderCompileJob) tryRun() {
	if !j.claimed.CompareAndSwap(false, true) {
		return
	}
	j.compile()
	j.compile = nil
	close(j.done)
}

func (j *shaderCompileJob) run() {
	j.tryRun()
	<-j.done
}

func (j *shaderCompileJob) cancelAndWait() {
	if j.claimed.CompareAndSwap(false, true) {
		j.compile = nil
		close(j.done)
		return
	}
	<-j.done
}
