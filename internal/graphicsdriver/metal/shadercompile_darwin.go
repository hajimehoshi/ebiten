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

var theShaderCompileQueue = shaderCompileQueue{maxWorkers: 2}

// shaderCompileQueue compiles shaders in the background in the order they were scheduled.
// The pending list has no size limit, so scheduling never blocks and never leaves a shader out.
type shaderCompileQueue struct {
	maxWorkers int

	mu      sync.Mutex
	pending []*shaderCompileJob
	workers int
}

type shaderCompileJob struct {
	claimed atomic.Bool
	compile func()
	done    chan struct{}
}

func (q *shaderCompileQueue) schedule(compile func()) *shaderCompileJob {
	j := &shaderCompileJob{compile: compile, done: make(chan struct{})}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = append(q.pending, j)
	q.startWorkers()
	return j
}

// startWorkers must be called with q.mu locked.
func (q *shaderCompileQueue) startWorkers() {
	for range min(q.maxWorkers-q.workers, len(q.pending)) {
		q.workers++
		go q.drain()
	}
}

// drain runs the pending jobs and returns when none is left.
func (q *shaderCompileQueue) drain() {
	for {
		j := q.next()
		if j == nil {
			return
		}
		j.tryRun()
	}
}

// next returns nil and retires the calling worker if there is no pending job.
func (q *shaderCompileQueue) next() *shaderCompileJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		q.pending = nil
		q.workers--
		return nil
	}
	j := q.pending[0]
	q.pending[0] = nil
	q.pending = q.pending[1:]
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
